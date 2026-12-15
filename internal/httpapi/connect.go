package httpapi

// Easier client connection for audits.
//
//  1. Public preview: from just the Instagram handle, Business Discovery reads
//     the account's public profile and recent posts (likes, comments, views)
//     with no permission from the client. The client's page shows it at once,
//     and it seeds the audit's data.
//  2. Requested access: the client gives their ad account ID (and optionally a
//     Facebook Page ID) and Studio sends Meta's read-only access request; they
//     approve it in Business Suite. Instagram can't be requested through the
//     API, so the client still shares it once as a partner. Studio then checks
//     what has been shared, assigns it to its own system user and pulls the
//     data by itself.

import (
	"context"
	"errors"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/aftermorphe/aftermorphe-studio/internal/audit"
	"github.com/aftermorphe/aftermorphe-studio/internal/coll"
	"github.com/aftermorphe/aftermorphe-studio/internal/meta"
)

// ---- 1. public preview ----

type previewView struct {
	Account     audit.Account    `json:"account"`
	Posts       int              `json:"posts"`
	AvgLikes    float64          `json:"avgLikes"`
	AvgComments float64          `json:"avgComments"`
	ER          float64          `json:"er"` // interactions ÷ followers, percent
	ReelShare   float64          `json:"reelShare"`
	Top         []audit.PostCard `json:"top"`
	Err         string           `json:"error,omitempty"`
	at          time.Time
	data        audit.Dataset
}

var (
	previewMu    sync.Mutex
	previewCache = map[string]*previewView{}
	discoveryMu  sync.Mutex
	discoveryIG  string // found once when META_DISCOVERY_IG isn't set
)

var handleRe = regexp.MustCompile(`^[A-Za-z0-9._]{1,30}$`)

// cleanHandle accepts @name, name or an instagram.com link.
func cleanHandle(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.Index(s, "instagram.com/"); i >= 0 {
		s = s[i+len("instagram.com/"):]
		if j := strings.IndexAny(s, "/?#"); j >= 0 {
			s = s[:j]
		}
	}
	s = strings.TrimPrefix(s, "@")
	if !handleRe.MatchString(s) {
		return ""
	}
	return strings.ToLower(s)
}

// viaIG is the Studio-side Instagram account Business Discovery runs as.
func (s *server) viaIG(ctx context.Context) string {
	if s.Meta == nil {
		return ""
	}
	if s.Meta.DiscoveryIG != "" {
		return s.Meta.DiscoveryIG
	}
	discoveryMu.Lock()
	defer discoveryMu.Unlock()
	if discoveryIG == "" {
		igs, _, _ := s.Meta.Assets(ctx)
		for _, g := range igs {
			if g.Ready {
				discoveryIG = g.ID
				break
			}
		}
	}
	return discoveryIG
}

// preview reads (or returns the cached, under an hour old) public preview.
func (s *server) preview(ctx context.Context, handle string) *previewView {
	handle = cleanHandle(handle)
	if handle == "" || !s.Meta.Configured() {
		return nil
	}
	previewMu.Lock()
	if p, ok := previewCache[handle]; ok && time.Since(p.at) < time.Hour {
		previewMu.Unlock()
		return p
	}
	previewMu.Unlock()
	p := &previewView{at: time.Now()}
	via := s.viaIG(ctx)
	if via == "" {
		p.Err = "Public previews need one of Aftermorphe's Instagram accounts connected to Studio."
	} else if d, err := s.Meta.Discover(ctx, via, handle); err != nil {
		p.Err = err.Error()
	} else {
		p.data = d
		r := audit.Analyze(d, time.Time{}, time.Time{})
		p.Account, p.Posts, p.ER, p.ReelShare = d.Account, r.Posts, r.AvgER, r.ReelShare
		var likes, comments []float64
		for _, x := range d.Posts {
			likes, comments = append(likes, x.Likes), append(comments, x.Comments)
		}
		p.AvgLikes, p.AvgComments = avg(likes), avg(comments)
		p.Top = r.Top[:min(3, len(r.Top))]
	}
	previewMu.Lock()
	if len(previewCache) > 500 {
		previewCache = map[string]*previewView{}
	}
	previewCache[handle] = p
	previewMu.Unlock()
	return p
}

func avg(xs []float64) float64 {
	n, t := 0.0, 0.0
	for _, x := range xs {
		if x >= 0 {
			n++
			t += x
		}
	}
	if n == 0 {
		return -1
	}
	return float64(int(t/n*10+0.5)) / 10
}

// seedPreview adds the public preview to a new audit's data, so there is
// something to look at before the client connects.
func (s *server) seedPreview(rec coll.Rec) {
	if !s.Meta.Configured() || s.Google == nil || !s.Google.Configured() || cleanHandle(str(rec["handle"])) == "" {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
		defer cancel()
		p := s.preview(ctx, str(rec["handle"]))
		if p == nil || p.Err != "" || len(p.data.Posts) == 0 {
			return
		}
		if cur, ok := s.auditByID(str(rec["_id"])); ok {
			ch := map[string]any{}
			if p.Account.ID != "" && str(cur["ig"]) == "" {
				ch["ig"] = p.Account.ID
			}
			_, _, _ = s.addData(ctx, cur, p.data, ch)
		}
	}()
}

// ---- 2. requested access ----

type connectState struct {
	Instagram string    `json:"instagram"` // connected, shared, waiting
	AdAccount string    `json:"adAccount"` // connected, requested, shared, waiting, none
	Note      string    `json:"note,omitempty"`
	Pulling   bool      `json:"pulling,omitempty"`
	Checked   time.Time `json:"checked"`
}

var (
	connectMu    sync.Mutex
	connectCache = map[string]connectState{}
	pulling      = map[string]bool{}
	systemUser   string
	assignDenied bool                // the system user may not assign (Employee role): stop trying
	notified     = map[string]bool{} // shared assets Aftermorphe has been emailed about
)

var adAcctRe = regexp.MustCompile(`^(act_)?[0-9]{5,25}$`)
var pageIDRe = regexp.MustCompile(`^[0-9]{5,25}$`)

// auditRequest sends Meta's read-only access requests for the client's ad
// account and, optionally, Facebook Page.
func (s *server) auditRequest(w http.ResponseWriter, r *http.Request) {
	if !s.auditLimit.Allow(s.clientIP(r)) {
		writeErr(w, http.StatusTooManyRequests, "Please wait a minute.")
		return
	}
	rec, ok := s.auditByToken(r.PathValue("token"))
	if !ok {
		writeErr(w, http.StatusNotFound, "This audit link isn't valid.")
		return
	}
	if !s.Meta.Configured() || s.Meta.Business == "" {
		writeErr(w, http.StatusServiceUnavailable, "Requests aren't set up yet. Please share access by hand using the steps on this page.")
		return
	}
	var in struct {
		AdAccount string `json:"adAccount"`
		Page      string `json:"page"`
	}
	if err := readJSON(w, r, &in, 4<<10); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	act := strings.ReplaceAll(strings.TrimSpace(in.AdAccount), " ", "")
	page := strings.TrimSpace(in.Page)
	if act == "" && page == "" {
		writeErr(w, http.StatusBadRequest, "Add your ad account ID.")
		return
	}
	if act != "" && !adAcctRe.MatchString(act) {
		writeErr(w, http.StatusBadRequest, "That doesn't look like an ad account ID: it's a number like 619238401064656 (Ads Manager shows it at the top, or in the address bar after act=).")
		return
	}
	if page != "" && !pageIDRe.MatchString(page) {
		writeErr(w, http.StatusBadRequest, "The Page ID is a number (Page settings → Page transparency or About).")
		return
	}
	if act != "" && !strings.HasPrefix(act, "act_") {
		act = "act_" + act
	}
	res := map[string]any{}
	ch := map[string]any{}
	if act != "" {
		ch["adAccount"] = act
		if err := s.Meta.RequestAdAccount(r.Context(), act); err != nil {
			res["adAccount"] = map[string]any{"ok": false, "error": requestErr(err)}
		} else {
			res["adAccount"] = map[string]any{"ok": true}
		}
	}
	if page != "" {
		if err := s.Meta.RequestPage(r.Context(), page); err != nil {
			res["page"] = map[string]any{"ok": false, "error": requestErr(err)}
		} else {
			res["page"] = map[string]any{"ok": true}
		}
	}
	if st := str(rec["status"]); st == "" || st == "Waiting for data" {
		ch["status"] = "Access requested"
	}
	ch["notes"] = clipStr(strings.TrimSpace(str(rec["notes"])+"\nAccess requested from the client page on "+time.Now().In(ist).Format("2 Jan 2006 15:04")+" ("+strings.Trim(act+" "+page, " ")+")"), 2000)
	if _, err := s.saveAudit(r.Context(), rec, ch); err != nil {
		writeErr(w, http.StatusBadGateway, "Couldn't save that. Please try again.")
		return
	}
	connectMu.Lock()
	delete(connectCache, str(rec["_id"]))
	connectMu.Unlock()
	writeJSON(w, http.StatusOK, res)
}

// requestErr explains a refused request in the client's terms.
func requestErr(err error) string {
	var me *meta.Error
	if errors.As(err, &me) {
		switch {
		case strings.Contains(strings.ToLower(me.Msg), "already"):
			return "Aftermorphe already has access or a request is waiting: check Business Suite → Requests."
		case me.Code == 100:
			return "Meta couldn't find that ID. Check it, or share access by hand with the steps below."
		}
	}
	return "Meta didn't accept the request (" + err.Error() + "). Please share access by hand with the steps below."
}

// auditStatus reports what the client has connected, checking Meta when the
// last check is over a minute old, and starts the pull once it can.
func (s *server) auditStatus(w http.ResponseWriter, r *http.Request) {
	rec, ok := s.auditByToken(r.PathValue("token"))
	if !ok {
		writeErr(w, http.StatusNotFound, "This audit link isn't valid.")
		return
	}
	st := s.connectState(r.Context(), rec, false)
	writeJSON(w, http.StatusOK, map[string]any{"status": str(rec["status"]), "connect": st})
}

// auditSync is the admin's "Check access" button.
func (s *server) auditSync(w http.ResponseWriter, r *http.Request) {
	rec, ok := s.auditByID(r.PathValue("id"))
	if !ok {
		writeErr(w, http.StatusNotFound, "No such audit.")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"connect": s.connectState(r.Context(), rec, true)})
}

func (s *server) connectState(ctx context.Context, rec coll.Rec, force bool) connectState {
	id := str(rec["_id"])
	connectMu.Lock()
	c, ok := connectCache[id]
	c.Pulling = pulling[id]
	connectMu.Unlock()
	if ok && !force && time.Since(c.Checked) < time.Minute {
		return c
	}
	if !s.Meta.Configured() {
		return connectState{Instagram: "waiting", AdAccount: "none", Checked: time.Now()}
	}
	ctx, cancel := context.WithTimeout(ctx, 40*time.Second)
	defer cancel()
	c = s.syncAccess(ctx, rec)
	connectMu.Lock()
	connectCache[id] = c
	c.Pulling = pulling[id]
	connectMu.Unlock()
	return c
}

// syncAccess matches what clients have shared against this audit, assigns it
// to Studio's system user, and starts the pull when something new is readable.
func (s *server) syncAccess(ctx context.Context, rec coll.Rec) connectState {
	c := connectState{Instagram: "waiting", AdAccount: "none", Checked: time.Now()}
	handle := cleanHandle(str(rec["handle"]))
	igID := str(rec["ig"])
	if igID == "" && handle != "" {
		if p := s.preview(ctx, handle); p != nil && p.Account.ID != "" {
			igID = p.Account.ID
		}
	}
	act := str(rec["adAccount"])
	if act != "" {
		c.AdAccount = "waiting"
	}
	igOK := igID != "" && s.Meta.Readable(ctx, igID)
	adOK := act != "" && s.Meta.Readable(ctx, act)
	if !igOK || (act != "" && !adOK) {
		assets, err := s.Meta.ClientAssets(ctx)
		if err != nil {
			c.Note = "Couldn't check shared accounts: " + err.Error()
		}
		uid := s.systemUserID(ctx)
		for _, a := range assets {
			switch {
			case a.Kind == "instagram" && !igOK && handle != "" && strings.EqualFold(a.Username, handle):
				c.Instagram = "shared"
				s.assignOrNotify(ctx, rec, a, uid, &c)
			case a.Kind == "ad_account" && !adOK && act != "" && a.ID == act:
				if a.Pending {
					c.AdAccount = "requested"
					continue
				}
				c.AdAccount = "shared"
				s.assignOrNotify(ctx, rec, a, uid, &c)
			}
		}
		igOK = igOK || (igID != "" && c.Instagram == "shared" && s.Meta.Readable(ctx, igID))
		adOK = adOK || (act != "" && c.AdAccount == "shared" && s.Meta.Readable(ctx, act))
	}
	if igOK {
		c.Instagram = "connected"
	}
	if adOK {
		c.AdAccount = "connected"
	}
	if (igOK || adOK) && !strings.Contains(str(rec["sources"]), "API") {
		s.startPull(rec, map[bool]string{true: igID}[igOK], map[bool]string{true: act}[adOK])
		c.Pulling = true
	}
	return c
}

// assignOrNotify gives Studio's system user access to a shared asset. When
// Meta won't let it (the system user has the Employee role, which is the
// safer choice), it stops trying and emails Aftermorphe once with the page
// where the asset is assigned by hand.
func (s *server) assignOrNotify(ctx context.Context, rec coll.Rec, a meta.ClientAsset, uid string, c *connectState) {
	connectMu.Lock()
	denied := assignDenied
	connectMu.Unlock()
	if !denied && uid != "" {
		err := s.Meta.Assign(ctx, a, uid)
		if err == nil {
			return
		}
		var me *meta.Error
		if errors.As(err, &me) && (me.Code == 200 || me.Code == 10 || me.Code == 3) {
			connectMu.Lock()
			assignDenied = true
			connectMu.Unlock()
		} else {
			c.Note = err.Error()
			return
		}
	}
	c.Note = "Shared with Aftermorphe: assign it to Studio's system user in Business Settings (Aftermorphe has been emailed)."
	key := a.Kind + ":" + a.ID
	connectMu.Lock()
	done := notified[key]
	notified[key] = true
	connectMu.Unlock()
	if done || s.Mailer == nil || s.AdminEmail == "" {
		return
	}
	what, page := "ad account "+a.Name+" ("+a.ID+")", "ad_accounts"
	if a.Kind == "instagram" {
		what, page = "Instagram account @"+a.Username, "instagram_account"
	} else if a.Kind == "page" {
		what, page = "Facebook Page "+a.Name, "pages"
	}
	link := "https://business.facebook.com/latest/settings/" + page + "?business_id=" + s.Meta.Business
	body := auditName(rec) + " has shared their " + what + " with Aftermorphe.\n\n" +
		"Assign it to the Studio system user (read-only: Insights / View performance):\n" + link + "\n" +
		"Select it → Assign people → System users → your Studio system user.\n\n" +
		"Studio checks again every minute while the client's page is open, and pulls the data as soon as it can read it. You can also press Check access on the audit.\n"
	go func() {
		ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 45*time.Second)
		defer cancel()
		if err := s.Mailer.Send(ctx, s.AdminEmail, "Assign "+what+" to Studio", body); err != nil {
			s.Log.Error("assign email", "err", err)
		}
	}()
}

func (s *server) systemUserID(ctx context.Context) string {
	connectMu.Lock()
	id := systemUser
	connectMu.Unlock()
	if id != "" {
		return id
	}
	id, _ = s.Meta.SystemUserID(ctx)
	connectMu.Lock()
	systemUser = id
	connectMu.Unlock()
	return id
}

// startPull reads the client's data in the background, once at a time.
func (s *server) startPull(rec coll.Rec, ig, act string) {
	id := str(rec["_id"])
	connectMu.Lock()
	if pulling[id] {
		connectMu.Unlock()
		return
	}
	pulling[id] = true
	connectMu.Unlock()
	go func() {
		defer func() {
			connectMu.Lock()
			delete(pulling, id)
			delete(connectCache, id)
			connectMu.Unlock()
		}()
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
		defer cancel()
		if cur, ok := s.auditByID(id); ok {
			if _, _, err := s.pullAudit(ctx, cur, ig, act, 0); err != nil {
				s.Log.Warn("audit auto-pull failed", "audit", id, "err", err)
			}
		}
	}()
}
