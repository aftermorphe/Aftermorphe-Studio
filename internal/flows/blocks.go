package flows

// Field is one setting of a block, as the editor shows it.
type Field struct {
	Key   string `json:"key"`
	Label string `json:"label"`
	// Kind: text, textarea, number, select, bool, days, time, pairs (one
	// "name = value" per line), provider (an AI provider), model, rules
	// (conditions), secret (kept on the server, shown as set or not).
	Kind     string   `json:"kind"`
	Options  []string `json:"options,omitempty"`
	Default  any      `json:"default,omitempty"`
	Hint     string   `json:"hint,omitempty"`
	Required bool     `json:"required,omitempty"`
	// When shows the field only while another setting has a value, like
	// "mode=Update or add". Several values: "mode=A|B".
	When string `json:"when,omitempty"`
	Adv  bool   `json:"adv,omitempty"` // under "More settings"
}

// Block describes one kind of block.
type Block struct {
	Type    string   `json:"type"`
	Group   string   `json:"group"`
	Name    string   `json:"name"`
	Blurb   string   `json:"blurb"`
	Icon    string   `json:"icon"`
	Color   string   `json:"color"`
	Trigger bool     `json:"trigger,omitempty"`
	Fields  []Field  `json:"fields"`
	Ports   []string `json:"ports,omitempty"` // named outputs; none means one
	Gives   []string `json:"gives,omitempty"` // item fields this block adds, for {{field}} hints
	Cost    string   `json:"cost,omitempty"`
	// Outside marks blocks that reach people or services outside Studio.
	Outside bool `json:"outside,omitempty"`
}

// Days of the week as schedules store them.
var Days = []string{"Mon", "Tue", "Wed", "Thu", "Fri", "Sat", "Sun"}

// Limits keep one run bounded. The admin's settings can lower the
// per-run ones; these are the ceilings.
const (
	MaxItems    = 500
	MaxAI       = 200 // AI calls per run
	MaxLeads    = 200 // leads added per run
	MaxPlaces   = 60  // per search
	MaxCrawl    = 150 // websites read per run
	MaxHTTP     = 200 // HTTP requests per run
	MaxEmailLen = 20000
	MaxRetries  = 3
)

// On error choices, offered on every step.
const (
	ErrStop  = "Stop the run"
	ErrSkip  = "Skip the item"
	ErrRoute = "Send to the error output"
)

// Common are settings every step has, under "More settings".
var Common = []Field{
	{Key: "retries", Label: "Retries when it fails", Kind: "number", Default: 0, Hint: "0–3, a few seconds apart", Adv: true},
	{Key: "onError", Label: "If it still fails", Kind: "select", Options: []string{ErrStop, ErrSkip, ErrRoute}, Default: ErrStop, Adv: true,
		Hint: "The error output passes the failed items on with {{error}}"},
}

var ruleOps = []string{"is empty", "is not empty", "equals", "does not equal", "contains", "does not contain", "starts with", "ends with",
	"is one of", "is not one of", "matches pattern", "at least", "at most", "more than", "less than", "is a valid email", "is true", "is false"}

// RuleOps are the conditions a rule can use.
func RuleOps() []string { return ruleOps }

const fillHint = "Use {{field}} for an item's details, with filters like {{name | title}} or {{email | default: none}}"

// Blocks is the catalogue, in palette order.
var Blocks = []Block{
	// ---- Start ----
	{Type: "trigger.manual", Group: "Start", Name: "Run by hand", Icon: "hand", Color: "lav", Trigger: true,
		Blurb:  "Runs when you press Run now. Add test items to try the workflow on.",
		Fields: []Field{{Key: "items", Label: "Test items (one per line, name = value; blank line between items)", Kind: "textarea", Adv: true}}},
	{Type: "trigger.schedule", Group: "Start", Name: "On a schedule", Icon: "clock", Color: "butter", Trigger: true,
		Blurb: "Runs on the days and time you pick, or every few hours (India time).",
		Fields: []Field{{Key: "mode", Label: "Repeat", Kind: "select", Options: []string{"On days", "Every few hours"}, Default: "On days"},
			{Key: "days", Label: "Days", Kind: "days", Default: []string{"Mon", "Tue", "Wed", "Thu", "Fri"}, Required: true, When: "mode=On days"},
			{Key: "time", Label: "Time", Kind: "time", Default: "08:00", Required: true, When: "mode=On days"},
			{Key: "every", Label: "Every (hours)", Kind: "number", Default: 6, When: "mode=Every few hours", Hint: "1–24"},
			{Key: "from", Label: "Not before", Kind: "time", Default: "08:00", When: "mode=Every few hours"},
			{Key: "to", Label: "Not after", Kind: "time", Default: "21:00", When: "mode=Every few hours"}}},
	{Type: "trigger.lead", Group: "Start", Name: "New lead", Icon: "funnel", Color: "sky", Trigger: true,
		Blurb: "Runs when a lead arrives from the website, Studio or Claude. Passes the lead on.",
		Gives: []string{"name", "company", "email", "phone", "instagram", "website", "city", "service", "budget", "source", "notes", "leadId"}},
	{Type: "trigger.webhook", Group: "Start", Name: "Webhook", Icon: "link", Color: "sky", Trigger: true,
		Blurb: "Runs when another app sends data to this workflow's private link (shown after saving). Each JSON object becomes an item.",
		Gives: []string{"(the fields that were sent)"}},

	// ---- Find ----
	{Type: "maps.search", Group: "Find", Name: "Find local businesses", Icon: "pin", Color: "sage",
		Blurb: "Searches Google Maps for each item, e.g. “gyms in {{city}}”. Needs a Google Maps key in Connections.",
		Cost:  "Google Maps Text Search: billed per request by Google, with a free monthly allowance",
		Fields: []Field{{Key: "query", Label: "Search", Kind: "text", Default: "gyms in Ahmedabad", Required: true, Hint: "What and where. Can use {{field}} to search once per item"},
			{Key: "max", Label: "Most results per search", Kind: "text", Default: "20", Hint: "Up to 60 (Google's limit per search). Can be {{Number}} from your sheet"},
			{Key: "noWebsite", Label: "Only businesses without a website", Kind: "bool", Default: true},
			{Key: "minRating", Label: "Lowest rating", Kind: "number", Default: 0, Hint: "0 for any"},
			{Key: "minReviews", Label: "Fewest reviews", Kind: "number", Default: 0},
			{Key: "keep", Label: "Keep the incoming item's fields", Kind: "bool", Default: true, Adv: true}},
		Gives: []string{"name", "address", "phone", "website", "rating", "reviews", "maps", "placeId", "query"}},
	{Type: "sheets.read", Group: "Find", Name: "Read a Google Sheet", Icon: "table", Color: "sage", Outside: true,
		Blurb: "Each row becomes an item, named by the header row. Reads sheets the connected Google account can open.",
		Fields: []Field{{Key: "sheet", Label: "Sheet link", Kind: "text", Required: true, Hint: "Paste the Google Sheets link"},
			{Key: "tab", Label: "Tab", Kind: "text", Hint: "Blank for the first tab"},
			{Key: "rules", Label: "Only rows where", Kind: "rules", Hint: "e.g. status is empty"},
			{Key: "max", Label: "Most rows", Kind: "number", Default: 200}},
		Gives: []string{"(the sheet's columns)", "row"}},
	{Type: "leads.find", Group: "Find", Name: "Find leads", Icon: "funnel", Color: "sage",
		Blurb: "Picks leads from your pipeline, e.g. Warm leads with no reply for 3 days.",
		Fields: []Field{{Key: "rules", Label: "Leads where", Kind: "rules", Hint: "Fields: status, temp, source, tags, city, service, email, daysOld, daysQuiet"},
			{Key: "max", Label: "Most leads", Kind: "number", Default: 50}},
		Gives: []string{"leadId", "name", "company", "email", "phone", "status", "temp", "daysOld", "daysQuiet"}},
	{Type: "web.crawl", Group: "Find", Name: "Read their website", Icon: "globe", Color: "sage", Outside: true,
		Blurb: "Opens each item's website and its contact and about pages; finds emails, phones and social links.",
		Fields: []Field{{Key: "field", Label: "Website field", Kind: "text", Default: "website", Required: true},
			{Key: "pages", Label: "Extra pages to open", Kind: "number", Default: 3, Hint: "0–6: contact, about, team…"},
			{Key: "skipNoSite", Label: "Drop items without a website", Kind: "bool", Default: false},
			{Key: "text", Label: "Keep the page text (for AI)", Kind: "bool", Default: true, Adv: true}},
		Gives: []string{"emails", "email", "phones", "siteTitle", "siteDescription", "siteText", "siteOk", "domain", "instagram", "facebook", "linkedin", "whatsapp", "youtube"}},
	{Type: "apify.run", Group: "Find", Name: "Run an Apify scraper", Icon: "globe", Color: "sage", Outside: true,
		Blurb: "Runs any Apify actor and turns its results into items: the Meta Ad Library, Google Maps, Instagram, LinkedIn and thousands more. Needs an Apify token in Connections.",
		Cost:  "Billed by Apify per result or per run, depending on the actor",
		Fields: []Field{{Key: "actor", Label: "Actor", Kind: "text", Default: "automation-lab/facebook-ads-library", Required: true, Hint: "username/actor-name from apify.com"},
			{Key: "input", Label: "Input (JSON)", Kind: "textarea", Required: true, Hint: "The actor's input. Can use {{field}}: it runs once per incoming item with different input",
				Default: "{\"searchQueries\": [\"{{Niche}}\"], \"country\": \"{{Country | default: IN}}\", \"activeStatus\": \"active\", \"maxAds\": 200, \"includeAdDetails\": true, \"sortBy\": \"impressions\"}"},
			{Key: "max", Label: "Most results per run", Kind: "number", Default: 300, Hint: "Up to 1000"},
			{Key: "keep", Label: "Keep the incoming item's fields", Kind: "bool", Default: true, Adv: true},
			{Key: "wait", Label: "Wait up to (seconds)", Kind: "number", Default: 240, Adv: true, Hint: "30–290"}},
		Gives: []string{"(the actor's fields)", "pageName", "pageId", "linkUrl", "startDate", "bodyText", "adDetails.advertiser.instagramUsername", "adDetails.advertiser.instagramFollowers"}},
	{Type: "instagram.lookup", Group: "Find", Name: "Look up their Instagram", Icon: "image", Color: "sage",
		Blurb: "Reads each item's public Instagram profile (business and creator accounts): followers, posts, engagement, how often they post, bio and website. Uses Studio's own Instagram connection; free.",
		Fields: []Field{{Key: "field", Label: "Instagram username field", Kind: "text", Default: "instagram", Required: true, Hint: "A username, @handle or instagram.com link"},
			{Key: "drop", Label: "Drop items whose profile can't be read", Kind: "bool", Default: false}},
		Gives: []string{"igFollowers", "igPosts", "igEngagement", "igPerWeek", "igLastPost", "igBio", "igWebsite", "igName", "instagram"}},
	{Type: "http.request", Group: "Find", Name: "HTTP request", Icon: "code", Color: "sage", Outside: true,
		Blurb: "Calls any web API for each item. JSON answers are added to the item.",
		Fields: []Field{{Key: "method", Label: "Method", Kind: "select", Options: []string{"GET", "POST", "PUT", "PATCH", "DELETE"}, Default: "GET"},
			{Key: "url", Label: "URL", Kind: "text", Required: true, Hint: fillHint},
			{Key: "headers", Label: "Headers", Kind: "pairs", Hint: "Authorization = Bearer {{secret.myapi}}: secrets come from Workflow settings"},
			{Key: "body", Label: "Body (JSON)", Kind: "textarea", When: "method=POST|PUT|PATCH"},
			{Key: "field", Label: "Save the answer as", Kind: "text", Default: "response"},
			{Key: "once", Label: "Call once, not per item", Kind: "bool", Default: false, Adv: true}},
		Gives: []string{"response", "status"}},

	// ---- Shape ----
	{Type: "filter", Group: "Shape", Name: "Keep only", Icon: "filter", Color: "lav",
		Blurb:  "Keeps the items that match the rules, drops the rest.",
		Fields: []Field{{Key: "rules", Label: "Keep items where", Kind: "rules", Required: true, Default: "rating | at least | 4"}}},
	{Type: "if", Group: "Shape", Name: "If / else", Icon: "branch", Color: "lav", Ports: []string{"yes", "no"},
		Blurb:  "Sends matching items out of Yes and the rest out of No.",
		Fields: []Field{{Key: "rules", Label: "Yes when", Kind: "rules", Required: true, Default: "email | is not empty |"}}},
	{Type: "switch", Group: "Shape", Name: "Route by value", Icon: "branch", Color: "lav",
		Blurb: "One output per value of a field (e.g. tier: HOT, WARM, COLD) plus Other.",
		Fields: []Field{{Key: "field", Label: "Field", Kind: "text", Default: "tier", Required: true},
			{Key: "values", Label: "Values (comma separated)", Kind: "text", Default: "HOT,WARM,COLD", Required: true}}},
	{Type: "set", Group: "Shape", Name: "Set fields", Icon: "edit", Color: "lav",
		Blurb: "Adds or changes fields on each item, from templates.",
		Fields: []Field{{Key: "fields", Label: "Fields", Kind: "pairs", Required: true, Default: "firstName = {{name | first}}\ncity = {{address | after_last: , }}", Hint: fillHint},
			{Key: "only", Label: "Keep only these fields", Kind: "bool", Default: false, Adv: true}}},
	{Type: "split", Group: "Shape", Name: "One item per value", Icon: "list", Color: "lav",
		Blurb: "Turns a list field (like emails) into one item per value.",
		Fields: []Field{{Key: "field", Label: "List field", Kind: "text", Default: "emails", Required: true},
			{Key: "as", Label: "Save each value as", Kind: "text", Default: "email", Required: true}}},
	{Type: "dedupe", Group: "Shape", Name: "Remove duplicates", Icon: "copy", Color: "lav",
		Blurb: "Drops repeats in this run, and items already in Leads or in a sheet.",
		Fields: []Field{{Key: "key", Label: "Match on", Kind: "text", Default: "{{email}}{{phone}}{{name}}", Hint: "A template; items with the same value are repeats"},
			{Key: "leads", Label: "Also drop ones already in Leads", Kind: "bool", Default: true},
			{Key: "sheet", Label: "Also drop ones already in this sheet", Kind: "text", Hint: "Sheet link (optional)", Adv: true},
			{Key: "tab", Label: "Sheet tab", Kind: "text", Adv: true},
			{Key: "column", Label: "Sheet column to match", Kind: "text", Default: "Key", Adv: true}}},
	{Type: "group", Group: "Shape", Name: "Group by", Icon: "list", Color: "lav",
		Blurb: "Turns many items into one per value, e.g. one per advertiser from a list of ads, counting them and keeping the earliest and latest dates.",
		Fields: []Field{{Key: "by", Label: "Group by", Kind: "text", Default: "{{pageId}}", Required: true, Hint: "A template; items with the same value become one"},
			{Key: "count", Label: "Save the count as", Kind: "text", Default: "adsRunning"},
			{Key: "min", Label: "Earliest of (field)", Kind: "text", Default: "startDate", Hint: "Saved as first + the field name, e.g. firstStartDate"},
			{Key: "max", Label: "Latest of (field)", Kind: "text", Default: "startDate", Hint: "Saved as last + the field name"},
			{Key: "list", Label: "Collect values of (field)", Kind: "text", Default: "bodyText", Hint: "Up to 5 different values, saved as a list with an s on the end"}}},
	{Type: "sort", Group: "Shape", Name: "Sort", Icon: "sort", Color: "lav",
		Blurb: "Orders the items, e.g. highest score first.",
		Fields: []Field{{Key: "field", Label: "Field", Kind: "text", Default: "score", Required: true},
			{Key: "order", Label: "Order", Kind: "select", Options: []string{"Highest first", "Lowest first", "A to Z", "Z to A"}, Default: "Highest first"}}},
	{Type: "limit", Group: "Shape", Name: "Take the first", Icon: "list", Color: "lav",
		Blurb:  "Keeps only the first few items.",
		Fields: []Field{{Key: "n", Label: "How many", Kind: "number", Default: 10, Required: true}}},
	{Type: "wait", Group: "Shape", Name: "Wait", Icon: "clock", Color: "lav",
		Blurb:  "Pauses before the next block (up to 2 minutes), e.g. to space out requests.",
		Fields: []Field{{Key: "secs", Label: "Seconds", Kind: "number", Default: 10}}},

	// ---- Check ----
	{Type: "email.validate", Group: "Check", Name: "Check emails", Icon: "shield", Color: "mint", Ports: []string{"valid", "review", "invalid"},
		Blurb: "Picks each item's best email and checks it: format, junk, disposable, the domain's mail servers (MX). Free. Rules are in Workflow settings.",
		Fields: []Field{{Key: "field", Label: "Email field", Kind: "text", Default: "email", Hint: "Also looks in “emails” when this is empty"},
			{Key: "siteField", Label: "Website field", Kind: "text", Default: "website", Hint: "Emails on the website's own domain rank first"}},
		Gives: []string{"email", "emailStatus", "emailScore", "emailReasons", "mailProvider", "emailRole", "emailFree"}},
	{Type: "email.verify", Group: "Check", Name: "Verify emails (paid)", Icon: "shield", Color: "mint", Ports: []string{"valid", "review", "invalid"}, Outside: true,
		Blurb: "Asks a verification service (NeverBounce, ZeroBounce, MillionVerifier or Hunter, in Connections) whether each mailbox exists. Use after Check emails.",
		Cost:  "Each email checked costs one credit with your verifier",
		Fields: []Field{{Key: "field", Label: "Email field", Kind: "text", Default: "email"},
			{Key: "max", Label: "Most per run", Kind: "number", Default: 50}},
		Gives: []string{"verified", "verifyResult"}},
	{Type: "email.find", Group: "Check", Name: "Find the decision maker", Icon: "target", Color: "mint", Ports: []string{"valid", "risky", "not found"}, Outside: true,
		Blurb: "Looks up the owner's or a department head's work email from the company's website domain, with AnyMail Finder or Hunter (Connections → Decision-maker email finder). Risky means the address may not exist: don't email it.",
		Cost:  "Paid per email found (AnyMail Finder charges only for verified finds)",
		Fields: []Field{{Key: "domain", Label: "Company domain", Kind: "text", Default: "{{website | domain}}", Required: true},
			{Key: "services", Label: "Services, in order", Kind: "text", Default: "anymailfinder, findymail, leadmagic", Hint: "Tried one after another until one finds a valid email; only those set up in Connections are used (anymailfinder, hunter, findymail, leadmagic)"},
			{Key: "name", Label: "Person's name, if known", Kind: "text", Hint: "e.g. {{owner}} from “Pull out details with AI”; skips the role search", Adv: true},
			{Key: "category", Label: "Role", Kind: "select", Options: []string{"ceo", "marketing", "sales", "operations", "finance", "it", "hr", "engineering"}, Default: "ceo"},
			{Key: "use", Label: "Use it as the item's email", Kind: "bool", Default: true, Hint: "Also sets firstName"},
			{Key: "max", Label: "Most lookups per run", Kind: "number", Default: 30}},
		Gives: []string{"dmEmail", "dmName", "dmTitle", "dmLinkedIn", "dmStatus", "dmSource", "firstName"}},
	{Type: "phone.format", Group: "Check", Name: "Tidy phone numbers", Icon: "phone", Color: "mint",
		Blurb: "Writes phone numbers in international form (+91…) and adds a WhatsApp link.",
		Fields: []Field{{Key: "field", Label: "Phone field", Kind: "text", Default: "phone"},
			{Key: "country", Label: "Country", Kind: "select", Options: []string{"IN", "US", "GB", "AE", "SG", "AU", "CA"}, Default: "IN"}},
		Gives: []string{"phone", "whatsapp"}},

	// ---- AI ----
	{Type: "ai.write", Group: "AI", Name: "Write with AI", Icon: "sparkle", Color: "pink",
		Blurb: "Writes text for each item, like an outreach message, with the AI you choose.",
		Fields: []Field{{Key: "provider", Label: "AI", Kind: "provider", Hint: "Blank uses the default in Workflow settings"},
			{Key: "model", Label: "Model", Kind: "model", Adv: true},
			{Key: "prompt", Label: "Instructions", Kind: "textarea", Required: true, Hint: fillHint,
				Default: "Write a short, friendly WhatsApp message (under 60 words) to {{name}}, a business in {{address}} rated {{rating}} from {{reviews}} Google reviews. Offer our help bringing in more customers, and ask if they'd like a quick chat. No hashtags."},
			{Key: "field", Label: "Save the text as", Kind: "text", Default: "message", Required: true},
			{Key: "system", Label: "Who's writing (system prompt)", Kind: "textarea", Hint: "Blank uses “About your business” from Workflow settings", Adv: true}},
		Gives: []string{"message"}},
	{Type: "ai.score", Group: "AI", Name: "Score leads with AI", Icon: "target", Color: "pink",
		Blurb: "Rates each item 0–100 against your ideal customer and tags it HOT, WARM or COLD, with a reason and an opening line.",
		Fields: []Field{{Key: "provider", Label: "AI", Kind: "provider"},
			{Key: "model", Label: "Model", Kind: "model", Adv: true},
			{Key: "icp", Label: "Ideal customer", Kind: "textarea", Hint: "Blank uses the one in Workflow settings"},
			{Key: "use", Label: "Fields to judge from", Kind: "text", Default: "name,address,rating,reviews,website,siteTitle,siteDescription,siteText,emailStatus", Adv: true},
			{Key: "opener", Label: "Also write a personal opening line", Kind: "bool", Default: true}},
		Gives: []string{"score", "tier", "why", "opener", "painPoint"}},
	{Type: "ai.extract", Group: "AI", Name: "Pull out details with AI", Icon: "sparkle", Color: "pink",
		Blurb: "Reads text (like a website) and fills the fields you name, e.g. owner name, services, price range.",
		Fields: []Field{{Key: "provider", Label: "AI", Kind: "provider"},
			{Key: "model", Label: "Model", Kind: "model", Adv: true},
			{Key: "from", Label: "Read", Kind: "textarea", Default: "{{siteTitle}}\n{{siteDescription}}\n{{siteText}}", Required: true},
			{Key: "fields", Label: "Fields to fill (name = what it is)", Kind: "pairs", Required: true,
				Default: "owner = the owner's or founder's name\nservices = their main services, comma separated\nniche = their niche in 3 words"}},
		Gives: []string{"(the fields you name)"}},

	// ---- Studio ----
	{Type: "lead.add", Group: "Studio", Name: "Add to Leads", Icon: "plus", Color: "sky",
		Blurb: "Adds each item to the Leads pipeline (skips ones already there).",
		Fields: []Field{{Key: "notes", Label: "Notes", Kind: "textarea", Default: "{{why}}\n\n{{message}}\n\nGoogle Maps: {{maps}}"},
			{Key: "service", Label: "Service", Kind: "text", Default: "Website"},
			{Key: "temp", Label: "Temperature", Kind: "select", Options: []string{"From score", "Cold", "Warm", "Hot"}, Default: "From score"},
			{Key: "source", Label: "Source", Kind: "select", Options: []string{"Cold outreach", "Referral", "Website form", "Instagram DM", "WhatsApp", "LinkedIn", "Other"}, Default: "Cold outreach"},
			{Key: "tags", Label: "Tags", Kind: "text", Default: "workflow", Hint: "Comma separated; “workflow” is always added"},
			{Key: "map", Label: "Lead fields", Kind: "pairs", Adv: true, Default: "name = {{name}}\nemail = {{email}}\nphone = {{phone}}\nwebsite = {{website}}\ninstagram = {{instagram}}\ncity = {{city}}"}},
		Gives: []string{"leadId"}},
	{Type: "lead.update", Group: "Studio", Name: "Update the lead", Icon: "edit", Color: "sky",
		Blurb: "Changes each item's lead (needs {{leadId}}): stage, temperature, next step, notes, tags.",
		Fields: []Field{{Key: "status", Label: "Stage", Kind: "select", Options: []string{"Keep", "New", "Contacted", "Discovery", "Proposal", "Negotiation", "Won", "Lost"}, Default: "Keep"},
			{Key: "temp", Label: "Temperature", Kind: "select", Options: []string{"Keep", "From score", "Cold", "Warm", "Hot"}, Default: "Keep"},
			{Key: "next", Label: "Next step", Kind: "text"},
			{Key: "nextIn", Label: "Next step in (days)", Kind: "number", Default: 0},
			{Key: "note", Label: "Add to notes", Kind: "textarea"},
			{Key: "tags", Label: "Add tags", Kind: "text"}}},
	{Type: "task.add", Group: "Studio", Name: "Create a task", Icon: "check", Color: "sky",
		Blurb: "Adds a task to Studio's Tasks for each item.",
		Fields: []Field{{Key: "title", Label: "Task", Kind: "text", Default: "Reply to {{name}}", Required: true},
			{Key: "due", Label: "Due in (days)", Kind: "number", Default: 0},
			{Key: "priority", Label: "Priority", Kind: "select", Options: []string{"Normal", "High", "Low"}, Default: "High"},
			{Key: "notes", Label: "Notes", Kind: "textarea", Default: "{{message}}"},
			{Key: "once", Label: "One task for all items", Kind: "bool", Default: false, Adv: true}}},
	{Type: "post.draft", Group: "Studio", Name: "Draft an Instagram post", Icon: "image", Color: "sky",
		Blurb: "Saves a Drafting post in the Instagram queue for you to finish. Never publishes.",
		Fields: []Field{{Key: "title", Label: "Title", Kind: "text", Default: "{{name}}", Required: true},
			{Key: "caption", Label: "Caption", Kind: "textarea", Default: "{{message}}"},
			{Key: "format", Label: "Format", Kind: "select", Options: []string{"Static", "Carousel", "Reel"}, Default: "Static"}}},

	// ---- Sheets ----
	{Type: "sheets.write", Group: "Sheets", Name: "Save to a Google Sheet", Icon: "table", Color: "sage", Outside: true,
		Blurb: "Adds each item as a row, or updates the row with the same key. Makes the tab and its headers if they're missing.",
		Fields: []Field{{Key: "sheet", Label: "Sheet link", Kind: "text", Required: true},
			{Key: "tab", Label: "Tab", Kind: "text", Default: "Leads", Required: true},
			{Key: "mode", Label: "How", Kind: "select", Options: []string{"Update or add", "Always add", "Update the row it came from"}, Default: "Update or add", Hint: "The last one changes the source row read by “Read a Google Sheet”, e.g. Status = done"},
			{Key: "key", Label: "Key column", Kind: "text", Default: "Key", When: "mode=Update or add", Hint: "Rows with the same value here are updated"},
			{Key: "columns", Label: "Columns (Column = value)", Kind: "pairs", Required: true,
				Default: "Key = {{placeId | default: email}}\nBusiness = {{name}}\nEmail = {{email}}\nEmail check = {{emailStatus}}\nPhone = {{phone}}\nWebsite = {{website}}\nRating = {{rating}}\nScore = {{score}}\nTier = {{tier}}\nWhy = {{why}}\nOpener = {{opener}}\nMaps = {{maps}}\nUpdated = {{now}}"}},
		Gives: []string{"sheetRow"}},

	// ---- Send ----
	{Type: "email.send", Group: "Send", Name: "Email them", Icon: "mail", Color: "peach", Outside: true,
		Blurb: "Writes an email to each item. Draft puts it in the Outbox for you to check and send; Send goes now. Skips people who unsubscribed and keeps to your daily limit.",
		Fields: []Field{{Key: "mode", Label: "Draft or send", Kind: "select", Options: []string{"Draft (Outbox)", "Send now"}, Default: "Draft (Outbox)", Required: true},
			{Key: "to", Label: "To", Kind: "text", Default: "{{email}}", Required: true},
			{Key: "subject", Label: "Subject", Kind: "text", Default: "Quick idea for {{name}}", Required: true, Hint: "Several lines: each email gets one of them (A/B test)"},
			{Key: "body", Label: "Message", Kind: "textarea", Required: true, Hint: fillHint + ". Your signature and unsubscribe line are added from Workflow settings",
				Default: "Hi {{firstName | default: there}},\n\n{{opener}}\n\n{{message}}"},
			{Key: "onlyValid", Label: "Only to emails that passed the check", Kind: "bool", Default: true}},
		Gives: []string{"outboxId", "sent"}},
	{Type: "email.send.us", Group: "Send", Name: "Email them (US)", Icon: "mail", Color: "peach", Outside: true,
		Blurb: "For US prospects: uses your US sender, signature and postal address (required by US law, CAN-SPAM) from Workflow settings, and sends only on US weekdays during US business hours, up to the US daily limit. Draft or queue, like “Email them”.",
		Fields: []Field{{Key: "mode", Label: "Draft or send", Kind: "select", Options: []string{"Draft (Outbox)", "Send now"}, Default: "Draft (Outbox)", Required: true},
			{Key: "to", Label: "To", Kind: "text", Default: "{{email}}", Required: true},
			{Key: "subject", Label: "Subject", Kind: "text", Default: "Quick question about {{name}}", Required: true, Hint: "Several lines: each email gets one of them (A/B test). Keep it honest: US law bans misleading subjects"},
			{Key: "body", Label: "Message", Kind: "textarea", Required: true, Hint: fillHint + ". Your US signature, postal address and unsubscribe line are added",
				Default: "Hi {{firstName | default: there}},\n\n{{icebreaker}}"},
			{Key: "onlyValid", Label: "Only to emails that passed the check", Kind: "bool", Default: true}},
		Gives: []string{"outboxId", "sent"}},
	{Type: "whatsapp.link", Group: "Send", Name: "WhatsApp link", Icon: "chat", Color: "peach",
		Blurb: "Makes a click-to-chat link with the message filled in, for you to send from your phone.",
		Fields: []Field{{Key: "phone", Label: "Phone field", Kind: "text", Default: "phone"},
			{Key: "text", Label: "Message", Kind: "textarea", Default: "{{message}}"}},
		Gives: []string{"whatsappLink"}},
	{Type: "email.me", Group: "Send", Name: "Email me", Icon: "mail", Color: "peach",
		Blurb: "Emails you (Studio's admin address) a summary. Never emails anyone else.",
		Fields: []Field{{Key: "subject", Label: "Subject", Kind: "text", Default: "{{count}} new prospects from Studio", Required: true},
			{Key: "intro", Label: "Opening line", Kind: "textarea", Default: "Here's what the workflow found:"},
			{Key: "each", Label: "For each item", Kind: "textarea", Default: "{{name}} · {{phone}} · {{email}}\n{{message}}"}}},
	{Type: "notify.chat", Group: "Send", Name: "Message me on Slack or Telegram", Icon: "bell", Color: "peach", Outside: true,
		Blurb: "Posts a message to your Slack channel or Telegram chat (set up in Connections).",
		Fields: []Field{{Key: "to", Label: "Where", Kind: "select", Options: []string{"Slack", "Telegram"}, Default: "Telegram"},
			{Key: "text", Label: "Message", Kind: "textarea", Default: "{{count}} new leads: {{names}}", Required: true},
			{Key: "each", Label: "One message per item", Kind: "bool", Default: false}}},

	// ---- Report ----
	{Type: "report", Group: "Report", Name: "Instagram & ads report", Icon: "chart", Color: "peach",
		Blurb:  "Pulls @aftermorphe's Instagram numbers and the ad account's spend and results.",
		Fields: []Field{{Key: "days", Label: "Period", Kind: "select", Options: []string{"7", "14", "30"}, Default: "7"}},
		Gives:  []string{"subject", "report"}},
}

// Find returns a block by type.
func Find(t string) (Block, bool) {
	for _, b := range Blocks {
		if b.Type == t {
			return b, true
		}
	}
	return Block{}, false
}
