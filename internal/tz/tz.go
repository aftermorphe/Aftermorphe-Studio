// Package tz lists the time zones Studio offers for clients and works out a
// client's zone from their country.
package tz

import "strings"

// Zone is an IANA time zone with a friendly name.
type Zone struct {
	ID    string `json:"id"`
	Label string `json:"label"`
	City  string `json:"city"` // used in emails, e.g. "London time"
}

// Zones offered in Studio, India first.
var Zones = []Zone{
	{"Asia/Kolkata", "India", "India"},
	{"Asia/Dubai", "UAE", "Dubai"}, {"Asia/Riyadh", "Saudi Arabia", "Riyadh"}, {"Asia/Qatar", "Qatar", "Doha"},
	{"Asia/Karachi", "Pakistan", "Karachi"}, {"Asia/Dhaka", "Bangladesh", "Dhaka"}, {"Asia/Kathmandu", "Nepal", "Kathmandu"}, {"Asia/Colombo", "Sri Lanka", "Colombo"},
	{"Asia/Singapore", "Singapore", "Singapore"}, {"Asia/Kuala_Lumpur", "Malaysia", "Kuala Lumpur"}, {"Asia/Bangkok", "Thailand", "Bangkok"}, {"Asia/Jakarta", "Indonesia (Jakarta)", "Jakarta"},
	{"Asia/Hong_Kong", "Hong Kong", "Hong Kong"}, {"Asia/Shanghai", "China", "Shanghai"}, {"Asia/Tokyo", "Japan", "Tokyo"}, {"Asia/Seoul", "South Korea", "Seoul"},
	{"Europe/London", "United Kingdom", "London"}, {"Europe/Dublin", "Ireland", "Dublin"}, {"Europe/Paris", "France", "Paris"}, {"Europe/Berlin", "Germany", "Berlin"},
	{"Europe/Amsterdam", "Netherlands", "Amsterdam"}, {"Europe/Madrid", "Spain", "Madrid"}, {"Europe/Rome", "Italy", "Rome"}, {"Europe/Zurich", "Switzerland", "Zurich"}, {"Europe/Stockholm", "Sweden", "Stockholm"},
	{"Africa/Johannesburg", "South Africa", "Johannesburg"}, {"Africa/Lagos", "Nigeria", "Lagos"}, {"Africa/Nairobi", "Kenya", "Nairobi"},
	{"America/New_York", "US Eastern", "New York"}, {"America/Chicago", "US Central", "Chicago"}, {"America/Denver", "US Mountain", "Denver"}, {"America/Los_Angeles", "US Pacific", "Los Angeles"},
	{"America/Toronto", "Canada Eastern", "Toronto"}, {"America/Vancouver", "Canada Pacific", "Vancouver"}, {"America/Mexico_City", "Mexico", "Mexico City"}, {"America/Sao_Paulo", "Brazil", "São Paulo"},
	{"Australia/Sydney", "Australia Eastern", "Sydney"}, {"Australia/Perth", "Australia Western", "Perth"}, {"Pacific/Auckland", "New Zealand", "Auckland"},
	{"UTC", "UTC", "UTC"},
}

// IDs of the offered zones.
func IDs() []string {
	out := make([]string, len(Zones))
	for i, z := range Zones {
		out[i] = z.ID
	}
	return out
}

// Get finds an offered zone.
func Get(id string) (Zone, bool) {
	for _, z := range Zones {
		if z.ID == id {
			return z, true
		}
	}
	return Zone{}, false
}

// Countries maps a country (lower case, common spellings) to its main zone.
// Countries with several zones get the most common business one; set the
// client's time zone to override.
var Countries = map[string]string{
	"india": "Asia/Kolkata", "in": "Asia/Kolkata", "bharat": "Asia/Kolkata",
	"uae": "Asia/Dubai", "united arab emirates": "Asia/Dubai", "dubai": "Asia/Dubai", "abu dhabi": "Asia/Dubai",
	"saudi arabia": "Asia/Riyadh", "ksa": "Asia/Riyadh", "qatar": "Asia/Qatar", "oman": "Asia/Dubai", "bahrain": "Asia/Qatar", "kuwait": "Asia/Riyadh",
	"pakistan": "Asia/Karachi", "bangladesh": "Asia/Dhaka", "nepal": "Asia/Kathmandu", "sri lanka": "Asia/Colombo",
	"singapore": "Asia/Singapore", "malaysia": "Asia/Kuala_Lumpur", "thailand": "Asia/Bangkok", "indonesia": "Asia/Jakarta", "vietnam": "Asia/Bangkok",
	"hong kong": "Asia/Hong_Kong", "china": "Asia/Shanghai", "japan": "Asia/Tokyo", "south korea": "Asia/Seoul", "korea": "Asia/Seoul", "philippines": "Asia/Hong_Kong",
	"uk": "Europe/London", "united kingdom": "Europe/London", "england": "Europe/London", "scotland": "Europe/London", "wales": "Europe/London", "great britain": "Europe/London", "gb": "Europe/London",
	"ireland": "Europe/Dublin", "france": "Europe/Paris", "germany": "Europe/Berlin", "netherlands": "Europe/Amsterdam", "holland": "Europe/Amsterdam", "belgium": "Europe/Paris",
	"spain": "Europe/Madrid", "portugal": "Europe/London", "italy": "Europe/Rome", "switzerland": "Europe/Zurich", "austria": "Europe/Berlin", "sweden": "Europe/Stockholm",
	"norway": "Europe/Stockholm", "denmark": "Europe/Stockholm", "finland": "Europe/Stockholm", "poland": "Europe/Berlin",
	"south africa": "Africa/Johannesburg", "nigeria": "Africa/Lagos", "kenya": "Africa/Nairobi", "egypt": "Africa/Johannesburg",
	"usa": "America/New_York", "us": "America/New_York", "united states": "America/New_York", "united states of america": "America/New_York", "america": "America/New_York",
	"canada": "America/Toronto", "mexico": "America/Mexico_City", "brazil": "America/Sao_Paulo",
	"australia": "Australia/Sydney", "new zealand": "Pacific/Auckland", "nz": "Pacific/Auckland",
}

// ForCountry is the zone for a country name, or "" when unknown.
func ForCountry(country string) string {
	c := strings.ToLower(strings.TrimSpace(strings.Trim(country, ".")))
	return Countries[c]
}

// For picks a client's zone: their saved zone, else their country's.
func For(zone, country string) string {
	if _, ok := Get(strings.TrimSpace(zone)); ok {
		return strings.TrimSpace(zone)
	}
	return ForCountry(country)
}
