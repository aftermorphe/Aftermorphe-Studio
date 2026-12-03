package leads

// ScorePart is one component of a lead's score.
type ScorePart struct {
	Name string `json:"name"`
	Got  int    `json:"got"`
	Max  int    `json:"max"`
}

// Score is the 0–100 lead score and its breakdown.
type Score struct {
	Total int         `json:"total"`
	Parts []ScorePart `json:"parts"`
}

var sourceQuality = map[string]int{
	"Referral": 15, "Website form": 12, "Google ads form": 11, "WhatsApp": 10,
	"Instagram DM": 9, "LinkedIn": 9, "Event": 9, "Meta lead ad": 8,
	"Instagram comment": 7, "Other": 5, "Cold outreach": 4,
}

var timelineScore = map[string]int{"ASAP": 20, "This month": 16, "1–3 months": 10, "3+ months": 4, "Just exploring": 2}

// ComputeScore rates how promising a lead is from budget fit, timeline,
// source quality, decision power, contact details, logged activity and
// profile completeness. 70+ is Hot, 45+ Warm, otherwise Cold.
func ComputeScore(l Lead) Score {
	b := 0.0
	if l.Budget != nil {
		b = *l.Budget
	}
	bud := 0
	switch {
	case b <= 0:
	case l.Currency == "USD":
		bud = pick(b >= 1500, 25, b >= 800, 18, b >= 250, 10, 5)
	default:
		bud = pick(b >= 75000, 25, b >= 35000, 18, b >= 10000, 10, 5)
	}
	tl, ok := timelineScore[l.Timeline]
	if !ok {
		tl = 5
	}
	src, ok := sourceQuality[l.Source]
	if !ok {
		src = 5
	}
	auth := 2
	switch l.Decision {
	case "Decision maker":
		auth = 10
	case "Influencer":
		auth = 5
	}
	con := 0
	if l.Email != "" {
		con += 5
	}
	if l.Phone != "" {
		con += 5
	}
	eng := l.ActCount * 3
	if eng > 15 {
		eng = 15
	}
	filled := 0
	for _, s := range []string{l.Company, l.Website, l.Industry, l.City} {
		if s != "" {
			filled++
		}
	}
	prof := 0
	if filled >= 3 {
		prof = 5
	} else if filled >= 1 {
		prof = 2
	}
	parts := []ScorePart{
		{"Budget fit", bud, 25}, {"Timeline", tl, 20}, {"Source quality", src, 15},
		{"Decision power", auth, 10}, {"Contact details", con, 10}, {"Engagement", eng, 15}, {"Profile", prof, 5},
	}
	total := 0
	for _, p := range parts {
		total += p.Got
	}
	if total > 100 {
		total = 100
	}
	return Score{Total: total, Parts: parts}
}

// Heat returns the lead's temperature: the manual override if set, else from the score.
func Heat(l Lead, s Score) string {
	if l.Temp != "" {
		return l.Temp
	}
	switch {
	case s.Total >= 70:
		return "Hot"
	case s.Total >= 45:
		return "Warm"
	}
	return "Cold"
}

// pick returns the value after the first true condition, or the final default.
func pick(args ...any) int {
	for i := 0; i+1 < len(args); i += 2 {
		if c, ok := args[i].(bool); ok && c {
			return args[i+1].(int)
		}
	}
	return args[len(args)-1].(int)
}

// Enrich fills the computed fields.
func (l *Lead) Enrich() {
	l.Score = ComputeScore(*l)
	l.Heat = Heat(*l, l.Score)
}
