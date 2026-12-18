package web

import (
	"regexp"
	"strings"
)

// Topics are a small, fixed set of subject tags shown on documents so a
// list can be scanned at a glance. They are worked out from the document's
// bureau (department) when it has one, else from words in its title. It is
// a reading aid, not a record: the bureau and title stay on the page.

type topicRule struct {
	key   string
	label string
	re    *regexp.Regexp
}

// Order matters: the first rule that matches wins, so narrower subjects
// (homelessness, public safety) come before broader ones (housing, budget).
var topicRules = []topicRule{
	{"homelessness", "Homelessness", regexp.MustCompile(`(?i)homeless|shelter|houseless|urban alchemy|camping|safe rest`)},
	{"safety", "Public safety", regexp.MustCompile(`(?i)police|\bfire\b|fire ?fighter|fire & rescue|fire and rescue|community safety|emergency (management|communications)|\b911\b|\bboec\b|public safety|\bcrimes?\b|\bguns?\b|firearm|violence|jail`)},
	{"housing", "Housing", regexp.MustCompile(`(?i)housing|tenant|renter|rental|landlord|affordable home|home ?ownership`)},
	{"transportation", "Transportation", regexp.MustCompile(`(?i)transportation|\bpbot\b|street|traffic|transit|\bbikes?\b|bicycle|pedestrian|sidewalk|parking|\broads?\b|bridge|vision zero|\btrimet\b`)},
	{"environment", "Environment", regexp.MustCompile(`(?i)sustainability|\bbps\b|environmental services|\bbes\b|water|sewer|storm ?water|climate|energy|fuel|\btrees?\b|urban forest|clean energy|\bpcef\b|recycl|garbage|waste|\brivers?\b|natural (area|hazard)|watershed|bull run`)},
	{"parks", "Parks", regexp.MustCompile(`(?i)\bparks?\b|recreation|community center|golf|\barts?\b|culture|library`)},
	{"land", "Land use", regexp.MustCompile(`(?i)permitting|development|zoning|\bzones?\b|comprehensive plan|land use|title 33|planning|moratorium|urban renewal|tax increment|\btif\b|prosper portland`)},
	{"business", "Business", regexp.MustCompile(`(?i)business|license|cannabis|economic|small business|workforce|labor standards`)},
	{"budget", "Budget", regexp.MustCompile(`(?i)budget|revenue|finance|grant|appropriat|\btax\b|taxes|\bfees?\b|\bbonds?\b|debt|audit|procure|contract|purchas|settlement|claim`)},
	{"health", "Health", regexp.MustCompile(`(?i)health|medicare|medical|addiction|overdose|behavioral|mental`)},
	{"community", "Community", regexp.MustCompile(`(?i)civic life|equity|human rights|neighborhood|community|disabilit|immigra|youth|senior|veteran|proclaim|proclamation|honor|recogni`)},
	{"governance", "Governance", regexp.MustCompile(`(?i)government|council|charter|election|ethics|auditor|attorney|human resources|technology|\bai\b|artificial intelligence|appoint|commission|committee|salary|\bcode\b|policy|administrat|lobby|legislative`)},
}

// topicFor returns the topic key and label for a document, or empty strings
// when nothing matches. A bureau that matches nothing doesn't stop the
// title from being tried.
func topicFor(department, title string) (key, label string) {
	for _, s := range []string{department, title} {
		s = strings.TrimSpace(s)
		if s == "" {
			continue
		}
		for _, r := range topicRules {
			if r.re.MatchString(s) {
				return r.key, r.label
			}
		}
	}
	return "", ""
}

// topicJSON is a topic tag.
type topicJSON struct {
	Key   string `json:"key"`
	Label string `json:"label"`
}

func topicOf(department, title string) *topicJSON {
	k, l := topicFor(department, title)
	if k == "" {
		return nil
	}
	return &topicJSON{Key: k, Label: l}
}

// topicLabels maps every topic key to its label, in rule order.
func topicLabels() []topicJSON {
	out := make([]topicJSON, 0, len(topicRules))
	for _, r := range topicRules {
		out = append(out, topicJSON{Key: r.key, Label: r.label})
	}
	return out
}

// emergencyTitle reports whether a title is marked as an emergency (Portland
// prefixes emergency ordinances with "*"), and returns it without the mark.
func emergencyTitle(docType, title string) (bool, string) {
	t := strings.TrimSpace(title)
	marked := strings.HasPrefix(t, "*")
	t = strings.TrimSpace(strings.TrimLeft(t, "*"))
	return marked || strings.Contains(strings.ToLower(docType), "emergency"), t
}
