// Package coll stores Studio's simple record types (clients, campaigns,
// invoices, content, tasks, website content and prices) in Notion databases,
// one database per collection, with an in-memory copy for fast reads.
package coll

import "github.com/aftermorphe/aftermorphe-studio/internal/tz"

// Kind is a field's Notion property type.
type Kind string

const (
	Title    Kind = "title"
	Text     Kind = "text"
	Number   Kind = "number"
	Select   Kind = "select"
	Date     Kind = "date"
	Email    Kind = "email"
	URL      Kind = "url"
	Checkbox Kind = "checkbox"
)

// Field maps a JSON key to a Notion property.
type Field struct {
	Key     string   `json:"key"`
	Prop    string   `json:"label"` // Notion property name, also the form label
	Kind    Kind     `json:"kind"`
	Options []string `json:"options,omitempty"`
	Max     int      `json:"-"` // max characters for text (0 = 10,000)
	// Legacy fields are no longer used and Studio doesn't show them; their
	// Notion columns stay until they're emptied.
	Legacy bool `json:"legacy,omitempty"`
}

// Spec describes one collection.
type Spec struct {
	Key    string  `json:"key"`   // URL name, e.g. "clients"
	Title  string  `json:"title"` // Notion database title
	Fields []Field `json:"fields"`
	Public bool    `json:"-"` // readable on the public website
	Seed   []Rec   `json:"-"` // rows added when the database is first created
}

func (s Spec) field(key string) (Field, bool) {
	for _, f := range s.Fields {
		if f.Key == key {
			return f, true
		}
	}
	return Field{}, false
}

// Has reports whether the collection has a field with this key.
func (s Spec) Has(key string) (Field, bool) { return s.field(key) }

func (s Spec) titleKey() string {
	for _, f := range s.Fields {
		if f.Kind == Title {
			return f.Key
		}
	}
	return ""
}

var (
	currencies = []string{"INR", "USD"}
	colours    = []string{"pink", "lav", "butter", "peach", "sky", "sage"}
	workCats   = []string{"AI Ads", "SEO", "Website", "Content", "UGC ads", "Branding", "Automation"}
	offerCats  = []string{"Content", "Ads", "SEO", "Web & brand"}
)

// PostStatuses are the content plan's statuses. Scheduled Instagram posts
// with media are published at their date and time; Publishing and Failed are
// set by Studio.
var PostStatuses = []string{"Idea", "Drafting", "Ready", "Scheduled", "Publishing", "Posted", "Failed"}

// Specs is every collection Studio knows.
var Specs = []Spec{
	{Key: "clients", Title: "Clients", Fields: []Field{
		{Key: "name", Prop: "Name", Kind: Title}, {Key: "contact", Prop: "Contact person", Kind: Text},
		{Key: "email", Prop: "Email", Kind: Email}, {Key: "phone", Prop: "Phone", Kind: Text},
		{Key: "services", Prop: "Services", Kind: Text}, {Key: "retainer", Prop: "Monthly retainer", Kind: Number},
		{Key: "cur", Prop: "Currency", Kind: Select, Options: currencies},
		{Key: "status", Prop: "Status", Kind: Select, Options: []string{"Active", "Paused", "Ended"}},
		{Key: "start", Prop: "Started", Kind: Date}, {Key: "notes", Prop: "Notes", Kind: Text},
		{Key: "folder", Prop: "Drive folder", Kind: URL},
		{Key: "gstin", Prop: "GSTIN", Kind: Text, Max: 15},
		{Key: "address", Prop: "Billing address", Kind: Text, Max: 400}, {Key: "city", Prop: "City", Kind: Text, Max: 80},
		{Key: "state", Prop: "State", Kind: Select, Options: IndianStates}, {Key: "pin", Prop: "PIN / ZIP code", Kind: Text, Max: 12},
		{Key: "country", Prop: "Country", Kind: Text, Max: 60},
		{Key: "tz", Prop: "Time zone", Kind: Select, Options: tz.IDs()},
	}},
	{Key: "camps", Title: "Campaigns", Fields: []Field{
		{Key: "name", Prop: "Name", Kind: Title}, {Key: "client", Prop: "Client", Kind: Text},
		{Key: "platform", Prop: "Platform", Kind: Select, Options: []string{"Meta", "Google", "YouTube", "LinkedIn", "TikTok", "Other"}},
		{Key: "status", Prop: "Status", Kind: Select, Options: []string{"Planned", "Live", "Paused", "Ended"}},
		{Key: "spend", Prop: "Ad spend", Kind: Number}, {Key: "revenue", Prop: "Revenue", Kind: Number},
		{Key: "cur", Prop: "Currency", Kind: Select, Options: currencies},
		{Key: "start", Prop: "Start", Kind: Date}, {Key: "end", Prop: "End", Kind: Date}, {Key: "notes", Prop: "Notes", Kind: Text},
	}},
	{Key: "inv", Title: "Invoices", Fields: []Field{
		{Key: "number", Prop: "Invoice no.", Kind: Title}, {Key: "client", Prop: "Client", Kind: Text},
		{Key: "amount", Prop: "Amount", Kind: Number}, {Key: "cur", Prop: "Currency", Kind: Select, Options: currencies},
		{Key: "issued", Prop: "Issued", Kind: Date}, {Key: "due", Prop: "Due", Kind: Date},
		{Key: "status", Prop: "Status", Kind: Select, Options: InvoiceStatuses},
		{Key: "paidOn", Prop: "Paid on", Kind: Date}, {Key: "items", Prop: "Line items", Kind: Text},
		{Key: "kind", Prop: "Document", Kind: Select, Options: InvoiceKinds},
		{Key: "paid", Prop: "Amount received", Kind: Number},
		{Key: "viewed", Prop: "Viewed by client", Kind: Date},
		{Key: "doc", Prop: "Invoice details (JSON)", Kind: Text, Max: 32000},
	}},
	{Key: "biz", Title: "Business details", Fields: []Field{
		{Key: "name", Prop: "Business name", Kind: Title, Max: 160},
		{Key: "address", Prop: "Address", Kind: Text, Max: 400}, {Key: "city", Prop: "City", Kind: Text, Max: 80},
		{Key: "state", Prop: "State", Kind: Select, Options: IndianStates}, {Key: "pin", Prop: "PIN code", Kind: Text, Max: 12},
		{Key: "gstin", Prop: "GSTIN", Kind: Text, Max: 15}, {Key: "pan", Prop: "PAN", Kind: Text, Max: 10},
		{Key: "email", Prop: "Email", Kind: Email}, {Key: "phone", Prop: "Phone", Kind: Text, Max: 30},
		// Payment details moved to the payments database (Studio → Invoices →
		// Payment details); these columns are emptied once they're copied.
		{Key: "bank", Prop: "Bank name", Kind: Text, Max: 80, Legacy: true}, {Key: "accName", Prop: "Account name", Kind: Text, Max: 120, Legacy: true},
		{Key: "accNo", Prop: "Account number", Kind: Text, Max: 30, Legacy: true}, {Key: "ifsc", Prop: "IFSC", Kind: Text, Max: 11, Legacy: true},
		{Key: "swift", Prop: "SWIFT (for international clients)", Kind: Text, Max: 11, Legacy: true},
		{Key: "upi", Prop: "UPI ID", Kind: Text, Max: 60, Legacy: true},
		{Key: "signatory", Prop: "Authorised signatory", Kind: Text, Max: 80},
		{Key: "terms", Prop: "Default terms", Kind: Text, Max: 2000},
		{Key: "notes", Prop: "Default notes", Kind: Text, Max: 1000},
	}},
	{Key: "posts", Title: "Content", Fields: []Field{
		{Key: "title", Prop: "Title", Kind: Title}, {Key: "brand", Prop: "Brand", Kind: Text},
		{Key: "platform", Prop: "Platform", Kind: Select, Options: []string{"Instagram", "LinkedIn", "YouTube", "Facebook", "Blog", "Ads"}},
		{Key: "format", Prop: "Format", Kind: Select, Options: []string{"Carousel", "Reel", "Story", "Static", "UGC", "Blog"}},
		{Key: "date", Prop: "Publish date", Kind: Date},
		{Key: "status", Prop: "Status", Kind: Select, Options: PostStatuses},
		{Key: "notes", Prop: "Caption / notes", Kind: Text},
		{Key: "time", Prop: "Publish time", Kind: Text, Max: 5},
		{Key: "media", Prop: "Media (Drive links)", Kind: Text, Max: 4000},
		{Key: "account", Prop: "Instagram account ID", Kind: Text, Max: 30},
		{Key: "ai", Prop: "AI-generated label", Kind: Checkbox},
		{Key: "endCard", Prop: "Add end card", Kind: Checkbox},
		{Key: "cover", Prop: "Reel cover (Drive link)", Kind: Text, Max: 300},
		{Key: "coverAt", Prop: "Reel cover frame (seconds)", Kind: Number},
		{Key: "igId", Prop: "Instagram post ID", Kind: Text, Max: 40},
		{Key: "link", Prop: "Instagram link", Kind: URL},
		{Key: "error", Prop: "Publish error", Kind: Text, Max: 500},
	}},
	{Key: "tasks", Title: "Tasks", Fields: []Field{
		{Key: "title", Prop: "Task", Kind: Title}, {Key: "due", Prop: "Due", Kind: Date},
		{Key: "client", Prop: "Client", Kind: Text},
		{Key: "priority", Prop: "Priority", Kind: Select, Options: []string{"Normal", "High", "Low"}},
		{Key: "done", Prop: "Done", Kind: Checkbox}, {Key: "notes", Prop: "Notes", Kind: Text},
	}},
	{Key: "testimonials", Title: "Testimonials", Public: true, Fields: []Field{
		{Key: "name", Prop: "Client name", Kind: Title, Max: 80}, {Key: "role", Prop: "Role", Kind: Text, Max: 80},
		{Key: "company", Prop: "Company", Kind: Text, Max: 80}, {Key: "quote", Prop: "Quote", Kind: Text, Max: 600},
		{Key: "rating", Prop: "Rating", Kind: Number}, {Key: "colour", Prop: "Card colour", Kind: Select, Options: colours},
		{Key: "photo", Prop: "Photo URL", Kind: URL}, {Key: "visible", Prop: "Visible", Kind: Checkbox},
		{Key: "order", Prop: "Order", Kind: Number},
	}},
	{Key: "work", Title: "Work", Public: true, Fields: []Field{
		{Key: "title", Prop: "Project title", Kind: Title, Max: 100}, {Key: "client", Prop: "Client", Kind: Text, Max: 80},
		{Key: "category", Prop: "Category", Kind: Select, Options: workCats}, {Key: "summary", Prop: "What we did", Kind: Text, Max: 400},
		{Key: "metric", Prop: "Headline result", Kind: Text, Max: 20}, {Key: "metricLabel", Prop: "Result label", Kind: Text, Max: 60},
		{Key: "link", Prop: "Link", Kind: URL}, {Key: "colour", Prop: "Card colour", Kind: Select, Options: colours},
		{Key: "cover", Prop: "Cover image URL", Kind: URL}, {Key: "visible", Prop: "Visible", Kind: Checkbox},
		{Key: "order", Prop: "Order", Kind: Number},
	}},
	{Key: "prices", Title: "Prices", Public: true, Fields: []Field{
		{Key: "name", Prop: "Name", Kind: Title, Max: 60}, {Key: "id", Prop: "Key", Kind: Text, Max: 20},
		{Key: "kind", Prop: "Kind", Kind: Select, Options: []string{"Package", "À la carte"}},
		{Key: "category", Prop: "Category", Kind: Select, Options: offerCats},
		{Key: "inr", Prop: "Price INR", Kind: Number}, {Key: "usd", Prop: "Price USD", Kind: Number},
		{Key: "unit", Prop: "Billing", Kind: Select, Options: []string{"once", "/mo", "one-time"}},
		{Key: "desc", Prop: "Description", Kind: Text, Max: 180}, {Key: "hidden", Prop: "Hidden", Kind: Checkbox},
	}, Seed: seedPrices()},
	{Key: "skills", Title: "Skills", Fields: []Field{
		{Key: "name", Prop: "Name", Kind: Title, Max: 80}, {Key: "desc", Prop: "When to use it", Kind: Text, Max: 300},
		{Key: "instructions", Prop: "Instructions for Claude", Kind: Text, Max: 20000},
		{Key: "src", Prop: "Source", Kind: Select, Options: []string{"Custom", "Imported"}},
		{Key: "tags", Prop: "Tags (comma-separated)", Kind: Text, Max: 200},
	}},
	{Key: "designs", Title: "Designs", Fields: []Field{
		{Key: "title", Prop: "Title", Kind: Title, Max: 120}, {Key: "client", Prop: "Client", Kind: Text, Max: 120},
		{Key: "type", Prop: "Type", Kind: Select, Options: DesignTypes},
		{Key: "designId", Prop: "Canva design ID", Kind: Text, Max: 40}, {Key: "file", Prop: "Drive file", Kind: URL},
		{Key: "slides", Prop: "Slides", Kind: Number}, {Key: "created", Prop: "Created", Kind: Date},
	}},
	{Key: "gens", Title: "Generations", Fields: []Field{
		{Key: "title", Prop: "Round", Kind: Title, Max: 160}, {Key: "campaign", Prop: "Campaign", Kind: Text, Max: 120},
		{Key: "client", Prop: "Client", Kind: Text, Max: 120},
		{Key: "kind", Prop: "Kind", Kind: Select, Options: []string{"Generate", "Edit", "Final"}},
		{Key: "model", Prop: "Model", Kind: Text, Max: 60}, {Key: "quality", Prop: "Quality", Kind: Text, Max: 20},
		{Key: "size", Prop: "Size", Kind: Text, Max: 20}, {Key: "images", Prop: "Images", Kind: Number},
		{Key: "cost", Prop: "Cost (USD)", Kind: Number}, {Key: "brief", Prop: "Brief", Kind: Text, Max: 20000},
		{Key: "prompt", Prop: "Prompt", Kind: Text, Max: 32000}, {Key: "at", Prop: "Time", Kind: Text, Max: 40}, {Key: "files", Prop: "Drive files", Kind: Text, Max: 4000},
		{Key: "parent", Prop: "Made from", Kind: Text, Max: 300}, {Key: "created", Prop: "Created", Kind: Date},
		{Key: "skill", Prop: "Creative director skill", Kind: Text, Max: 120}, {Key: "director", Prop: "Director tokens", Kind: Text, Max: 200},
		// Removed from Generate's history; the run (and its cost) still counts.
		{Key: "hidden", Prop: "Removed from history", Kind: Checkbox},
	}},
	// Video projects: a folder of reusable assets (characters, products,
	// places, voices…) named with @names, the shots a video model makes from
	// them, and a storyboard that becomes the final render.
	{Key: "projects", Title: "Video projects", Fields: []Field{
		{Key: "name", Prop: "Project", Kind: Title, Max: 120}, {Key: "client", Prop: "Client", Kind: Text, Max: 120},
		{Key: "status", Prop: "Status", Kind: Select, Options: ProjectStatuses},
		{Key: "ratio", Prop: "Aspect ratio", Kind: Text, Max: 10}, {Key: "folder", Prop: "Drive folder", Kind: Text, Max: 80},
		{Key: "notes", Prop: "Brief", Kind: Text, Max: 8000}, {Key: "board", Prop: "Storyboard (JSON)", Kind: Text, Max: 32000},
		{Key: "created", Prop: "Created", Kind: Date},
	}},
	{Key: "passets", Title: "Project assets", Fields: []Field{
		{Key: "name", Prop: "Name", Kind: Title, Max: 40}, {Key: "project", Prop: "Project ID", Kind: Text, Max: 60},
		{Key: "kind", Prop: "Kind", Kind: Select, Options: AssetKinds},
		{Key: "file", Prop: "Drive file", Kind: Text, Max: 80}, {Key: "mime", Prop: "File type", Kind: Text, Max: 80},
		{Key: "museFile", Prop: "Meta file ID", Kind: Text, Max: 80}, {Key: "voice", Prop: "ElevenLabs voice ID", Kind: Text, Max: 80},
		{Key: "seconds", Prop: "Seconds", Kind: Number}, {Key: "note", Prop: "Description", Kind: Text, Max: 2000},
		{Key: "source", Prop: "Source", Kind: Text, Max: 40}, {Key: "created", Prop: "Created", Kind: Date},
	}},
	{Key: "clips", Title: "Video shots", Fields: []Field{
		{Key: "title", Prop: "Shot", Kind: Title, Max: 160}, {Key: "project", Prop: "Project ID", Kind: Text, Max: 60},
		{Key: "client", Prop: "Client", Kind: Text, Max: 120},
		{Key: "prompt", Prop: "Prompt", Kind: Text, Max: 20000}, {Key: "sent", Prop: "Prompt sent to Muse", Kind: Text, Max: 20000},
		{Key: "refs", Prop: "References", Kind: Text, Max: 2000}, {Key: "seconds", Prop: "Seconds", Kind: Number},
		{Key: "ratio", Prop: "Aspect ratio", Kind: Text, Max: 10}, {Key: "after", Prop: "Continues shot", Kind: Text, Max: 60},
		{Key: "status", Prop: "Status", Kind: Select, Options: ShotStatuses},
		// Empty means Muse Video 2 (shots from before there was a choice).
		{Key: "model", Prop: "Video model", Kind: Text, Max: 40},
		{Key: "draft", Prop: "Kling draft ID", Kind: Text, Max: 120}, {Key: "draftUntil", Prop: "Draft can be finished until", Kind: Text, Max: 40},
		{Key: "from", Prop: "Final of shot", Kind: Text, Max: 60},
		{Key: "job", Prop: "Muse job ID", Kind: Text, Max: 80}, {Key: "progress", Prop: "Progress", Kind: Number},
		{Key: "asset", Prop: "Asset ID", Kind: Text, Max: 60}, {Key: "file", Prop: "Drive file", Kind: Text, Max: 80},
		{Key: "cost", Prop: "Cost (USD)", Kind: Number}, {Key: "error", Prop: "Error", Kind: Text, Max: 1000},
		{Key: "at", Prop: "Time", Kind: Text, Max: 40}, {Key: "created", Prop: "Created", Kind: Date},
		{Key: "hidden", Prop: "Removed from history", Kind: Checkbox},
	}},
	{Key: "prospects", Title: "Prospects", Fields: []Field{
		{Key: "name", Prop: "Brand", Kind: Title, Max: 160}, {Key: "handle", Prop: "Instagram", Kind: Text, Max: 60},
		{Key: "status", Prop: "Status", Kind: Select, Options: ProspectStatuses},
		{Key: "category", Prop: "Category", Kind: Text, Max: 80}, {Key: "website", Prop: "Website", Kind: URL},
		{Key: "followers", Prop: "Followers", Kind: Number}, {Key: "engagement", Prop: "Engagement %", Kind: Number},
		{Key: "perWeek", Prop: "Posts per week", Kind: Number}, {Key: "lastPost", Prop: "Last post", Kind: Date},
		{Key: "runsAds", Prop: "Runs ads", Kind: Select, Options: []string{"Not checked", "Yes", "No"}},
		{Key: "checked", Prop: "Checked", Kind: Date}, {Key: "lead", Prop: "Lead ID", Kind: Text, Max: 60},
		{Key: "notes", Prop: "Notes", Kind: Text, Max: 4000},
	}},
	{Key: "swipes", Title: "Ad inspiration", Fields: []Field{
		{Key: "brand", Prop: "Brand", Kind: Title, Max: 160}, {Key: "link", Prop: "Link", Kind: URL},
		{Key: "img", Prop: "Picture (Drive file)", Kind: Text, Max: 80},
		{Key: "format", Prop: "Format", Kind: Select, Options: []string{"Image", "Carousel", "Video", "Reel", "Story", "Other"}},
		{Key: "platform", Prop: "Platform", Kind: Select, Options: []string{"Instagram", "Facebook", "YouTube", "Google", "TikTok", "Other"}},
		{Key: "tags", Prop: "Tags", Kind: Text, Max: 300}, {Key: "notes", Prop: "Why it works", Kind: Text, Max: 4000},
		{Key: "added", Prop: "Saved", Kind: Date},
	}},
	{Key: "audits", Title: "Audits", Fields: []Field{
		{Key: "title", Prop: "Audit", Kind: Title, Max: 160}, {Key: "client", Prop: "Client", Kind: Text, Max: 120},
		{Key: "handle", Prop: "Instagram", Kind: Text, Max: 60},
		{Key: "status", Prop: "Status", Kind: Select, Options: AuditStatuses},
		{Key: "token", Prop: "Link token", Kind: Text, Max: 80}, {Key: "ig", Prop: "Instagram account ID", Kind: Text, Max: 40},
		{Key: "adAccount", Prop: "Ad account", Kind: Text, Max: 40}, {Key: "days", Prop: "Days", Kind: Number},
		{Key: "dataFile", Prop: "Data file", Kind: Text, Max: 120}, {Key: "reportFile", Prop: "Report file", Kind: Text, Max: 120},
		{Key: "deck", Prop: "Deck", Kind: Text, Max: 300}, {Key: "headline", Prop: "Headline", Kind: Text, Max: 500},
		{Key: "writeup", Prop: "Analysis", Kind: Text, Max: 32000}, {Key: "skill", Prop: "Audit skill", Kind: Text, Max: 120},
		{Key: "sources", Prop: "Data sources", Kind: Text, Max: 200}, {Key: "notes", Prop: "Notes", Kind: Text, Max: 2000},
		{Key: "updated", Prop: "Updated", Kind: Text, Max: 40}, {Key: "created", Prop: "Created", Kind: Date},
	}},
	{Key: "expenses", Title: "Expenses", Fields: []Field{
		{Key: "title", Prop: "Expense", Kind: Title, Max: 160},
		{Key: "category", Prop: "Category", Kind: Select, Options: ExpenseCategories},
		{Key: "vendor", Prop: "Vendor", Kind: Text, Max: 120}, {Key: "client", Prop: "Client", Kind: Text, Max: 120},
		{Key: "amount", Prop: "Amount", Kind: Number}, {Key: "currency", Prop: "Currency", Kind: Select, Options: currencies},
		{Key: "date", Prop: "Date", Kind: Date},
		{Key: "repeat", Prop: "Repeats", Kind: Select, Options: []string{"Once", "Monthly", "Yearly"}},
		{Key: "notes", Prop: "Notes", Kind: Text, Max: 2000},
	}},
	{Key: "webstats", Title: "Website stats", Fields: []Field{
		{Key: "day", Prop: "Day", Kind: Title, Max: 20},
		{Key: "views", Prop: "Page views", Kind: Number}, {Key: "visitors", Prop: "Visitors", Kind: Number},
		{Key: "newVisitors", Prop: "New visitors", Kind: Number}, {Key: "sessions", Prop: "Sessions", Kind: Number},
		{Key: "data", Prop: "Breakdown (JSON)", Kind: Text, Max: 32000},
	}},
}

// ProjectStatuses are the steps of a video project.
var ProjectStatuses = []string{"Planning", "In progress", "Review", "Delivered", "Archived"}

// AssetKinds sort a project's assets into folders. Character, Product, Place
// and Style are images; Voice is a sample of someone speaking.
var AssetKinds = []string{"Character", "Product", "Place", "Style", "Image", "Video", "Voice", "Voiceover", "Music", "Audio", "Clip", "Render"}

// ShotStatuses are the steps of a video shot.
var ShotStatuses = []string{"Queued", "Rendering", "Done", "Failed"}

// ExpenseCategories group manual expenses on the Expenses page.
var ExpenseCategories = []string{"AI & APIs", "Software", "Ads", "Hosting", "Freelancers", "Equipment", "Travel", "Other"}

// AuditStatuses are the steps of an audit.
var AuditStatuses = []string{"Waiting for data", "Access requested", "Access given", "Data in", "Ready", "Shared"}

// DesignTypes are the kinds of deck the deck builder makes.
var DesignTypes = []string{"Proposal & deliverables", "Business plan deck", "Services overview deck", "Monthly report deck", "Instagram carousel"}

// SpecFor returns the collection named key.
func SpecFor(key string) (Spec, bool) {
	for _, s := range Specs {
		if s.Key == key {
			return s, true
		}
	}
	return Spec{}, false
}

func seedPrices() []Rec {
	pk := []struct {
		id, name string
		inr, usd float64
	}{{"launch", "Launch", 35000, 899}, {"grow", "Grow", 75000, 1799}, {"site", "Website build", 60000, 1500}, {"ad", "Minimum ad spend", 30000, 500}}
	var out []Rec
	for _, p := range pk {
		out = append(out, Rec{"name": p.name, "id": p.id, "kind": "Package", "inr": p.inr, "usd": p.usd})
	}
	of := []struct {
		id, cat, name string
		inr, usd      float64
		unit, desc    string
	}{
		{"car1", "Content", "Single carousel post", 1499, 79, "once", "Researched, written and designed — 6 to 10 slides, ready to post."},
		{"car4", "Content", "Carousel pack ×4", 4999, 249, "/mo", "One carousel a week in your brand style, captions included."},
		{"reel", "Content", "Reels edit pack ×4", 5999, 299, "once", "Your raw footage cut into reels with hooks, captions and music."},
		{"cal", "Content", "30-day content calendar", 2499, 129, "once", "Post ideas, hooks and captions planned for a whole month."},
		{"ugc", "Ads", "UGC ad video", 6999, 349, "once", "One creator, one 30-second ad, two hook variations to test."},
		{"aipk", "Ads", "AI ad creative pack", 3999, 199, "once", "10 static ads and 3 short videos, made for A/B testing."},
		{"aud", "Ads", "Monthly ads audit", 2999, 149, "/mo", "Spend vs return report every month: what to cut, what to scale."},
		{"roas", "Ads", "Spend vs returns dashboard", 7999, 399, "one-time", "A live ROAS dashboard connected to your Meta and Google accounts."},
		{"setup", "Ads", "Ad account & pixel setup", 3499, 179, "once", "Business Manager, pixel, Conversions API and events, done right."},
		{"tear", "Ads", "Competitor ad teardown", 1999, 99, "once", "Your competitors’ top ads, why they work and what to borrow."},
		{"seoa", "SEO", "SEO health audit", 3499, 179, "once", "Technical, on-page and speed report with fixes ranked by impact."},
		{"gbp", "SEO", "Google Business Profile setup", 2999, 149, "once", "An optimised Maps listing: categories, photos and a review plan."},
		{"lp", "Web & brand", "Landing page", 12999, 649, "once", "One page built to convert, live within a week."},
		{"cro", "Web & brand", "Website conversion check", 2499, 129, "once", "A recorded walkthrough of what on your site is losing you leads."},
		{"kit", "Web & brand", "Brand kit lite", 4999, 249, "once", "Logo clean-up, colours, fonts and 5 social templates."},
	}
	for _, o := range of {
		out = append(out, Rec{"name": o.name, "id": o.id, "kind": "À la carte", "category": o.cat, "inr": o.inr, "usd": o.usd, "unit": o.unit, "desc": o.desc})
	}
	return out
}

// ProspectStatuses are the steps a prospect brand goes through before it
// becomes a lead.
var ProspectStatuses = []string{"New", "Researching", "Good fit", "Not a fit", "In pipeline"}

// InvoiceKinds are the documents the Invoices page makes.
var InvoiceKinds = []string{"Invoice", "Quotation", "Proforma"}

// InvoiceStatuses: Overdue is worked out from the due date, not stored.
var InvoiceStatuses = []string{"Draft", "Sent", "Partially paid", "Paid", "Accepted", "Declined", "Cancelled"}

// IndianStates with their GST state codes, for place of supply.
var IndianStates = []string{
	"01 Jammu & Kashmir", "02 Himachal Pradesh", "03 Punjab", "04 Chandigarh", "05 Uttarakhand", "06 Haryana", "07 Delhi",
	"08 Rajasthan", "09 Uttar Pradesh", "10 Bihar", "11 Sikkim", "12 Arunachal Pradesh", "13 Nagaland", "14 Manipur",
	"15 Mizoram", "16 Tripura", "17 Meghalaya", "18 Assam", "19 West Bengal", "20 Jharkhand", "21 Odisha", "22 Chhattisgarh",
	"23 Madhya Pradesh", "24 Gujarat", "26 Dadra & Nagar Haveli and Daman & Diu", "27 Maharashtra", "29 Karnataka", "30 Goa",
	"31 Lakshadweep", "32 Kerala", "33 Tamil Nadu", "34 Puducherry", "35 Andaman & Nicobar Islands", "36 Telangana",
	"37 Andhra Pradesh", "38 Ladakh", "97 Other Territory", "96 Outside India",
}
