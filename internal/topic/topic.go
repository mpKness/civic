// Package topic tags documents with a subject.
//
// Topics are a small, fixed set of subject tags shown on documents so a
// list can be scanned at a glance. They are worked out from the document's
// bureau (department) when it has one, else from words in its title. It is
// a reading aid, not a record: the bureau and title stay on the page.
package topic

import (
	"regexp"
	"strings"
)

// Topic is a subject tag.
type Topic struct {
	Key   string
	Label string
}

type rule struct {
	Topic
	re *regexp.Regexp
}

// Order matters: the first rule that matches wins, so narrower subjects
// (homelessness, public safety) come before broader ones (housing, budget).
var rules = []rule{
	{Topic{"homelessness", "Homelessness"}, regexp.MustCompile(`(?i)homeless|shelter|houseless|urban alchemy|camping|safe rest`)},
	{Topic{"safety", "Public safety"}, regexp.MustCompile(`(?i)police|\bfire\b|fire ?fighter|fire & rescue|fire and rescue|community safety|emergency (management|communications)|\b911\b|\bboec\b|public safety|\bcrimes?\b|\bguns?\b|firearm|violence|jail`)},
	{Topic{"housing", "Housing"}, regexp.MustCompile(`(?i)housing|tenant|renter|rental|landlord|affordable home|home ?ownership`)},
	{Topic{"transportation", "Transportation"}, regexp.MustCompile(`(?i)transportation|\bpbot\b|street|traffic|transit|\bbikes?\b|bicycle|pedestrian|sidewalk|parking|\broads?\b|bridge|vision zero|\btrimet\b`)},
	{Topic{"environment", "Environment"}, regexp.MustCompile(`(?i)sustainability|\bbps\b|environmental services|\bbes\b|water|sewer|storm ?water|climate|energy|fuel|\btrees?\b|urban forest|clean energy|\bpcef\b|recycl|garbage|waste|\brivers?\b|natural (area|hazard)|watershed|bull run`)},
	{Topic{"parks", "Parks"}, regexp.MustCompile(`(?i)\bparks?\b|recreation|community center|golf|\barts?\b|culture|library`)},
	{Topic{"land", "Land use"}, regexp.MustCompile(`(?i)permitting|development|zoning|\bzones?\b|comprehensive plan|land use|title 33|planning|moratorium|urban renewal|tax increment|\btif\b|prosper portland`)},
	{Topic{"business", "Business"}, regexp.MustCompile(`(?i)business|license|cannabis|economic|small business|workforce|labor standards`)},
	{Topic{"budget", "Budget"}, regexp.MustCompile(`(?i)budget|revenue|finance|grant|appropriat|\btax\b|taxes|\bfees?\b|\bbonds?\b|debt|audit|procure|contract|purchas|settlement|claim`)},
	{Topic{"health", "Health"}, regexp.MustCompile(`(?i)health|medicare|medical|addiction|overdose|behavioral|mental`)},
	{Topic{"community", "Community"}, regexp.MustCompile(`(?i)civic life|equity|human rights|neighborhood|community|disabilit|immigra|youth|senior|veteran|proclaim|proclamation|honor|recogni`)},
	{Topic{"governance", "Governance"}, regexp.MustCompile(`(?i)government|council|charter|election|ethics|auditor|attorney|human resources|technology|\bai\b|artificial intelligence|appoint|commission|committee|salary|\bcode\b|policy|administrat|lobby|legislative`)},
}

// For returns the topic key and label for a document, or empty strings
// when nothing matches. A bureau that matches nothing doesn't stop the
// title from being tried.
func For(department, title string) (key, label string) {
	for _, s := range []string{department, title} {
		s = strings.TrimSpace(s)
		if s == "" {
			continue
		}
		for _, r := range rules {
			if r.re.MatchString(s) {
				return r.Key, r.Label
			}
		}
	}
	return "", ""
}

// Label returns a topic key's label, or "" for an unknown key.
func Label(key string) string {
	for _, r := range rules {
		if r.Key == key {
			return r.Label
		}
	}
	return ""
}

// All lists every topic, in rule order.
func All() []Topic {
	out := make([]Topic, 0, len(rules))
	for _, r := range rules {
		out = append(out, r.Topic)
	}
	return out
}
