package portland

import (
	"regexp"
	"strings"

	"github.com/PuerkitoBio/goquery"

	"github.com/mpKness/civic/internal/model"
)

// Places: street addresses, streets, neighborhoods, named areas and council
// districts named on a document page. They become suggestions to link the
// document to areas of the city; nothing is linked without a person's
// approval.

const (
	dirPat  = `(?:N|NE|NW|SE|SW|S|North|Northeast|Northwest|Southeast|Southwest|South)\.?`
	namePat = `(?:\d{1,3}(?:st|nd|rd|th)|[A-Z][a-zA-Z'’.]+(?:\s[A-Z][a-zA-Z'’.]+){0,3})`
	sufPat  = `(?:Street|St|Avenue|Ave|Boulevard|Blvd|Road|Rd|Drive|Dr|Way|Lane|Ln|Court|Ct|Place|Pl|Parkway|Pkwy|Highway|Hwy|Terrace|Ter|Circle|Loop)(?:\.|\b)`
)

var (
	// 7250 NE Lombard St; 2734-2738 NE Alberta St; 7101–7103 SE Division St.
	addressRe = regexp.MustCompile(`\b(\d{1,6})(?:\s?[-–]\s?\d{1,6})?\s+(` + dirPat + `)\s+(` + namePat + `)\s+(` + sufPat + `)`)
	streetRe  = regexp.MustCompile(`\b(` + dirPat + `)\s+(` + namePat + `)\s+(` + sufPat + `)`)
	// Multnomah County property IDs.
	taxLotRe          = regexp.MustCompile(`\bR\d{6}\b`)
	districtRe        = regexp.MustCompile(`\b(?:Council\s+)?District\s+([1-4])\b`)
	citywideRe        = regexp.MustCompile(`(?i)\bcity-?wide\b|\bthroughout the city\b`)
	streetSuffixAfter = regexp.MustCompile(`^\s+` + sufPat)
	directionBefore   = regexp.MustCompile(`\b(?:N|NE|NW|SE|SW|S)\.?\s$`)
	spaceRe           = regexp.MustCompile(`[\s\x{00a0}\x{202f}]+`)

	// Words that look like a street name's first word but start a sentence
	// fragment instead ("Northeast Neighborhood Housing Strategy").
	notStreetWord = map[string]bool{"Neighborhood": true, "Parking": true, "Quadrant": true, "Portland": true, "Housing": true, "Oregon": true, "Plan": true}

	// Neighborhood names that are also streets, schools, people or
	// businesses: only counted with the word "neighborhood" nearby.
	ambiguousNeighborhood = map[string]bool{
		"Boise": true, "Bridgeton": true, "Concordia": true, "Eliot": true, "Forest Park": true, "Grant Park": true,
		"Hillside": true, "Hollywood": true, "Homestead": true, "Humboldt": true, "Kenton": true, "Kerns": true,
		"King": true, "Lloyd": true, "Maplewood": true, "Markham": true, "Mill Park": true, "Multnomah": true,
		"Old Town": true, "Overlook": true, "Piedmont": true, "Portland Downtown": true, "Reed": true,
		"Richmond": true, "Russell": true, "Sabin": true, "Sumner": true, "Vernon": true, "Wilkes": true,
		"Woodlawn": true,
	}
	neighborhoodRes = compileNeighborhoods()

	// Named parts of the city that are not neighborhoods (or are better
	// known by another name), with the name they are filed under.
	namedAreas = []struct {
		re   *regexp.Regexp
		name string
	}{
		{regexp.MustCompile(`\bCentral City\b`), "Central City"},
		{regexp.MustCompile(`\bCentral Eastside\b`), "Central Eastside"},
		{regexp.MustCompile(`\bLloyd (?:District|Center)\b`), "Lloyd District"},
		{regexp.MustCompile(`\bOld Town[ /]Chinatown\b|\bChinatown\b`), "Old Town/Chinatown"},
		{regexp.MustCompile(`\bSouth Waterfront\b`), "South Waterfront"},
		{regexp.MustCompile(`\bGateway (?:District|Regional Center|area)\b`), "Gateway"},
		{regexp.MustCompile(`\bJade District\b`), "Jade District"},
		{regexp.MustCompile(`\bColumbia Corridor\b`), "Columbia Corridor"},
		{regexp.MustCompile(`\bRivergate\b`), "Rivergate"},
		{regexp.MustCompile(`\bSwan Island\b`), "Swan Island"},
		{regexp.MustCompile(`\bEast Portland\b`), "East Portland"},
		{regexp.MustCompile(`\bNorth Portland\b`), "North Portland"},
		{regexp.MustCompile(`\bDowntown(?: Portland)?\b`), "Downtown"},
		{regexp.MustCompile(`\bWest End\b`), "West End"},
		{regexp.MustCompile(`\bAlbina\b`), "Albina"},
		{regexp.MustCompile(`\b82nd Avenue\b`), "82nd Avenue corridor"},
		{regexp.MustCompile(`\bCritical Energy Infrastructure(?: \(CEI\))? Hub\b|\bCEI Hub\b`), "CEI Hub"},
		{regexp.MustCompile(`\bPortland International Airport\b`), "Portland International Airport"},
		{regexp.MustCompile(`\bJohnson Creek\b`), "Johnson Creek"},
		{regexp.MustCompile(`\bTryon Creek\b`), "Tryon Creek"},
		{regexp.MustCompile(`\b(Cully|East 205|Lents|Sumner-Parkrose-Columbia Corridor-Argay|Westside|82nd Avenue) (?:Tax Increment Financ(?:e|ing)|TIF) District\b`), ""}, // named from the match
	}

	dirAbbrev = map[string]string{"north": "N", "northeast": "NE", "northwest": "NW", "southeast": "SE", "southwest": "SW", "south": "S"}
	sufAbbrev = map[string]string{"street": "St", "avenue": "Ave", "boulevard": "Blvd", "road": "Rd", "drive": "Dr", "lane": "Ln",
		"court": "Ct", "place": "Pl", "parkway": "Pkwy", "highway": "Hwy", "terrace": "Ter"}
)

func compileNeighborhoods() map[string]*regexp.Regexp {
	out := map[string]*regexp.Regexp{}
	for _, n := range neighborhoods {
		p := regexp.QuoteMeta(n)
		p = strings.ReplaceAll(p, `\.`, `\.?`)
		p = strings.ReplaceAll(p, "'", "['’]?")
		p = strings.ReplaceAll(p, "-", `[-– ]`)
		out[n] = regexp.MustCompile(`\b` + p + `\b`)
	}
	return out
}

// skipPlaces reports whether a document's places should not be recorded:
// appointments name where appointees live, and public communications are
// what members of the public said. Neither says where the city is acting.
func skipPlaces(docType, title string) bool {
	if docType == "public_communication" {
		return true
	}
	t := strings.ToLower(strings.TrimSpace(strings.TrimLeft(title, "*\u200b ")))
	for _, p := range []string{"appoint", "reappoint", "remove member", "confirm appointment", "confirm the appointment"} {
		if strings.HasPrefix(t, p) {
			return true
		}
	}
	return false
}

// placeText is the page text to look for places in: the article without
// the history table and screen-reader labels, one block per line. Exhibit
// names are kept; they often carry the address.
func placeText(article *goquery.Selection) string {
	body := article.Clone()
	body.Find(".visually-hidden, script, style").Remove()
	body.Find("h2").FilterFunction(func(_ int, h *goquery.Selection) bool {
		return text(h) == "Document history"
	}).Closest(".view").Remove()
	var parts []string
	body.Find("p, li, td, h2, h3, h4, .field__item").Each(func(_ int, s *goquery.Selection) {
		if s.Find("p, li, td, .field__item").Length() == 0 {
			if t := text(s); t != "" {
				parts = append(parts, t)
			}
		}
	})
	return strings.Join(parts, "\n")
}

// extractPlaces finds the places a document names.
func extractPlaces(title, txt string, recID model.ID) []model.Place {
	title = normSpace(title)
	txt = normSpace(txt)
	var out []model.Place
	idx := map[string]int{}
	add := func(kind, value, raw string, ctx string) {
		if value == "" {
			return
		}
		k := kind + " " + strings.ToLower(value)
		inTitle := title != "" && strings.Contains(strings.ToLower(title), strings.ToLower(raw))
		if i, ok := idx[k]; ok {
			out[i].InTitle = out[i].InTitle || inTitle
			return
		}
		idx[k] = len(out)
		out = append(out, model.Place{Kind: kind, Value: value, Text: raw, Context: ctx, InTitle: inTitle, SourceRecordID: recID})
	}
	all := title + "\n" + txt

	addressed := map[string]bool{} // streets already part of an address
	for _, m := range addressRe.FindAllStringSubmatchIndex(all, -1) {
		dir, name, suf := all[m[4]:m[5]], all[m[6]:m[7]], all[m[8]:m[9]]
		if notStreetWord[firstWord(name)] {
			continue
		}
		st := normStreet(dir, name, suf)
		addressed[strings.ToLower(st)] = true
		add(model.PlaceAddress, all[m[2]:m[3]]+" "+st, strings.TrimSuffix(all[m[0]:m[1]], "."), sentence(all, m[0], m[1]))
	}
	for _, m := range streetRe.FindAllStringSubmatchIndex(all, -1) {
		dir, name, suf := all[m[2]:m[3]], all[m[4]:m[5]], all[m[6]:m[7]]
		if notStreetWord[firstWord(name)] {
			continue
		}
		st := normStreet(dir, name, suf)
		if addressed[strings.ToLower(st)] {
			continue
		}
		add(model.PlaceStreet, st, strings.TrimSuffix(all[m[0]:m[1]], "."), sentence(all, m[0], m[1]))
	}
	for _, m := range taxLotRe.FindAllStringIndex(all, -1) {
		add(model.PlaceTaxLot, all[m[0]:m[1]], all[m[0]:m[1]], sentence(all, m[0], m[1]))
	}
	for _, n := range neighborhoods {
		for _, m := range neighborhoodRes[n].FindAllStringIndex(all, -1) {
			// Part of a street name: "SE Woodstock Blvd", "N Lombard St".
			if streetSuffixAfter.MatchString(all[m[1]:min(len(all), m[1]+12)]) || directionBefore.MatchString(all[max(0, m[0]-4):m[0]]) {
				continue
			}
			if ambiguousNeighborhood[n] {
				near := strings.ToLower(all[max(0, m[0]-60):min(len(all), m[1]+60)])
				if !strings.Contains(near, "neighborhood") {
					continue
				}
			}
			add(model.PlaceNeighborhood, n, all[m[0]:m[1]], sentence(all, m[0], m[1]))
			break
		}
	}
	for _, a := range namedAreas {
		if m := a.re.FindStringIndex(all); m != nil {
			name := a.name
			if name == "" {
				name = all[m[0]:m[1]]
			}
			add(model.PlaceArea, name, all[m[0]:m[1]], sentence(all, m[0], m[1]))
		}
	}
	for _, m := range districtRe.FindAllStringSubmatchIndex(all, -1) {
		raw := all[m[0]:m[1]]
		near := strings.ToLower(all[max(0, m[0]-80):min(len(all), m[1]+80)])
		// "District 2" alone could be a school or TIF district; require the
		// council to be named nearby.
		if !strings.HasPrefix(raw, "Council") && !strings.Contains(near, "council") {
			continue
		}
		before := strings.ToLower(all[max(0, m[0]-25):m[0]])
		if strings.Contains(before, "school") || strings.Contains(before, "metro") || strings.Contains(before, "financ") {
			continue
		}
		add(model.PlaceDistrict, all[m[2]:m[3]], raw, sentence(all, m[0], m[1]))
	}
	if m := citywideRe.FindStringIndex(all); m != nil {
		add(model.PlaceCitywide, "citywide", all[m[0]:m[1]], sentence(all, m[0], m[1]))
	}
	return out
}

func normSpace(s string) string {
	return strings.TrimSpace(spaceRe.ReplaceAllStringFunc(s, keepNewline))
}

func keepNewline(s string) string {
	if strings.Contains(s, "\n") {
		return "\n"
	}
	return " "
}

func firstWord(s string) string {
	if i := strings.IndexByte(s, ' '); i >= 0 {
		return s[:i]
	}
	return s
}

// normStreet writes a street the way Portland's address files do:
// "Southeast Stark Street." -> "SE Stark St".
func normStreet(dir, name, suf string) string {
	d := strings.TrimSuffix(dir, ".")
	if a, ok := dirAbbrev[strings.ToLower(d)]; ok {
		d = a
	}
	s := strings.TrimSuffix(suf, ".")
	if a, ok := sufAbbrev[strings.ToLower(s)]; ok {
		s = a
	}
	return d + " " + strings.TrimSuffix(name, ".") + " " + s
}
