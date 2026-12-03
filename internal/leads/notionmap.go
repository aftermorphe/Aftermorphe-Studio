package leads

import (
	"strings"
	"time"

	"github.com/aftermorphe/aftermorphe-studio/internal/notion"
)

// Notion property names. Changing one here and in Notion keeps them in step.
const (
	pName, pRole, pEmail, pPhone, pInstagram, pLinkedIn   = "Name", "Role", "Email", "Phone", "Instagram", "LinkedIn"
	pCompany, pWebsite, pIndustry, pSize, pCity, pCountry = "Company", "Website", "Industry", "Team size", "City", "Country"
	pService, pInterests, pBudget, pCurrency, pAdSpend    = "Service", "Interested in", "Monthly budget", "Currency", "Current ad spend"
	pTimeline, pDecision, pSource, pCampaign, pReferrer   = "Timeline", "Decision power", "Source", "Campaign", "Referred by"
	pStage, pTemp, pConsent, pGoals, pPains, pCompetitors = "Stage", "Temperature", "OK to contact", "Goals", "Problems", "Competitors"
	pNext, pNextAction, pTags, pNotes, pLostReason        = "Next follow-up", "Next step", "Tags", "Notes", "Lost reason"
	pLostFrom, pActCount, pStageChanged, pWonAt, pScore   = "Lost from", "Activity count", "Stage changed", "Won at", "Score"

	aTitle, aType, aLead, aText, aDate = "Summary", "Type", "Lead", "Details", "When"
)

// ToProps converts a normalized lead into Notion properties.
func ToProps(l Lead) map[string]any {
	score := float64(ComputeScore(l).Total)
	act := float64(l.ActCount)
	return map[string]any{
		pName: notion.Title(l.Name), pRole: notion.Text(l.Role), pEmail: notion.Email(l.Email),
		pPhone: notion.Phone(l.Phone), pInstagram: notion.Text(l.Instagram), pLinkedIn: notion.URL(l.LinkedIn),
		pCompany: notion.Text(l.Company), pWebsite: notion.URL(l.Website), pIndustry: notion.Select(l.Industry),
		pSize: notion.Select(l.Size), pCity: notion.Text(l.City), pCountry: notion.Text(l.Country),
		pService: notion.Select(l.Service), pInterests: notion.MultiSelect(l.Interests),
		pBudget: notion.Number(l.Budget), pCurrency: notion.Select(l.Currency), pAdSpend: notion.Number(l.AdSpend),
		pTimeline: notion.Select(l.Timeline), pDecision: notion.Select(l.Decision), pSource: notion.Select(l.Source),
		pCampaign: notion.Text(l.Campaign), pReferrer: notion.Text(l.Referrer), pStage: notion.Select(l.Stage),
		pTemp: notion.Select(l.Temp), pConsent: notion.Checkbox(l.Consent), pGoals: notion.Text(l.Goals),
		pPains: notion.Text(l.Pains), pCompetitors: notion.Text(l.Competitors), pNext: notion.Date(l.Next),
		pNextAction: notion.Text(l.NextAction), pTags: notion.MultiSelect(l.Tags), pNotes: notion.Text(l.Notes),
		pLostReason: notion.Select(l.LostReason), pLostFrom: notion.Select(l.LostFrom), pActCount: notion.Number(&act),
		pStageChanged: notion.DateTime(l.StageChanged), pWonAt: notion.DateTime(l.WonAt), pScore: notion.Number(&score),
	}
}

// FromPage converts a Notion page into a lead (with score and heat filled in).
func FromPage(p notion.Page) Lead {
	ps := notion.Props(p.Properties)
	l := Lead{
		ID: p.ID, URL: p.URL, Name: ps.String(pName), Role: ps.String(pRole), Email: ps.String(pEmail),
		Phone: ps.String(pPhone), Instagram: ps.String(pInstagram), LinkedIn: ps.String(pLinkedIn),
		Company: ps.String(pCompany), Website: ps.String(pWebsite), Industry: ps.String(pIndustry),
		Size: ps.String(pSize), City: ps.String(pCity), Country: ps.String(pCountry), Service: ps.String(pService),
		Interests: ps.Strings(pInterests), Budget: ps.Number(pBudget), Currency: ps.String(pCurrency),
		AdSpend: ps.Number(pAdSpend), Timeline: ps.String(pTimeline), Decision: ps.String(pDecision),
		Source: ps.String(pSource), Campaign: ps.String(pCampaign), Referrer: ps.String(pReferrer),
		Stage: ps.String(pStage), Temp: ps.String(pTemp), Consent: ps.Bool(pConsent), Goals: ps.String(pGoals),
		Pains: ps.String(pPains), Competitors: ps.String(pCompetitors), Next: dateOnly(ps.Date(pNext)),
		NextAction: ps.String(pNextAction), Tags: ps.Strings(pTags), Notes: ps.String(pNotes),
		LostReason: ps.String(pLostReason), LostFrom: ps.String(pLostFrom),
		StageChanged: parseTime(ps.Date(pStageChanged)), WonAt: parseTime(ps.Date(pWonAt)),
		CreatedAt: p.CreatedTime, EditedAt: p.LastEditedTime,
	}
	if n := ps.Number(pActCount); n != nil {
		l.ActCount = int(*n)
	}
	if l.Stage == "" {
		l.Stage = "New"
	}
	if l.Currency == "" {
		l.Currency = "INR"
	}
	if l.StageChanged.IsZero() {
		l.StageChanged = l.CreatedAt
	}
	l.Enrich()
	return l
}

// ActivityProps converts an activity into Notion properties.
func ActivityProps(a Activity) map[string]any {
	sum := a.Text
	if r := []rune(sum); len(r) > 80 {
		sum = string(r[:80]) + "…"
	}
	return map[string]any{
		aTitle: notion.Title(sum), aType: notion.Select(a.Type), aLead: notion.Relation(a.LeadID),
		aText: notion.Text(a.Text), aDate: notion.DateTime(a.At),
	}
}

// ActivityFromPage converts a Notion page into an activity.
func ActivityFromPage(p notion.Page) Activity {
	ps := notion.Props(p.Properties)
	a := Activity{ID: p.ID, Type: ps.String(aType), Text: ps.String(aText), At: parseTime(ps.Date(aDate))}
	if rel := ps.Relations(aLead); len(rel) > 0 {
		a.LeadID = rel[0]
	}
	if a.Text == "" {
		a.Text = ps.String(aTitle)
	}
	if a.At.IsZero() {
		a.At = p.CreatedTime
	}
	return a
}

func dateOnly(s string) string {
	if len(s) >= 10 {
		return s[:10]
	}
	return ""
}

func parseTime(s string) time.Time {
	if s == "" {
		return time.Time{}
	}
	for _, f := range []string{time.RFC3339Nano, time.RFC3339, "2006-01-02T15:04:05.000-07:00", "2006-01-02"} {
		if t, err := time.Parse(f, s); err == nil {
			return t
		}
	}
	return time.Time{}
}

func opts(names []string) map[string]any {
	o := []any{}
	colors := []string{"blue", "purple", "yellow", "orange", "pink", "green", "gray", "brown", "red", "default"}
	for i, n := range names {
		o = append(o, map[string]string{"name": strings.ReplaceAll(n, ",", " "), "color": colors[i%len(colors)]})
	}
	return map[string]any{"options": o}
}

// LeadsSchema is the Notion database definition the setup command creates.
func LeadsSchema() map[string]any {
	rt := map[string]any{"rich_text": map[string]any{}}
	num := map[string]any{"number": map[string]any{"format": "number"}}
	date := map[string]any{"date": map[string]any{}}
	return map[string]any{
		pName: map[string]any{"title": map[string]any{}}, pRole: rt, pEmail: map[string]any{"email": map[string]any{}},
		pPhone: map[string]any{"phone_number": map[string]any{}}, pInstagram: rt, pLinkedIn: map[string]any{"url": map[string]any{}},
		pCompany: rt, pWebsite: map[string]any{"url": map[string]any{}}, pIndustry: map[string]any{"select": opts(Industries)},
		pSize: map[string]any{"select": opts(TeamSizes)}, pCity: rt, pCountry: rt,
		pService: map[string]any{"select": opts(Services)}, pInterests: map[string]any{"multi_select": opts(Interests)},
		pBudget: num, pCurrency: map[string]any{"select": opts(Currencies)}, pAdSpend: num,
		pTimeline: map[string]any{"select": opts(Timelines)}, pDecision: map[string]any{"select": opts(Decisions)},
		pSource: map[string]any{"select": opts(Sources)}, pCampaign: rt, pReferrer: rt,
		pStage: map[string]any{"select": opts(Stages)}, pTemp: map[string]any{"select": opts(Temps)},
		pConsent: map[string]any{"checkbox": map[string]any{}}, pGoals: rt, pPains: rt, pCompetitors: rt,
		pNext: date, pNextAction: rt, pTags: map[string]any{"multi_select": map[string]any{"options": []any{}}}, pNotes: rt,
		pLostReason: map[string]any{"select": opts(LostReasons)}, pLostFrom: map[string]any{"select": opts(Stages)},
		pActCount: num, pStageChanged: date, pWonAt: date, pScore: num,
		"Created": map[string]any{"created_time": map[string]any{}},
	}
}

// ActivitiesSchema is the Activities database definition; it relates to Leads.
func ActivitiesSchema(leadsDB string) map[string]any {
	return map[string]any{
		aTitle: map[string]any{"title": map[string]any{}},
		aType:  map[string]any{"select": opts(ActTypes)},
		aLead:  map[string]any{"relation": map[string]any{"database_id": leadsDB, "single_property": map[string]any{}}},
		aText:  map[string]any{"rich_text": map[string]any{}},
		aDate:  map[string]any{"date": map[string]any{}},
	}
}

// ActivityLeadProp is the relation property name, used in query filters.
const ActivityLeadProp = aLead
