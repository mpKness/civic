package privacy

import (
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"regexp"
	"strings"

	"github.com/mpKness/civic/internal/model"
)

// Classification is what the classifier decided about one submitter name.
type Classification struct {
	Kind         model.SubmitterKind
	Organization string // for organizations, the name to show; for individuals, the group they named, if any
	By           string // "override" or "rule"
	Rule         string // which rule matched, for review
}

// Override is one manual correction, matched on the exact name as written
// (case and spacing are ignored). Instead of Name, an override may give
// SHA256, the hex SHA-256 of the name lowercased with spaces collapsed, so
// that a correction about a private person can be shared (as the built-in
// list is) without publishing their name.
type Override struct {
	Name         string `json:"name,omitempty"`
	SHA256       string `json:"sha256,omitempty"`
	Kind         string `json:"kind"`                   // individual, organization or official
	Organization string `json:"organization,omitempty"` // shown in place of a withheld individual's name; for an organization, its display name
	Note         string `json:"note,omitempty"`
}

// Classifier sorts testimony names into organizations and individuals.
//
// The rules are deliberately cautious: a name is only treated as an
// organization when it carries a clear marker (Inc, Association, Council,
// an acronym, ...). Everything else is an individual, whose name is
// withheld. "Person, Organization" entries become an individual with that
// organization, so only the organization is shown. Overrides win over rules.
type Classifier struct {
	overrides map[string]Override
}

//go:embed overrides.json
var defaultOverrides []byte

// NewClassifier returns a classifier with the built-in overrides plus any in
// extraFile (ignored if empty or missing).
func NewClassifier(extraFile string) (*Classifier, error) {
	c := &Classifier{overrides: map[string]Override{}}
	if err := c.load(defaultOverrides, "built-in overrides"); err != nil {
		return nil, err
	}
	if extraFile != "" {
		b, err := os.ReadFile(extraFile)
		switch {
		case os.IsNotExist(err):
		case err != nil:
			return nil, err
		default:
			if err := c.load(b, extraFile); err != nil {
				return nil, err
			}
		}
	}
	return c, nil
}

func (c *Classifier) load(b []byte, src string) error {
	var list []Override
	if err := json.Unmarshal(b, &list); err != nil {
		return fmt.Errorf("%s: %w", src, err)
	}
	for _, o := range list {
		switch model.SubmitterKind(o.Kind) {
		case model.SubmitterIndividual, model.SubmitterOrganization, model.SubmitterOfficial:
		default:
			return fmt.Errorf("%s: %q: kind must be individual, organization or official, not %q", src, o.Name, o.Kind)
		}
		switch {
		case o.Name != "":
			c.overrides[key(o.Name)] = o
		case len(o.SHA256) == 64:
			c.overrides["sha256:"+strings.ToLower(o.SHA256)] = o
		default:
			return fmt.Errorf("%s: an override needs a name or a 64-character sha256", src)
		}
	}
	return nil
}

// Overrides returns how many overrides are loaded.
func (c *Classifier) Overrides() int { return len(c.overrides) }

func key(name string) string { return strings.ToLower(clean(name)) }

// NameHash returns the value an override's sha256 field must hold to match name.
func NameHash(name string) string {
	sum := sha256.Sum256([]byte(key(name)))
	return hex.EncodeToString(sum[:])
}

func (c *Classifier) override(name string) (Override, bool) {
	if o, ok := c.overrides[key(name)]; ok {
		return o, true
	}
	o, ok := c.overrides["sha256:"+NameHash(name)]
	return o, ok
}

var spaces = regexp.MustCompile(`\s+`)

func clean(s string) string { return strings.TrimSpace(spaces.ReplaceAllString(s, " ")) }

// Apply fills in SubmitterKind and Organization for testimony whose source
// did not say what kind of submitter it was. It never changes SubmitterName.
func (c *Classifier) Apply(t *model.Testimony) Classification {
	if _, ok := c.override(t.SubmitterName); t.SubmitterKind != model.SubmitterUnknown && !ok {
		return Classification{Kind: t.SubmitterKind, Organization: t.Organization, By: "source"}
	}
	cl := c.Classify(t.SubmitterName)
	if t.Organization != "" && cl.Organization == "" {
		cl.Organization = t.Organization
	}
	t.SubmitterKind, t.Organization = cl.Kind, cl.Organization
	return cl
}

// Classify decides what a submitter name is.
func (c *Classifier) Classify(name string) Classification {
	name = clean(name)
	if o, ok := c.override(name); ok {
		org := o.Organization
		if org == "" && model.SubmitterKind(o.Kind) == model.SubmitterOrganization {
			org = name
		}
		return Classification{Kind: model.SubmitterKind(o.Kind), Organization: org, By: "override", Rule: o.Note}
	}
	if name == "" || anonymous.MatchString(name) {
		return Classification{Kind: model.SubmitterIndividual, By: "rule", Rule: "anonymous"}
	}

	// Several parts ("Person, Organization", "Org / Person", "Person - Org
	// (role)"): if any part is shaped like a person's name, the submitter is
	// treated as an individual and only the other parts are shown.
	if parts := segments(name); len(parts) > 1 {
		var person bool
		var rest []string
		for _, p := range parts {
			switch {
			case credential.MatchString(p):
			case looksLikePerson(p):
				person = true
			default:
				rest = append(rest, p)
			}
		}
		if person {
			return Classification{Kind: model.SubmitterIndividual, Organization: strings.Join(rest, ", "), By: "rule", Rule: "person with organization"}
		}
		if len(rest) == 1 && looksLikePerson(rest[0]) {
			return Classification{Kind: model.SubmitterIndividual, By: "rule", Rule: "person with credential"}
		}
	}
	if isOrg(name) {
		return Classification{Kind: model.SubmitterOrganization, Organization: name, By: "rule", Rule: "organization marker"}
	}
	return Classification{Kind: model.SubmitterIndividual, By: "rule", Rule: "default"}
}

var anonymous = regexp.MustCompile(`(?i)^(anonymous|anon|name withheld|withheld|n/?a|none|-+)$`)

// Words that, as whole words, mark an organization.
var orgWords = regexp.MustCompile(`(?i)\b(` + strings.Join([]string{
	`inc`, `incorporated`, `llc`, `l\.l\.c`, `llp`, `pllc`, `pc`, `ltd`, `corp`, `corporation`, `company`, `co`,
	`association`, `assn`, `assoc`, `coalition`, `alliance`, `council`, `union`, `society`, `center`, `centre`,
	`foundation`, `network`, `club`, `group`, `committee`, `trust`, `partners`, `partnership`, `institute`,
	`university`, `college`, `school`, `schools`, `academy`, `district`, `church`, `congregation`, `fund`,
	`federation`, `league`, `chamber`, `board`, `agency`, `department`, `bureau`, `authority`, `commission`,
	`county`, `realtors`, `neighborhood`, `neighbors`, `collective`, `cooperative`, `co-op`, `coop`,
	`project`, `initiative`, `campaign`, `movement`, `trades`, `hospital`, `health`, `services`, `clinic`,
	`ministries`, `church`, `temple`, `synagogue`, `mosque`, `tribe`, `tribes`, `nation`, `local \d+`,
	`advocates`, `alliance`, `organization`, `organisation`, `team`, `enterprises`, `industries`,
	`properties`, `development`, `developers`, `management`, `consulting`, `consultants`, `architects`,
	`builders`, `construction`, `collaborative`, `physicians`, `nurses`, `teachers`, `workers`, `tenants`, `shop`, `salon`, `training`, `acupuncture`, `wellness`, `farm`, `farms`, `insurance`, `assurance`, `habitats`, `concern`, `companies`, `group`, `associates`, `firm`, `ventures`, `holdings`, `capital`, `bank`, `credit union`, `systems`,
	`solutions`, `labs`, `studio`, `studios`, `media`, `press`, `news`, `magazine`, `coalition`,
	`housing`, `homes`, `realty`, `restaurant`, `cafe`, `brewing`, `brewery`,
	`port of`, `city of`, `state of`, `friends of`,
}, "|") + `)\b\.?`)

// An all-caps token of 3+ letters (ACLU, XRPDX) or a token mixing letters
// and digits (350PDX) usually names a group.
var acronym = regexp.MustCompile(`\b([A-Z]{3,}[A-Z0-9]*|\d+[A-Z]{2,}[A-Z0-9]*)\b`)

// Organization words that are also common surnames. A name shaped like
// "Ellen Church" is treated as a person; the safe mistake is to withhold.
var surnameWords = map[string]bool{
	"church": true, "temple": true, "bank": true, "board": true, "union": true, "nation": true,
	"trust": true, "center": true, "chamber": true, "press": true,
	"market": true, "fund": true, "league": true, "district": true, "co": true, "team": true,
}

var allCaps = regexp.MustCompile(`^[A-Z .,'’\-]+$`)

func isOrg(s string) bool {
	matches := orgWords.FindAllString(s, -1)
	words := strings.Fields(s)
	if len(matches) > 0 && len(words) >= 2 && len(words) <= 3 && !acronym.MatchString(s) {
		allSurnames := true
		for _, m := range matches {
			if !surnameWords[strings.ToLower(strings.TrimSuffix(m, "."))] {
				allSurnames = false
			}
		}
		if allSurnames {
			return false
		}
	}
	if len(matches) > 0 {
		return true
	}
	// A name typed in capitals ("JANE DOE") is not an acronym.
	return acronym.MatchString(s) && !allCaps.MatchString(s)
}

// Lowercase words are accepted too ("jane doe"): treating a lowercase
// descriptor like "small business owner" as a person only hides it.
var personToken = regexp.MustCompile(`^(?:[\p{L}][\p{L}'’\-]*\.?|\p{Lu}\.)$`)

// looksLikePerson reports whether s is shaped like one or more personal
// names: capitalized words, no organization markers, no digits.
func looksLikePerson(s string) bool {
	if isOrg(s) || strings.ContainsAny(s, "0123456789@/®™") {
		return false
	}
	for _, part := range splitList(s) {
		words := strings.Fields(part)
		if len(words) < 2 || len(words) > 5 {
			return false
		}
		for _, w := range words {
			if !personToken.MatchString(w) && !credential.MatchString(w) {
				return false
			}
		}
	}
	return true
}

// splitList splits "A, B and C" into names.
func splitList(s string) []string {
	s = regexp.MustCompile(`(?i)\s+(and|&)\s+`).ReplaceAllString(s, ",")
	var out []string
	for _, p := range strings.Split(s, ",") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

// segments splits a name on commas, slashes, pipes, spaced dashes and
// parentheses. Hyphenated names ("Haworth-Kaufka") are not split.
var segmentSep = regexp.MustCompile(`\s*[,/|()]\s*|\s+[-–—]\s*|\s*[–—]\s+|-\s+|\s+on behalf of\s+|\s+representing\s+`)

// corpSuffix is a part that only completes the previous one ("Acme, Inc.").
var corpSuffix = regexp.MustCompile(`(?i)^(inc|incorporated|llc|l\.l\.c|ltd|corp|co|pc|llp|pllc)\.?$`)

func segments(name string) []string {
	var out []string
	for _, p := range segmentSep.Split(name, -1) {
		p = strings.TrimSpace(p)
		switch {
		case p == "":
		case corpSuffix.MatchString(p) && len(out) > 0:
			out[len(out)-1] += ", " + p
		default:
			out = append(out, p)
		}
	}
	return out
}

// Professional credentials and name suffixes that follow a name after a comma.
var credential = regexp.MustCompile(`(?i)^(jr|sr|ii|iii|iv|md|m\.d|phd|ph\.d|rn|bsn|msn|dnp|np|pa-c|lcsw|lpc|lmft|msw|mph|mba|ma|ms|med|edd|jd|esq|cpa|pe|aia|aicp|dds|dmd|do)\.?$`)
