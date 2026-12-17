package httpapi

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/mail"
	"sort"
	"strings"
	"time"

	"github.com/aftermorphe/aftermorphe-studio/internal/coll"
	"github.com/aftermorphe/aftermorphe-studio/internal/flows"
	"github.com/aftermorphe/aftermorphe-studio/internal/google"
)

// ---- workflow settings (admin only: Studio has one login, and Claude's
// connector has no tool that reads or changes them) ----

func (s *server) flowSettings(ctx context.Context) flows.Settings {
	set := flows.DefaultSettings()
	if recs, err := s.Coll.List("flowsettings"); err == nil {
		for _, r := range recs {
			if str(r["title"]) == "settings" {
				_ = json.Unmarshal([]byte(str(r["json"])), &set)
			}
		}
	}
	return set.Fix()
}

func (s *server) flowSettingsGet(w http.ResponseWriter, r *http.Request) {
	set := s.flowSettings(r.Context())
	var names []string
	for i := 1; i <= 3; i++ {
		if nm := strings.TrimSpace(s.Keys.Get("flowsecrets", fmt.Sprintf("n%d", i))); nm != "" && s.Keys.Get("flowsecrets", fmt.Sprintf("v%d", i)) != "" {
			names = append(names, nm)
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"settings": set, "defaults": flows.DefaultSettings(), "providers": s.LLM.Providers(),
		"aiDefault": s.defaultProvider(set), "secrets": names, "gmail": s.Google.Configured(), "sentToday": s.sentToday()})
}

func (s *server) flowSettingsPut(w http.ResponseWriter, r *http.Request) {
	var set flows.Settings
	if err := readJSON(w, r, &set, 64<<10); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if set.ReplyTo != "" {
		if a, err := mail.ParseAddress(set.ReplyTo); err != nil || a.Address != strings.TrimSpace(set.ReplyTo) {
			writeErr(w, http.StatusBadRequest, "The reply-to address doesn't look like an email address.")
			return
		}
	}
	if r := strings.TrimSpace(set.USReplyTo); r != "" {
		if a, err := mail.ParseAddress(r); err != nil || a.Address != r {
			writeErr(w, http.StatusBadRequest, "The US reply-to address doesn't look like an email address.")
			return
		}
	}
	if set.AIProvider != "" {
		ok := false
		for _, p := range s.LLM.Providers() {
			ok = ok || p.ID == set.AIProvider
		}
		if !ok {
			writeErr(w, http.StatusBadRequest, "Choose one of the AI providers.")
			return
		}
	}
	set = set.Fix()
	b, _ := json.Marshal(set)
	rec := coll.Rec{"title": "settings", "json": string(b), "updated": time.Now().In(ist).Format("2006-01-02 15:04") + " by " + s.user(r)}
	recs, _ := s.Coll.List("flowsettings")
	var err error
	for _, x := range recs {
		if str(x["title"]) == "settings" {
			_, err = s.Coll.Update(r.Context(), "flowsettings", str(x["_id"]), rec)
			writeResult(w, err, set)
			return
		}
	}
	_, err = s.Coll.Create(r.Context(), "flowsettings", rec)
	writeResult(w, err, set)
}

func writeResult(w http.ResponseWriter, err error, v any) {
	if err != nil {
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"settings": v})
}

// ---- unsubscribe ----

func (s *server) unsubSig(email string) string {
	m := hmac.New(sha256.New, s.Sessions.Secret)
	m.Write([]byte("unsub|" + strings.ToLower(strings.TrimSpace(email))))
	return hex.EncodeToString(m.Sum(nil))[:24]
}

func (s *server) unsubLink(email string) string {
	e := base64.RawURLEncoding.EncodeToString([]byte(strings.ToLower(strings.TrimSpace(email))))
	return strings.TrimRight(s.PublicURL, "/") + "/u/" + e + "." + s.unsubSig(email)
}

func (s *server) unsubEmail(tok string) (string, bool) {
	e, sig, ok := strings.Cut(tok, ".")
	if !ok {
		return "", false
	}
	b, err := base64.RawURLEncoding.DecodeString(e)
	if err != nil || len(b) > 320 {
		return "", false
	}
	email := string(b)
	return email, hmac.Equal([]byte(sig), []byte(s.unsubSig(email)))
}

func (s *server) optedOut() map[string]bool {
	out := map[string]bool{}
	recs, _ := s.Coll.List("optouts")
	for _, r := range recs {
		out[strings.ToLower(strings.TrimSpace(str(r["email"])))] = true
	}
	return out
}

func (s *server) addOptout(ctx context.Context, email, why string) error {
	email = strings.ToLower(strings.TrimSpace(email))
	if s.optedOut()[email] {
		return nil
	}
	_, err := s.Coll.Create(ctx, "optouts", coll.Rec{"email": email, "at": time.Now().In(ist).Format("2006-01-02 15:04"), "why": why})
	if err == nil { // drop anything still waiting to go to them
		recs, _ := s.Coll.List("outbox")
		for _, r := range recs {
			if strings.EqualFold(str(r["to"]), email) && (str(r["status"]) == "Draft" || str(r["status"]) == "Queued") {
				up := plain(r)
				up["status"], up["error"] = "Skipped", "unsubscribed"
				_, _ = s.Coll.Update(ctx, "outbox", str(r["_id"]), up)
			}
		}
	}
	return err
}

const unsubPage = `<!DOCTYPE html><html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><title>Unsubscribe</title>
<style>body{font:16px/1.5 system-ui,sans-serif;background:#f6f4ef;color:#222;display:grid;place-items:center;min-height:100vh;margin:0}main{background:#fff;padding:32px;border-radius:14px;max-width:420px;box-shadow:0 2px 16px #0001;text-align:center}button{font:inherit;padding:10px 22px;border:0;border-radius:99px;background:#222;color:#fff;cursor:pointer}</style></head><body><main>%s</main></body></html>`

// unsubscribe: GET shows a button (so link scanners don't unsubscribe
// people); POST, from the button or a mail app's one-click unsubscribe,
// adds the address to the Unsubscribed list.
func (s *server) unsubscribe(w http.ResponseWriter, r *http.Request) {
	email, ok := s.unsubEmail(r.PathValue("tok"))
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	if !ok {
		w.WriteHeader(http.StatusNotFound)
		fmt.Fprintf(w, unsubPage, "<p>This unsubscribe link isn't valid.</p>")
		return
	}
	if r.Method == http.MethodPost {
		if !s.formLimit.Allow(s.clientIP(r)) {
			w.WriteHeader(http.StatusTooManyRequests)
			fmt.Fprintf(w, unsubPage, "<p>Please try again in a minute.</p>")
			return
		}
		if err := s.addOptout(r.Context(), email, "unsubscribe link"); err != nil {
			w.WriteHeader(http.StatusBadGateway)
			fmt.Fprintf(w, unsubPage, "<p>Something went wrong. Please reply to the email with “unsubscribe” instead.</p>")
			return
		}
		fmt.Fprintf(w, unsubPage, "<h2>You're unsubscribed</h2><p>"+html.EscapeString(email)+" won't get any more emails from us.</p>")
		return
	}
	fmt.Fprintf(w, unsubPage, `<h2>Unsubscribe?</h2><p>Stop emails to `+html.EscapeString(email)+`.</p><form method="post"><button>Unsubscribe</button></form>`)
}

// ---- sending ----

func (s *server) outboxList() []coll.Rec {
	recs, _ := s.Coll.List("outbox")
	return recs
}

// regionOf is an Outbox email's region ("" from before regions: India).
func regionOf(r coll.Rec) string {
	if str(r["region"]) == "US" {
		return "US"
	}
	return "India"
}

// sentToday counts a region's outreach emails sent today, by the region's
// own calendar ("" counts every region, by India's).
func (s *server) sentToday(region ...string) int {
	reg := ""
	if len(region) > 0 {
		reg = region[0]
	}
	loc := ist
	if reg == "US" {
		loc = s.flowSettings(context.Background()).RegionOf("US").Loc
	}
	day := time.Now().In(loc).Format("2006-01-02")
	n := 0
	for _, r := range s.outboxList() {
		if str(r["status"]) != "Sent" || (reg != "" && regionOf(r) != reg) {
			continue
		}
		t, err := time.ParseInLocation("2006-01-02 15:04:05", str(r["sent"]), ist)
		if err == nil && t.In(loc).Format("2006-01-02") == day {
			n++
		}
	}
	return n
}

// sendOne sends one Outbox email now and records the result.
func (s *server) sendOne(ctx context.Context, rec coll.Rec, set flows.Settings) (coll.Rec, error) {
	to := strings.ToLower(strings.TrimSpace(str(rec["to"])))
	up := plain(rec)
	if s.optedOut()[to] {
		up["status"], up["error"] = "Skipped", "unsubscribed"
		saved, _ := s.Coll.Update(ctx, "outbox", str(rec["_id"]), up)
		return saved, errors.New(to + " has unsubscribed")
	}
	if !s.Google.Configured() {
		return rec, errors.New("Gmail isn't connected: connect Google in Connections")
	}
	reg := set.RegionOf(regionOf(rec))
	if reg.Name == "US" && strings.TrimSpace(reg.Postal) == "" {
		return rec, errors.New("add your postal address under US outreach in Workflow settings before sending to the US")
	}
	_, err := s.Google.SendEmail(ctx, google.Email{To: []string{to}, Subject: str(rec["subject"]), Body: str(rec["body"]),
		FromName: reg.Sender, ReplyTo: reg.ReplyTo, Unsubscribe: s.unsubLink(to)})
	if err != nil {
		up["status"], up["error"] = "Failed", trunc(err.Error(), 480)
	} else {
		up["status"], up["error"], up["sent"] = "Sent", "", time.Now().In(ist).Format("2006-01-02 15:04:05")
	}
	saved, uerr := s.Coll.Update(ctx, "outbox", str(rec["_id"]), up)
	if uerr != nil {
		s.Log.Warn("outbox not updated", "err", logErr(uerr))
		saved = up
	}
	return saved, err
}

// sendQueued sends queued Outbox emails inside the admin's sending hours,
// spaced out and up to the daily limit. Runs every minute with the
// scheduler, so a big batch goes out over the day.
func (s *server) sendQueued(ctx context.Context) int {
	if !s.sendMu.TryLock() {
		return 0
	}
	defer s.sendMu.Unlock()
	set := s.flowSettings(ctx)
	now := time.Now()
	room := map[string]int{}
	for _, reg := range []string{"India", "US"} {
		if rg := set.RegionOf(reg); rg.Open(now) {
			room[reg] = rg.Cap - s.sentToday(reg)
		}
	}
	var q []coll.Rec
	for _, r := range s.outboxList() {
		if str(r["status"]) == "Queued" && room[regionOf(r)] > 0 {
			q = append(q, r)
		}
	}
	if len(q) == 0 {
		return 0
	}
	sort.Slice(q, func(i, j int) bool { return str(q[i]["created"]) < str(q[j]["created"]) })
	perTick := max(1, 60/set.GapSecs)
	sent := 0
	for _, r := range q {
		if sent >= perTick || ctx.Err() != nil {
			break
		}
		if room[regionOf(r)] <= 0 {
			continue
		}
		if sent > 0 {
			select {
			case <-ctx.Done():
				return sent
			case <-time.After(time.Duration(set.GapSecs) * time.Second):
			}
		}
		if _, err := s.sendOne(ctx, r, set); err == nil {
			sent++
			room[regionOf(r)]--
		}
	}
	return sent
}

// emailSend is the "Email them" block.
func (rt *flowRT) emailSend(ctx context.Context, n flows.Node, in []flows.Item, region string) (outs, int, string, error) {
	s := rt.s
	reg := rt.set.RegionOf(region)
	if reg.Name == "US" && strings.TrimSpace(reg.Postal) == "" {
		return nil, 0, "", errors.New("US emails must show your postal address (US law, CAN-SPAM): add it under US outreach in Workflow settings")
	}
	draft := !strings.HasPrefix(flows.Str(n, "mode"), "Send")
	if !draft && !s.Google.Configured() {
		return nil, 0, "", errors.New("Gmail isn't connected: connect Google in Connections, or choose Draft")
	}
	rt.mu.Lock()
	if rt.optout == nil {
		rt.optout = s.optedOut()
		rt.sent = map[string]bool{}
		cut := time.Now().In(ist).AddDate(0, 0, -30).Format("2006-01-02")
		for _, r := range s.outboxList() {
			st := str(r["status"])
			if st == "Draft" || st == "Queued" || (st == "Sent" && str(r["sent"]) >= cut) {
				rt.sent[strings.ToLower(str(r["to"]))] = true
			}
		}
	}
	rt.mu.Unlock()
	blocked := rt.set.Rules().Blocked
	var subjects []string
	for _, l := range strings.Split(flows.Str(n, "subject"), "\n") {
		if l = strings.TrimSpace(l); l != "" {
			subjects = append(subjects, l)
		}
	}
	if len(subjects) == 0 {
		return nil, 0, "", errors.New("add a subject")
	}
	onlyValid := flows.Bool(n, "onlyValid")
	var skipped, unsub, repeat, notValid int
	o, failed, note, err := rt.each(ctx, n, in, 1, func(ctx context.Context, i int, it flows.Item) (string, []flows.Item, error) {
		to := strings.ToLower(strings.TrimSpace(rt.fill(flows.Str(n, "to"), it)))
		x := flows.Copy(it)
		x["sent"] = false
		a, perr := mail.ParseAddress(to)
		switch {
		case to == "" || perr != nil || a.Address != to:
			skipped++
			return "", []flows.Item{x}, nil
		case onlyValid && it["emailStatus"] != nil && flows.ValueText(it["emailStatus"]) != "valid":
			notValid++
			return "", []flows.Item{x}, nil
		case rt.optout[to]:
			unsub++
			return "", []flows.Item{x}, nil
		case isBlocked(to, blocked):
			skipped++
			return "", []flows.Item{x}, nil
		}
		rt.mu.Lock()
		dup := rt.sent[to]
		rt.sent[to] = true
		rt.mu.Unlock()
		if dup {
			repeat++
			return "", []flows.Item{x}, nil
		}
		subj := strings.TrimSpace(rt.fill(subjects[i%len(subjects)], it))
		body := strings.TrimSpace(rt.fill(flows.Str(n, "body"), it))
		if subj == "" || body == "" {
			return "", nil, errors.New("the subject or message came out empty")
		}
		if sig := strings.TrimSpace(reg.Signature); sig != "" {
			body += "\n\n" + sig
		}
		if pa := strings.TrimSpace(reg.Postal); pa != "" {
			body += "\n\n" + pa
		}
		body += "\n\n" + strings.ReplaceAll(rt.set.Unsubscribe, "{{link}}", s.unsubLink(to))
		status := "Draft"
		if !draft {
			status = "Queued"
		}
		check := strings.TrimSpace(flows.ValueText(it["emailStatus"]) + " " + flows.ValueText(it["verified"]))
		rec, err := s.Coll.Create(ctx, "outbox", coll.Rec{"subject": trunc(subj, 290), "to": to, "name": trunc(flows.ValueText(it["name"]), 150), "status": status,
			"body": trunc(body, 9900), "flow": trunc(rt.name(), 150), "flowId": str(rt.rec["_id"]), "lead": flows.ValueText(it["leadId"]),
			"check": trunc(check, 190), "region": reg.Name, "created": time.Now().In(ist).Format("2006-01-02 15:04:05")})
		if err != nil {
			return "", nil, err
		}
		x["outboxId"], x["subjectUsed"] = str(rec["_id"]), subj
		return "", []flows.Item{x}, nil
	})
	verb := "drafted in the Outbox"
	if !draft {
		verb = "queued to send"
	}
	made := 0
	for _, x := range o[""] {
		if x["outboxId"] != nil {
			made++
		}
	}
	parts := []string{fmt.Sprintf("%d %s", made, verb)}
	for _, p := range []struct {
		n int
		w string
	}{{notValid, "didn't pass the email check"}, {unsub, "unsubscribed"}, {repeat, "already emailed in the last 30 days"}, {skipped, "had no usable address"}} {
		if p.n > 0 {
			parts = append(parts, fmt.Sprintf("%d %s", p.n, p.w))
		}
	}
	if note != "" {
		parts = append(parts, note)
	}
	return o, failed, strings.Join(parts, ", "), err
}

func isBlocked(addr string, blocked []string) bool {
	dom := addr[strings.LastIndex(addr, "@")+1:]
	for _, b := range blocked {
		b = strings.ToLower(strings.TrimSpace(b))
		if b != "" && (b == addr || b == dom || strings.HasSuffix(dom, "."+b)) {
			return true
		}
	}
	return false
}

// ---- Outbox HTTP ----

func (s *server) outboxGet(w http.ResponseWriter, r *http.Request) {
	_ = s.Coll.Fresh(r.Context(), "outbox", 20*time.Second)
	recs := s.outboxList()
	sort.Slice(recs, func(i, j int) bool { return str(recs[i]["created"]) > str(recs[j]["created"]) })
	if len(recs) > 500 {
		recs = recs[:500]
	}
	set := s.flowSettings(r.Context())
	var regions []map[string]any
	for _, name := range []string{"India", "US"} {
		rg := set.RegionOf(name)
		regions = append(regions, map[string]any{"name": name, "sentToday": s.sentToday(name), "cap": rg.Cap, "window": rg.From + "–" + rg.To, "zone": rg.Loc.String(),
			"open": rg.Open(time.Now()), "weekdays": rg.Weekdays, "ready": name != "US" || strings.TrimSpace(rg.Postal) != ""})
	}
	writeJSON(w, http.StatusOK, map[string]any{"emails": recs, "regions": regions, "sentToday": s.sentToday("India"), "dailyCap": set.DailyCap,
		"window": set.SendFrom + "–" + set.SendTo, "open": set.RegionOf("India").Open(time.Now()), "gmail": s.Google.Configured(),
		"optouts": len(s.optedOut())})
}

// outboxAct: approve (queue), send now, discard or edit Outbox emails.
func (s *server) outboxAct(w http.ResponseWriter, r *http.Request) {
	var in struct {
		IDs     []string `json:"ids"`
		Do      string   `json:"do"` // queue, send, discard, edit, draft
		Subject string   `json:"subject"`
		Body    string   `json:"body"`
		To      string   `json:"to"`
	}
	if err := readJSON(w, r, &in, 64<<10); err != nil || len(in.IDs) == 0 || len(in.IDs) > 200 {
		writeErr(w, http.StatusBadRequest, "Choose the emails.")
		return
	}
	byID := map[string]coll.Rec{}
	for _, x := range s.outboxList() {
		byID[str(x["_id"])] = x
	}
	set := s.flowSettings(r.Context())
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), 4*time.Minute)
	defer cancel()
	done, errs := 0, []string{}
	for _, id := range in.IDs {
		rec, ok := byID[id]
		if !ok {
			continue
		}
		st := str(rec["status"])
		up := plain(rec)
		switch in.Do {
		case "edit":
			if st != "Draft" && st != "Queued" && st != "Failed" {
				errs = append(errs, "only unsent emails can be changed")
				continue
			}
			if strings.TrimSpace(in.Subject) != "" {
				up["subject"] = trunc(strings.TrimSpace(in.Subject), 290)
			}
			if strings.TrimSpace(in.Body) != "" {
				up["body"] = trunc(in.Body, 9900)
			}
			if t := strings.ToLower(strings.TrimSpace(in.To)); t != "" {
				if a, err := mail.ParseAddress(t); err != nil || a.Address != t {
					writeErr(w, http.StatusBadRequest, "That address doesn't look like an email address.")
					return
				}
				up["to"] = t
			}
		case "queue":
			if st != "Draft" && st != "Failed" {
				continue
			}
			up["status"], up["error"] = "Queued", ""
		case "draft":
			if st != "Queued" {
				continue
			}
			up["status"] = "Draft"
		case "discard":
			if st == "Sent" {
				continue
			}
			up["status"] = "Discarded"
		case "send":
			if st != "Draft" && st != "Queued" && st != "Failed" {
				continue
			}
			if rg := set.RegionOf(regionOf(rec)); s.sentToday(rg.Name) >= rg.Cap {
				errs = append(errs, fmt.Sprintf("today's %s limit of %d emails is reached (Workflow settings)", rg.Name, rg.Cap))
				break
			}
			if done > 0 {
				select {
				case <-ctx.Done():
				case <-time.After(time.Duration(min(set.GapSecs, 20)) * time.Second):
				}
			}
			if _, err := s.sendOne(ctx, rec, set); err != nil {
				errs = append(errs, err.Error())
				continue
			}
			done++
			continue
		default:
			writeErr(w, http.StatusBadRequest, "Unknown action.")
			return
		}
		if _, err := s.Coll.Update(ctx, "outbox", id, up); err != nil {
			errs = append(errs, err.Error())
			continue
		}
		done++
	}
	res := map[string]any{"done": done}
	if len(errs) > 0 {
		res["error"] = errs[0]
	}
	writeJSON(w, http.StatusOK, res)
}

// optoutAdd lets the admin unsubscribe someone by hand (they replied "no").
func (s *server) optoutAdd(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Email string `json:"email"`
	}
	if err := readJSON(w, r, &in, 4<<10); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	e := strings.ToLower(strings.TrimSpace(in.Email))
	if a, err := mail.ParseAddress(e); err != nil || a.Address != e {
		writeErr(w, http.StatusBadRequest, "That doesn't look like an email address.")
		return
	}
	if err := s.addOptout(r.Context(), e, "added by "+s.user(r)); err != nil {
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// ---- webhook trigger ----

func (s *server) hookSig(id string) string {
	m := hmac.New(sha256.New, s.Sessions.Secret)
	m.Write([]byte("flowhook|" + id))
	return hex.EncodeToString(m.Sum(nil))[:32]
}

func (s *server) flowHookLink(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if _, ok := s.flowRec(id); !ok {
		writeErr(w, http.StatusNotFound, "No such workflow.")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"url": strings.TrimRight(s.PublicURL, "/") + "/hook/" + id + "/" + s.hookSig(id)})
}

// flowHook starts a webhook workflow with the JSON it was sent.
func (s *server) flowHook(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !hmac.Equal([]byte(r.PathValue("sig")), []byte(s.hookSig(id))) {
		http.NotFound(w, r)
		return
	}
	if !s.formLimit.Allow("hook|" + id) {
		writeErr(w, http.StatusTooManyRequests, "Too many calls; try again in a minute.")
		return
	}
	rec, ok := s.flowRec(id)
	if !ok {
		http.NotFound(w, r)
		return
	}
	if on, _ := rec["on"].(bool); !on || str(rec["trigger"]) != "trigger.webhook" {
		writeErr(w, http.StatusConflict, "This workflow is off or doesn't start with a webhook.")
		return
	}
	raw, err := io.ReadAll(io.LimitReader(r.Body, 256<<10))
	if err != nil {
		writeErr(w, http.StatusBadRequest, "Couldn't read the request.")
		return
	}
	var items []flows.Item
	if len(strings.TrimSpace(string(raw))) > 0 {
		items = flows.ParseItems(string(raw))
		if len(items) == 0 {
			writeErr(w, http.StatusBadRequest, "Send a JSON object or a list of objects.")
			return
		}
	}
	if len(items) == 0 {
		items = []flows.Item{{}}
	}
	for k, v := range r.URL.Query() { // ?city=Pune adds a field to every item
		for _, it := range items {
			if _, has := it[k]; !has && len(v) > 0 {
				it[k] = v[0]
			}
		}
	}
	if len(items) > flows.MaxItems {
		items = items[:flows.MaxItems]
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 9*time.Minute)
		defer cancel()
		s.runFlow(ctx, rec, items, "Webhook")
	}()
	writeJSON(w, http.StatusAccepted, map[string]any{"started": true, "items": len(items)})
}
