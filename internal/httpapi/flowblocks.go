package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/aftermorphe/aftermorphe-studio/internal/coll"
	"github.com/aftermorphe/aftermorphe-studio/internal/flows"
	"github.com/aftermorphe/aftermorphe-studio/internal/google"
	"github.com/aftermorphe/aftermorphe-studio/internal/leadgen"
	"github.com/aftermorphe/aftermorphe-studio/internal/leads"
	"github.com/aftermorphe/aftermorphe-studio/internal/llm"
)

// take counts one use of a per-run allowance, or reports it's used up.
func (rt *flowRT) take(c *int, max int, what string) error {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	if *c >= max {
		return errLimit{fmt.Sprintf("stopped at %d %s: the limit per run (Workflow settings)", max, what)}
	}
	*c++
	return nil
}

func (s *server) dns() leadgen.Resolver {
	if s.DNS != nil {
		return s.DNS
	}
	return net.DefaultResolver
}

func (s *server) fetcher() *leadgen.Fetcher {
	if s.Fetch != nil {
		return s.Fetch
	}
	s.fetchOnce.Do(func() {
		s.fetch = &leadgen.Fetcher{UserAgent: "Mozilla/5.0 (compatible; AftermorpheStudio/1.0; +https://aftermorphe.com)"}
	})
	return s.fetch
}

// fill fills a template with the run's extras ({{workflow}}, {{count}}…).
func (rt *flowRT) fill(t string, it flows.Item) string { return flows.Fill(t, it, rt.extra) }

// block runs one block on its items.
func (rt *flowRT) block(ctx context.Context, n flows.Node, in []flows.Item) (o outs, failed int, note string, err error) {
	s := rt.s
	one := func(fn func(ctx context.Context, it flows.Item) (flows.Item, error)) itemFn {
		return func(ctx context.Context, _ int, it flows.Item) (string, []flows.Item, error) {
			out, err := fn(ctx, it)
			if err != nil || out == nil {
				return "", nil, err
			}
			return "", []flows.Item{out}, nil
		}
	}
	switch n.Type {
	case "maps.search":
		return rt.mapsSearch(ctx, n, in)

	case "sheets.read":
		return rt.sheetsRead(ctx, n)

	case "leads.find":
		rs, anyOf := flows.Rules(n)
		max := limitN(n, "max", 50, flows.MaxItems)
		all, err := s.Store.List()
		if err != nil {
			return nil, 0, "", err
		}
		o = outs{}
		for _, l := range all {
			it := leadItem(l)
			if flows.Match(it, rs, anyOf) {
				o.add("", it)
				if len(o[""]) >= max {
					break
				}
			}
		}
		return o, 0, fmt.Sprintf("%d of %d leads", len(o[""]), len(all)), nil

	case "web.crawl":
		field := strings.TrimSpace(flows.Str(n, "field"))
		pages := int(math.Max(0, math.Min(6, flows.Num(n, "pages"))))
		skip, keepText := flows.Bool(n, "skipNoSite"), flows.Bool(n, "text")
		junk := flows.List(rt.set.Junk)
		return rt.each(ctx, n, in, 4, func(ctx context.Context, _ int, it flows.Item) (string, []flows.Item, error) {
			site := strings.TrimSpace(flows.ValueText(flows.Get(it, field)))
			o := flows.Copy(it)
			if site == "" {
				if skip {
					return "", nil, nil
				}
				o["siteOk"] = false
				return "", []flows.Item{o}, nil
			}
			if err := rt.take(&rt.crawl, rt.set.MaxCrawl, "websites"); err != nil {
				return "", nil, err
			}
			st := s.fetcher().Crawl(ctx, site, pages, junk)
			o["siteOk"], o["domain"], o["siteTitle"], o["siteDescription"] = st.OK, st.Domain, st.Title, st.Description
			if st.Error != "" {
				o["siteError"] = st.Error
			}
			if keepText {
				o["siteText"] = st.Text
			}
			o["emails"], o["phones"] = toAny(st.Emails), toAny(st.Phones)
			if flows.ValueText(o["email"]) == "" && len(st.Emails) > 0 {
				o["email"] = st.Emails[0]
			}
			if flows.ValueText(o["phone"]) == "" && len(st.Phones) > 0 {
				o["phone"] = st.Phones[0]
			}
			for k, v := range map[string]string{"instagram": st.Instagram, "facebook": st.Facebook, "linkedin": st.LinkedIn, "whatsapp": st.WhatsApp, "youtube": st.YouTube, "x": st.X} {
				if v != "" && flows.ValueText(o[k]) == "" {
					o[k] = v
				}
			}
			return "", []flows.Item{o}, nil
		})

	case "http.request":
		return rt.httpRequest(ctx, n, in)

	case "apify.run":
		return rt.apifyRun(ctx, n, in)

	case "instagram.lookup":
		return rt.igLookup(ctx, n, in)

	case "group":
		o := groupItems(n, in, rt.fill)
		return o, 0, fmt.Sprintf("%d items → %d groups", len(in), len(o[""])), nil

	case "filter":
		rs, anyOf := flows.Rules(n)
		o = outs{}
		for _, it := range in {
			if flows.Match(it, rs, anyOf) {
				o.add("", it)
			}
		}
		return o, 0, fmt.Sprintf("kept %d of %d", len(o[""]), len(in)), nil

	case "if":
		rs, anyOf := flows.Rules(n)
		o = outs{}
		for _, it := range in {
			if flows.Match(it, rs, anyOf) {
				o.add("yes", it)
			} else {
				o.add("no", it)
			}
		}
		return o, 0, "", nil

	case "switch":
		field := flows.Str(n, "field")
		ports := flows.Ports(n)
		o = outs{}
		for _, it := range in {
			v := strings.TrimSpace(flows.ValueText(flows.Get(it, field)))
			port := "other"
			for _, p := range ports {
				if p != "other" && p != "error" && strings.EqualFold(p, v) {
					port = p
				}
			}
			o.add(port, it)
		}
		return o, 0, "", nil

	case "set":
		pairs, only := flows.Pairs(n, "fields"), flows.Bool(n, "only")
		o = outs{}
		for _, it := range in {
			x := flows.Copy(it)
			if only {
				x = flows.Item{}
			}
			cur := flows.Copy(it) // later lines can use earlier ones
			for _, p := range pairs {
				v := setValue(rt.fill(p[1], cur))
				x[p[0]], cur[p[0]] = v, v
			}
			o.add("", x)
		}
		return o, 0, "", nil

	case "split":
		field, as := flows.Str(n, "field"), strings.TrimSpace(flows.Str(n, "as"))
		o = outs{}
		for _, it := range in {
			for _, v := range flows.List(flows.Get(it, field)) {
				x := flows.Copy(it)
				x[as] = v
				o.add("", x)
				if len(o[""]) >= flows.MaxItems {
					return o, 0, fmt.Sprintf("stopped at %d items", flows.MaxItems), nil
				}
			}
		}
		return o, 0, "", nil

	case "dedupe":
		return rt.dedupe(ctx, n, in)

	case "sort":
		cp := append([]flows.Item(nil), in...)
		flows.SortItems(cp, flows.Str(n, "field"), flows.Str(n, "order"))
		return outs{"": cp}, 0, "", nil

	case "limit":
		k := int(flows.Num(n, "n"))
		if k <= 0 {
			k = 10
		}
		return outs{"": in[:min(k, len(in))]}, 0, "", nil

	case "wait":
		d := time.Duration(math.Max(0, math.Min(120, flows.Num(n, "secs")))) * time.Second
		select {
		case <-ctx.Done():
			return nil, 0, "", ctx.Err()
		case <-time.After(d):
		}
		return outs{"": in}, 0, "", nil

	case "email.validate":
		field, siteF := flows.Str(n, "field"), flows.Str(n, "siteField")
		return rt.each(ctx, n, in, 6, func(ctx context.Context, _ int, it flows.Item) (string, []flows.Item, error) {
			var cands []string
			if e := strings.TrimSpace(flows.ValueText(flows.Get(it, field))); e != "" {
				cands = append(cands, e)
			}
			for _, e := range flows.List(it["emails"]) {
				if !strings.EqualFold(e, flows.ValueText(flows.Get(it, field))) {
					cands = append(cands, e)
				}
			}
			o := flows.Copy(it)
			if len(cands) == 0 {
				o["emailStatus"], o["emailReasons"], o["emailScore"] = "invalid", "no email found", 0.0
				return "invalid", []flows.Item{o}, nil
			}
			best, _ := rt.val.Best(ctx, cands, flows.ValueText(flows.Get(it, siteF)))
			o["email"], o["emailStatus"], o["emailScore"] = best.Email, best.Status, float64(best.Score)
			o["emailReasons"], o["mailProvider"], o["emailRole"], o["emailFree"] = strings.Join(best.Reasons, "; "), best.Provider, best.Role, best.Free
			return best.Status, []flows.Item{o}, nil
		})

	case "email.verify":
		v := leadgen.Verifier{Service: strings.ToLower(strings.TrimSpace(s.Keys.Get("verifier", "service"))), Key: s.Keys.Get("verifier", "key"), Base: s.VerifierBase}
		if v.Key == "" || v.Service == "" {
			return nil, 0, "", errors.New("no email verifier is set up: add one in Connections → Email verifier")
		}
		field := flows.Str(n, "field")
		max := limitN(n, "max", 50, flows.MaxItems)
		return rt.each(ctx, n, in, 3, func(ctx context.Context, _ int, it flows.Item) (string, []flows.Item, error) {
			e := strings.TrimSpace(flows.ValueText(flows.Get(it, field)))
			o := flows.Copy(it)
			if e == "" {
				o["verified"] = "invalid"
				return "invalid", []flows.Item{o}, nil
			}
			if err := rt.take(&rt.verify, max, "verifications"); err != nil {
				return "", nil, err
			}
			res, err := v.Verify(ctx, e)
			if err != nil {
				return "", nil, err
			}
			o["verified"], o["verifyResult"] = res.Status, res.Result
			return res.Status, []flows.Item{o}, nil
		})

	case "email.find":
		fds := rt.s.finders(flows.Str(n, "services"))
		if len(fds) == 0 {
			return nil, 0, "", errors.New("no email finder is set up: add AnyMail Finder, Findymail, LeadMagic or Hunter in Connections")
		}
		max, use, cat := limitN(n, "max", 30, flows.MaxItems), flows.Bool(n, "use"), flows.Str(n, "category")
		lookups := 0
		used := map[string]int{}
		o, failed, note, err := rt.each(ctx, n, in, 3, func(ctx context.Context, _ int, it flows.Item) (string, []flows.Item, error) {
			o := flows.Copy(it)
			dom := strings.TrimSpace(rt.fill(flows.Str(n, "domain"), it))
			if dom == "" {
				return "not found", []flows.Item{o}, nil
			}
			if err := rt.take(&lookups, max, "lookups"); err != nil {
				return "", nil, err
			}
			name := strings.TrimSpace(rt.fill(flows.Str(n, "name"), it))
			var risky *leadgen.Person
			riskySrc := ""
			var lastErr error
			for _, fd := range fds { // until one finds a valid email
				p, err := fd.FindNamed(ctx, dom, cat, name)
				if errors.Is(err, leadgen.ErrNotFound) {
					continue
				}
				if err != nil {
					lastErr = err
					continue
				}
				rt.mu.Lock()
				used[fd.Service]++
				rt.mu.Unlock()
				if p.Status == "valid" {
					risky, riskySrc = &p, fd.Service
					break
				}
				if risky == nil {
					pp := p
					risky, riskySrc = &pp, fd.Service
				}
			}
			if risky == nil {
				if lastErr != nil {
					return "", nil, lastErr
				}
				return "not found", []flows.Item{o}, nil
			}
			p := *risky
			o["dmEmail"], o["dmName"], o["dmTitle"], o["dmLinkedIn"], o["dmStatus"], o["dmSource"] = p.Email, p.Name, p.Title, p.LinkedIn, p.Status, riskySrc
			if use {
				o["email"] = p.Email
				if f := strings.Fields(p.Name); len(f) > 0 {
					o["firstName"] = f[0]
				}
			}
			if p.Status != "valid" {
				return "risky", []flows.Item{o}, nil
			}
			return "valid", []flows.Item{o}, nil
		})
		var parts []string
		for _, fd := range fds {
			if used[fd.Service] > 0 {
				parts = append(parts, fmt.Sprintf("%s %d", fd.Service, used[fd.Service]))
			}
		}
		if len(parts) > 0 {
			note = strings.TrimSpace("found by " + strings.Join(parts, ", ") + ". " + note)
		}
		return o, failed, note, err

	case "phone.format":
		field, country := flows.Str(n, "field"), flows.Str(n, "country")
		o = outs{}
		for _, it := range in {
			x := flows.Copy(it)
			if p := leadgen.NormPhone(flows.ValueText(flows.Get(it, field)), country); p != "" {
				x[field] = p
				x["whatsapp"] = "https://wa.me/" + strings.TrimPrefix(p, "+")
			}
			o.add("", x)
		}
		return o, 0, "", nil

	case "ai.write":
		prov, model := rt.provider(n)
		field := strings.TrimSpace(flows.Str(n, "field"))
		if field == "" {
			field = "message"
		}
		sys := strings.TrimSpace(flows.Str(n, "system"))
		if sys == "" {
			sys = rt.set.Business
		}
		sys += "\nAnswer with only the text asked for: no preamble, no quotes, no notes."
		return rt.each(ctx, n, in, rt.aiWorkers(prov), one(func(ctx context.Context, it flows.Item) (flows.Item, error) {
			ans, err := rt.ask(ctx, llm.Ask{Provider: prov, Model: model, System: sys, Prompt: rt.fill(flows.Str(n, "prompt"), it), MaxOut: 800})
			if err != nil {
				return nil, err
			}
			o := flows.Copy(it)
			o[field] = strings.Trim(strings.TrimSpace(ans), "\"")
			return o, nil
		}))

	case "ai.score":
		prov, model := rt.provider(n)
		icp := strings.TrimSpace(flows.Str(n, "icp"))
		if icp == "" {
			icp = rt.set.ICP
		}
		use := flows.List(flows.Str(n, "use"))
		opener := flows.Bool(n, "opener")
		return rt.each(ctx, n, in, rt.aiWorkers(prov), one(func(ctx context.Context, it flows.Item) (flows.Item, error) {
			var b strings.Builder
			for _, k := range use {
				if v := flows.ValueText(flows.Get(it, k)); strings.TrimSpace(v) != "" {
					if len(v) > 2500 {
						v = v[:2500]
					}
					b.WriteString(k + ": " + v + "\n")
				}
			}
			ask := "Our ideal customer:\n" + icp + "\n\nA prospect:\n" + b.String() +
				"\nScore how well this prospect fits our ideal customer, from 0 (not at all) to 100 (perfect), judging only from the details given. " +
				`Answer with a JSON object: {"score": number, "why": "one short sentence", "painPoint": "the main problem we could solve, a few words"`
			if opener {
				ask += `, "opener": "one natural, specific opening sentence for a cold email to them, mentioning something real from their details; no flattery, no greeting"`
			}
			ask += "}"
			ans, err := rt.ask(ctx, llm.Ask{Provider: prov, Model: model, System: rt.set.Business, Prompt: ask, JSON: true, MaxOut: 500})
			if err != nil {
				return nil, err
			}
			var r struct {
				Score     float64 `json:"score"`
				Why       string  `json:"why"`
				PainPoint string  `json:"painPoint"`
				Opener    string  `json:"opener"`
			}
			if err := llm.JSONObject(ans, &r); err != nil {
				return nil, errors.New("the AI's answer wasn't the JSON asked for")
			}
			r.Score = math.Max(0, math.Min(100, math.Round(r.Score)))
			o := flows.Copy(it)
			o["score"], o["tier"], o["why"], o["painPoint"] = r.Score, rt.set.Tier(r.Score), r.Why, r.PainPoint
			if opener {
				o["opener"] = r.Opener
			}
			return o, nil
		}))

	case "ai.extract":
		prov, model := rt.provider(n)
		pairs := flows.Pairs(n, "fields")
		if len(pairs) == 0 {
			return nil, 0, "", errors.New("name at least one field to fill")
		}
		var want strings.Builder
		for _, p := range pairs {
			want.WriteString(fmt.Sprintf("%q: %s\n", p[0], p[1]))
		}
		return rt.each(ctx, n, in, rt.aiWorkers(prov), one(func(ctx context.Context, it flows.Item) (flows.Item, error) {
			text := rt.fill(flows.Str(n, "from"), it)
			if len(text) > 12000 {
				text = text[:12000]
			}
			ans, err := rt.ask(ctx, llm.Ask{Provider: prov, Model: model, JSON: true, MaxOut: 800,
				System: "You pull facts out of text. Use only what the text says; leave a field empty when the text doesn't say.",
				Prompt: "Text:\n" + text + "\n\nAnswer with a JSON object with these keys:\n" + want.String()})
			if err != nil {
				return nil, err
			}
			var r map[string]any
			if err := llm.JSONObject(ans, &r); err != nil {
				return nil, errors.New("the AI's answer wasn't the JSON asked for")
			}
			o := flows.Copy(it)
			for _, p := range pairs {
				o[p[0]] = flows.ValueText(r[p[0]])
			}
			return o, nil
		}))

	case "lead.add":
		return rt.leadAdd(ctx, n, in)

	case "lead.update":
		return rt.each(ctx, n, in, 1, one(func(ctx context.Context, it flows.Item) (flows.Item, error) {
			id := flows.ValueText(it["leadId"])
			if id == "" {
				return nil, errors.New("this item has no lead (leadId)")
			}
			l, err := s.Store.Get(id)
			if err != nil {
				return nil, err
			}
			if st := flows.Str(n, "status"); st != "" && st != "Keep" {
				l.Stage = st
			}
			switch t := flows.Str(n, "temp"); t {
			case "", "Keep":
			case "From score":
				if v, ok := it["score"].(float64); ok {
					l.Temp = tempFor(rt.set.Tier(v))
				}
			default:
				l.Temp = t
			}
			if nx := strings.TrimSpace(rt.fill(flows.Str(n, "next"), it)); nx != "" {
				l.NextAction = nx
				l.Next = time.Now().In(ist).AddDate(0, 0, int(flows.Num(n, "nextIn"))).Format("2006-01-02")
			}
			if note := strings.TrimSpace(rt.fill(flows.Str(n, "note"), it)); note != "" {
				l.Notes = strings.TrimSpace(l.Notes + "\n\n" + note)
			}
			l.Tags = addTags(l.Tags, rt.fill(flows.Str(n, "tags"), it))
			if _, err := s.Store.Update(ctx, id, l); err != nil {
				return nil, err
			}
			return it, nil
		}))

	case "task.add":
		due := time.Now().In(ist).AddDate(0, 0, int(flows.Num(n, "due"))).Format("2006-01-02")
		mk := func(ctx context.Context, it flows.Item, notes string) (flows.Item, error) {
			r, err := s.Coll.Create(ctx, "tasks", coll.Rec{"title": trunc(rt.fill(flows.Str(n, "title"), it), 200), "due": due,
				"priority": flows.Str(n, "priority"), "notes": trunc(notes, 4000)})
			if err != nil {
				return nil, err
			}
			o := flows.Copy(it)
			o["taskId"] = str(r["_id"])
			return o, nil
		}
		if flows.Bool(n, "once") {
			var b strings.Builder
			for _, it := range in {
				b.WriteString(strings.TrimSpace(rt.fill(flows.Str(n, "notes"), it)) + "\n\n")
			}
			rt.extra["count"] = len(in)
			o1, err := mk(ctx, in[0], b.String())
			if err != nil {
				return nil, 0, "", err
			}
			return outs{"": {o1}}, 0, "one task for all", nil
		}
		return rt.each(ctx, n, in, 1, one(func(ctx context.Context, it flows.Item) (flows.Item, error) {
			return mk(ctx, it, rt.fill(flows.Str(n, "notes"), it))
		}))

	case "post.draft":
		return rt.each(ctx, n, in, 1, one(func(ctx context.Context, it flows.Item) (flows.Item, error) {
			r, err := s.Coll.Create(ctx, "posts", coll.Rec{"title": trunc(rt.fill(flows.Str(n, "title"), it), 200), "platform": "Instagram",
				"format": flows.Str(n, "format"), "status": "Drafting", "notes": trunc(rt.fill(flows.Str(n, "caption"), it), 2200), "endCard": true})
			if err != nil {
				return nil, err
			}
			o := flows.Copy(it)
			o["postId"] = str(r["_id"])
			return o, nil
		}))

	case "sheets.write":
		return rt.sheetsWrite(ctx, n, in)

	case "email.send":
		return rt.emailSend(ctx, n, in, "India")

	case "email.send.us":
		return rt.emailSend(ctx, n, in, "US")

	case "whatsapp.link":
		field := flows.Str(n, "phone")
		o = outs{}
		for _, it := range in {
			x := flows.Copy(it)
			if p := leadgen.NormPhone(flows.ValueText(flows.Get(it, field)), rt.set.Country); p != "" {
				x["whatsappLink"] = "https://wa.me/" + strings.TrimPrefix(p, "+") + "?text=" + url.QueryEscape(rt.fill(flows.Str(n, "text"), it))
			}
			o.add("", x)
		}
		return o, 0, "", nil

	case "email.me":
		if s.AdminEmail == "" {
			return nil, 0, "", errors.New("Studio has no admin email to send to")
		}
		rt.summaryExtras(in)
		subject := strings.TrimSpace(rt.fill(flows.Str(n, "subject"), in[0]))
		var body strings.Builder
		if intro := rt.fill(flows.Str(n, "intro"), in[0]); strings.TrimSpace(intro) != "" {
			body.WriteString(intro + "\n\n")
		}
		for _, it := range in {
			body.WriteString(strings.TrimSpace(rt.fill(flows.Str(n, "each"), it)) + "\n\n")
			if body.Len() > flows.MaxEmailLen {
				body.WriteString("…and more in Studio.\n")
				break
			}
		}
		body.WriteString("— Sent by the “" + rt.name() + "” workflow in Aftermorphe Studio.")
		if err := s.sendAdmin(ctx, subject, body.String()); err != nil {
			return nil, 0, "", err
		}
		return outs{"": in}, 0, "sent to " + s.AdminEmail, nil

	case "notify.chat":
		rt.summaryExtras(in)
		send := func(ctx context.Context, text string) error { return s.chatSend(ctx, flows.Str(n, "to"), text) }
		if flows.Bool(n, "each") {
			o, failed, note, err := rt.each(ctx, n, in, 1, one(func(ctx context.Context, it flows.Item) (flows.Item, error) {
				return it, send(ctx, rt.fill(flows.Str(n, "text"), it))
			}))
			return o, failed, note, err
		}
		if err := send(ctx, rt.fill(flows.Str(n, "text"), in[0])); err != nil {
			return nil, 0, "", err
		}
		return outs{"": in}, 0, "sent", nil

	case "report":
		days := int(flows.Num(n, "days"))
		if days <= 0 {
			days = 7
		}
		text, subject := s.flowReport(ctx, days)
		return outs{"": {{"subject": subject, "report": text}}}, 0, "", nil
	}
	return nil, 0, "", fmt.Errorf("Studio can't run %q blocks", n.Type)
}

func toAny(ss []string) []any {
	out := make([]any, len(ss))
	for i, s := range ss {
		out[i] = s
	}
	return out
}

func trunc(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n])
	}
	return s
}

// setValue keeps numbers as numbers so later rules can compare them
// (but not phone numbers or codes with leading zeros).
func setValue(s string) any {
	t := strings.TrimSpace(s)
	if t == "" || len(t) > 18 || strings.HasPrefix(t, "+") || (len(t) > 1 && t[0] == '0' && t[1] != '.') {
		return s
	}
	if f, err := strconv.ParseFloat(t, 64); err == nil && !math.IsInf(f, 0) && !math.IsNaN(f) {
		return f
	}
	return s
}

func limitN(n flows.Node, key string, def, max int) int {
	k := int(flows.Num(n, key))
	if k <= 0 {
		k = def
	}
	return min(k, max)
}

func tempFor(tier string) string {
	switch tier {
	case "HOT":
		return "Hot"
	case "WARM":
		return "Warm"
	}
	return "Cold"
}

func addTags(have []string, add string) []string {
	seen := map[string]bool{}
	for _, t := range have {
		seen[strings.ToLower(t)] = true
	}
	for _, t := range flows.List(add) {
		if !seen[strings.ToLower(t)] {
			have = append(have, t)
			seen[strings.ToLower(t)] = true
		}
	}
	return have
}

// summaryExtras sets {{count}} and {{names}} for summary messages.
func (rt *flowRT) summaryExtras(in []flows.Item) {
	var names []string
	for _, it := range in {
		if nm := flows.ValueText(it["name"]); nm != "" && len(names) < 30 {
			names = append(names, nm)
		}
	}
	rt.extra["count"], rt.extra["names"] = len(in), strings.Join(names, ", ")
}

// ---- AI ----

// defaultProvider is the admin's choice, or the first AI that's set up.
func (s *server) defaultProvider(set flows.Settings) string {
	ps := s.LLM.Providers()
	if set.AIProvider != "" {
		return set.AIProvider
	}
	for _, id := range []string{"gemini", "openai", "anthropic", "openrouter", "custom"} {
		for _, p := range ps {
			if p.ID == id && p.Ready {
				return id
			}
		}
	}
	return "gemini"
}

func (rt *flowRT) provider(n flows.Node) (prov, model string) {
	prov, model = strings.TrimSpace(flows.Str(n, "provider")), strings.TrimSpace(flows.Str(n, "model"))
	if prov == "" || prov == "default" {
		prov = rt.s.defaultProvider(rt.set)
		if model == "" && prov == rt.set.AIProvider {
			model = rt.set.AIModel
		}
	}
	return prov, model
}

// aiWorkers: Gemini's free tier allows about 10 requests a minute, so its
// calls go one at a time and spaced out; paid APIs take a few at once.
func (rt *flowRT) aiWorkers(prov string) int {
	if prov == "gemini" {
		return 1
	}
	return 3
}

func (rt *flowRT) ask(ctx context.Context, a llm.Ask) (string, error) {
	if err := rt.take(&rt.ai, rt.set.MaxAI, "AI calls"); err != nil {
		return "", err
	}
	if a.Provider == "gemini" && rt.ai > 1 && !rt.s.fastAI {
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case <-time.After(6500 * time.Millisecond):
		}
	}
	return rt.s.LLM.Complete(ctx, a)
}

// ---- Find ----

func (rt *flowRT) mapsSearch(ctx context.Context, n flows.Node, in []flows.Item) (outs, int, string, error) {
	s := rt.s
	maxT := flows.Str(n, "max")
	noWeb, minR, minN, keep := flows.Bool(n, "noWebsite"), flows.Num(n, "minRating"), flows.Num(n, "minReviews"), flows.Bool(n, "keep")
	seenQ, seenP := map[string]bool{}, map[string]bool{}
	o := outs{}
	found, searches := 0, 0
	for _, it := range in {
		q := strings.TrimSpace(rt.fill(flows.Str(n, "query"), it))
		if q == "" || seenQ[strings.ToLower(q)] {
			continue
		}
		seenQ[strings.ToLower(q)] = true
		if searches >= 25 {
			return o, 0, fmt.Sprintf("stopped after 25 searches; %d found, %d kept", found, len(o[""])), nil
		}
		searches++
		max := int(flows.Num(flows.Node{Type: n.Type, Cfg: map[string]any{"max": rt.fill(maxT, it)}}, "max"))
		if max <= 0 {
			max = 20
		}
		max = min(max, flows.MaxPlaces)
		fetch := max
		if noWeb {
			fetch = flows.MaxPlaces // most results have a website: look further to find enough without
		}
		ps, err := s.Places.Search(ctx, q, fetch)
		if err != nil {
			return o, 0, "", err
		}
		found += len(ps)
		kept := 0
		for _, p := range ps {
			if (noWeb && p.Website != "") || p.Rating < minR || float64(p.Reviews) < minN || seenP[p.ID] {
				continue
			}
			seenP[p.ID] = true
			x := flows.Item{}
			if keep {
				x = flows.Copy(it)
			}
			for k, v := range map[string]any{"name": p.Name, "address": p.Address, "phone": p.Phone, "website": p.Website,
				"rating": p.Rating, "reviews": float64(p.Reviews), "maps": p.MapsURL, "placeId": p.ID, "query": q} {
				x[k] = v
			}
			o.add("", x)
			if kept++; kept >= max {
				break
			}
		}
	}
	if searches == 1 {
		return o, 0, fmt.Sprintf("searched “%s”: %d found, %d kept", strings.Join(keys(seenQ), ""), found, len(o[""])), nil
	}
	return o, 0, fmt.Sprintf("%d searches: %d found, %d kept", searches, found, len(o[""])), nil
}

func keys(m map[string]bool) []string {
	var out []string
	for k := range m {
		out = append(out, k)
	}
	return out
}

func (rt *flowRT) httpRequest(ctx context.Context, n flows.Node, in []flows.Item) (outs, int, string, error) {
	secrets := map[string]any{}
	for i := 1; i <= 3; i++ {
		if nm := strings.TrimSpace(rt.s.Keys.Get("flowsecrets", fmt.Sprintf("n%d", i))); nm != "" {
			secrets[nm] = rt.s.Keys.Get("flowsecrets", fmt.Sprintf("v%d", i))
		}
	}
	extra := map[string]any{"secret": secrets}
	for k, v := range rt.extra {
		extra[k] = v
	}
	method := strings.ToUpper(flows.Str(n, "method"))
	field := strings.TrimSpace(flows.Str(n, "field"))
	if field == "" {
		field = "response"
	}
	client := rt.s.fetcher().Client()
	call := func(ctx context.Context, it flows.Item) (flows.Item, error) {
		if err := rt.take(&rt.http, flows.MaxHTTP, "requests"); err != nil {
			return nil, err
		}
		u := strings.TrimSpace(flows.Fill(flows.Str(n, "url"), it, extra))
		if pu, err := url.Parse(u); err != nil || (pu.Scheme != "https" && pu.Scheme != "http") || pu.Host == "" {
			return nil, errors.New("the URL must start with https:// (or http://)")
		}
		var body io.Reader
		if method != "GET" && method != "DELETE" {
			if b := strings.TrimSpace(flows.Fill(flows.Str(n, "body"), it, extra)); b != "" {
				body = strings.NewReader(b)
			}
		}
		req, err := http.NewRequestWithContext(ctx, method, u, body)
		if err != nil {
			return nil, errors.New("the request couldn't be made")
		}
		req.Header.Set("User-Agent", "AftermorpheStudio/1.0")
		req.Header.Set("Accept", "application/json, text/plain, */*")
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		for _, p := range flows.Pairs(n, "headers") {
			req.Header.Set(p[0], flows.Fill(p[1], it, extra))
		}
		resp, err := client.Do(req)
		if err != nil {
			if errors.Is(err, leadgen.ErrPrivate) {
				return nil, leadgen.ErrPrivate
			}
			return nil, fmt.Errorf("couldn't reach %s", req.URL.Host)
		}
		defer resp.Body.Close()
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		o := flows.Copy(it)
		o["status"] = float64(resp.StatusCode)
		var j any
		if json.Unmarshal(bytes.TrimSpace(raw), &j) == nil {
			o[field] = j
		} else {
			o[field] = trunc(string(raw), 20000)
		}
		if resp.StatusCode >= 400 {
			return nil, fmt.Errorf("%s answered %d", req.URL.Host, resp.StatusCode)
		}
		return o, nil
	}
	if flows.Bool(n, "once") {
		x, err := call(ctx, in[0])
		if err != nil {
			return nil, 0, "", err
		}
		return outs{"": {x}}, 0, "", nil
	}
	return rt.each(ctx, n, in, 3, func(ctx context.Context, _ int, it flows.Item) (string, []flows.Item, error) {
		x, err := call(ctx, it)
		if err != nil {
			return "", nil, err
		}
		return "", []flows.Item{x}, nil
	})
}

// ---- Shape ----

func (rt *flowRT) dedupe(ctx context.Context, n flows.Node, in []flows.Item) (outs, int, string, error) {
	s := rt.s
	keyT := flows.Str(n, "key")
	inSheet := map[string]bool{}
	if sh := google.SheetID(flows.Str(n, "sheet")); sh != "" {
		rows, err := s.Google.ReadSheet(ctx, sh, flows.Str(n, "tab"))
		if err != nil {
			return nil, 0, "", err
		}
		if len(rows) > 0 {
			col := -1
			for i, h := range rows[0] {
				if strings.EqualFold(strings.TrimSpace(h), strings.TrimSpace(flows.Str(n, "column"))) {
					col = i
				}
			}
			if col < 0 {
				return nil, 0, "", fmt.Errorf("the sheet has no column called %q", flows.Str(n, "column"))
			}
			for _, r := range rows[1:] {
				if col < len(r) && strings.TrimSpace(r[col]) != "" {
					inSheet[strings.ToLower(strings.TrimSpace(r[col]))] = true
				}
			}
		}
	}
	names := map[string]bool{}
	useLeads := flows.Bool(n, "leads")
	if useLeads {
		all, _ := s.Store.List()
		for _, l := range all {
			for _, v := range []string{l.Company, l.Name} {
				if v = normName(v); v != "" {
					names[v] = true
				}
			}
		}
	}
	seen := map[string]bool{}
	o := outs{}
	var inRun, inLeads, inSh int
	for _, it := range in {
		k := strings.ToLower(strings.TrimSpace(rt.fill(keyT, it)))
		if k != "" && seen[k] {
			inRun++
			continue
		}
		if useLeads {
			if _, dup := s.Store.FindDuplicate(flows.ValueText(it["email"]), flows.ValueText(it["phone"])); dup || names[normName(flows.ValueText(it["name"]))] {
				inLeads++
				continue
			}
		}
		if len(inSheet) > 0 && k != "" && inSheet[k] {
			inSh++
			continue
		}
		if k != "" {
			seen[k] = true
		}
		o.add("", it)
	}
	var parts []string
	if inRun > 0 {
		parts = append(parts, fmt.Sprintf("%d repeats", inRun))
	}
	if useLeads {
		parts = append(parts, fmt.Sprintf("%d already in Leads", inLeads))
	}
	if len(inSheet) > 0 {
		parts = append(parts, fmt.Sprintf("%d already in the sheet", inSh))
	}
	return o, 0, strings.Join(parts, ", "), nil
}

// ---- Studio ----

func (rt *flowRT) leadAdd(ctx context.Context, n flows.Node, in []flows.Item) (outs, int, string, error) {
	s := rt.s
	added := 0
	o, failed, note, err := rt.each(ctx, n, in, 1, func(ctx context.Context, _ int, it flows.Item) (string, []flows.Item, error) {
		m := map[string]string{}
		for _, p := range flows.Pairs(n, "map") {
			m[strings.ToLower(p[0])] = strings.TrimSpace(rt.fill(p[1], it))
		}
		get := func(k string) string {
			if v, ok := m[strings.ToLower(k)]; ok {
				return v
			}
			return strings.TrimSpace(flows.ValueText(it[k]))
		}
		name := get("name")
		if name == "" {
			return "", nil, nil
		}
		if _, dup := s.Store.FindDuplicate(get("email"), get("phone")); dup {
			return "", nil, nil
		}
		if err := rt.take(&rt.leads, rt.set.MaxLeads, "leads"); err != nil {
			return "", nil, err
		}
		temp := flows.Str(n, "temp")
		if temp == "From score" || temp == "" {
			temp = "Cold"
			if v, ok := it["score"].(float64); ok {
				temp = tempFor(rt.set.Tier(v))
			}
		}
		src := flows.Str(n, "source")
		if src == "" {
			src = "Cold outreach"
		}
		l := leads.Lead{Name: name, Company: firstNonEmpty(get("company"), name), Phone: get("phone"), Email: get("email"),
			Website: get("website"), Instagram: get("instagram"), City: get("city"), Industry: get("industry"), Service: rt.fill(flows.Str(n, "service"), it),
			Temp: temp, Source: src, Campaign: rt.name(), Tags: addTags([]string{"workflow"}, rt.fill(flows.Str(n, "tags"), it)),
			Notes: strings.TrimSpace(rt.fill(flows.Str(n, "notes"), it))}
		saved, err := s.Store.Create(ctx, l, "Workflow: "+rt.name())
		if err != nil {
			return "", nil, err
		}
		rt.mu.Lock()
		added++
		rt.mu.Unlock()
		x := flows.Copy(it)
		x["leadId"] = saved.ID
		return "", []flows.Item{x}, nil
	})
	return o, failed, strings.TrimSpace(fmt.Sprintf("%d added. %s", added, note)), err
}

// ---- chat ----

func (s *server) chatSend(ctx context.Context, where, text string) error {
	text = trunc(strings.TrimSpace(text), 3500)
	if text == "" {
		return errors.New("the message is empty")
	}
	var u string
	var body any
	switch where {
	case "Slack":
		u = s.Keys.Get("slack", "webhook")
		if u == "" {
			return errors.New("Slack isn't connected: add a webhook in Connections → Slack")
		}
		if pu, err := url.Parse(u); err != nil || pu.Scheme != "https" || (pu.Host != "hooks.slack.com" && s.SlackHost == "") || (s.SlackHost != "" && pu.Host != s.SlackHost) {
			return errors.New("the Slack webhook must be a https://hooks.slack.com/ link")
		}
		body = map[string]string{"text": text}
	default:
		tok, chat := s.Keys.Get("telegram", "token"), s.Keys.Get("telegram", "chat")
		if tok == "" || chat == "" {
			return errors.New("Telegram isn't connected: add your bot token and chat ID in Connections → Telegram")
		}
		base := "https://api.telegram.org"
		if s.TelegramBase != "" {
			base = s.TelegramBase
		}
		u = base + "/bot" + url.PathEscape(tok) + "/sendMessage"
		body = map[string]any{"chat_id": chat, "text": text, "disable_web_page_preview": true}
	}
	b, _ := json.Marshal(body)
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, u, bytes.NewReader(b))
	req.Header.Set("Content-Type", "application/json")
	c := &http.Client{Timeout: 15 * time.Second}
	resp, err := c.Do(req)
	if err != nil {
		return errors.New(where + " couldn't be reached")
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10))
	if resp.StatusCode >= 300 {
		return fmt.Errorf("%s said %d: check the details in Connections", where, resp.StatusCode)
	}
	return nil
}

// finders are the email finders set up in Connections, in the order a
// block lists them.
func (s *server) finders(order string) []leadgen.Finder {
	var out []leadgen.Finder
	seen := map[string]bool{}
	for _, name := range flows.List(order) {
		name = strings.ToLower(strings.ReplaceAll(strings.TrimSpace(name), " ", ""))
		if seen[name] {
			continue
		}
		seen[name] = true
		var key string
		switch name {
		case "anymailfinder", "hunter": // the "Decision-maker email finder" connection holds one of these
			if strings.EqualFold(strings.TrimSpace(s.Keys.Get("emailfinder", "service")), name) {
				key = s.Keys.Get("emailfinder", "key")
			}
		case "findymail", "leadmagic":
			key = s.Keys.Get(name, "key")
		}
		if key != "" {
			out = append(out, leadgen.Finder{Service: name, Key: key, Base: s.FinderBase})
		}
	}
	if len(out) == 0 && strings.TrimSpace(order) == "" {
		return s.finders("anymailfinder, findymail, leadmagic, hunter")
	}
	return out
}
