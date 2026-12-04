package portland

import (
	"html"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"github.com/PuerkitoBio/goquery"

	"github.com/mpKness/civic/internal/model"
)

// parseHistoryRow parses one row of the "Document history" table.
//
// The row header holds the meeting date, agenda kind and body. The action
// cell starts with the disposition in <strong>, followed by <br>-separated
// lines: motions ("Motion to ...: Moved by X and seconded by Y. (Aye (n):
// ...; Nay (n): ...)"), divided-question votes ("Vote called on ...: (...)"),
// and procedural notes. A final-passage vote may instead be a nested list.
func parseHistoryRow(tr *goquery.Selection, recID model.ID) model.EventGraph {
	var eg model.EventGraph
	e := &eg.Event
	e.SourceRecordID = recID

	th := tr.Find("th").First()
	a := th.Find("a").First()
	e.OccurredOn = timeDate(th.Find("time").First())
	e.AgendaKind = text(th.Find("span.fw-normal").First())
	eg.BodyName = text(th.Find("span.badge").First())
	if href := attr(a, "href"); href != "" {
		abs := Absolute(href)
		if u, err := url.Parse(abs); err == nil {
			e.AgendaItemRef = u.Fragment
			u.Fragment = ""
			abs = u.String()
		}
		eg.Meeting = &model.Meeting{Date: e.OccurredOn, AgendaURL: abs, SourceRecordID: recID}
	} else if !e.OccurredOn.IsZero() {
		eg.Meeting = &model.Meeting{Date: e.OccurredOn, SourceRecordID: recID}
	}

	td := tr.Find("td").First()
	e.ActionRaw = text(td.Find("strong").First())
	e.Action, e.AmendedAction = normalizeAction(e.ActionRaw)

	// The structured vote list (final passage) is handled separately from
	// the free-text lines.
	list := td.Find("ul.list-unstyled").First()
	if list.Length() > 0 {
		rg := model.RollCallGraph{MotionIndex: -1}
		rg.RollCall.SourceRecordID = recID
		rg.RollCall.Result = resultFromAction(e.Action)
		list.Children().Filter("li").Each(func(_ int, li *goquery.Selection) {
			value, raw := voteValue(strings.TrimSuffix(strings.TrimSpace(groupHead.FindString(text(li.Find("strong").First()))), ":"))
			li.Find("ul li").Each(func(_ int, n *goquery.Selection) {
				if name := cleanName(text(n)); name != "" {
					rg.Votes = append(rg.Votes, model.Vote{NameRaw: name, Value: value, ValueRaw: raw, SourceRecordID: recID})
				}
			})
		})
		if len(rg.Votes) > 0 {
			eg.RollCalls = append(eg.RollCalls, rg)
		}
	}

	var notes []string
	for _, line := range actionLines(td) {
		switch {
		case motionLine.MatchString(line):
			m := motionLine.FindStringSubmatch(line)
			mo := model.Motion{
				TextRaw:         "Motion to " + m[1],
				Kind:            motionKind(m[1]),
				MoverNameRaw:    cleanName(m[2]),
				SeconderNameRaw: cleanName(m[3]),
				SourceRecordID:  recID,
			}
			if lm := amendLabel.FindStringSubmatch(m[1]); lm != nil {
				mo.AmendmentLabel = strings.TrimSpace(lm[1])
			}
			rest := m[4]
			eg.Motions = append(eg.Motions, mo)
			idx := len(eg.Motions) - 1
			if votes, after, ok := extractTally(rest, recID); ok {
				eg.RollCalls = append(eg.RollCalls, model.RollCallGraph{
					MotionIndex: idx,
					RollCall:    model.RollCall{Result: statedResult(after), SourceRecordID: recID},
					Votes:       votes,
				})
				rest = after
			}
			eg.Motions[idx].Result = statedResult(rest)
		case voteCalledLine.MatchString(line):
			m := voteCalledLine.FindStringSubmatch(line)
			rg := model.RollCallGraph{MotionIndex: len(eg.Motions) - 1}
			rg.RollCall.QuestionRaw = strings.TrimSpace(m[1])
			rg.RollCall.SourceRecordID = recID
			if votes, after, ok := extractTally(m[2], recID); ok {
				rg.Votes = votes
				rg.RollCall.Result = statedResult(after)
			}
			eg.RollCalls = append(eg.RollCalls, rg)
		case strings.HasPrefix(line, "(") && tallyGroup.MatchString(line):
			// A bare tally on its own line belongs to the latest motion.
			if votes, after, ok := extractTally(line, recID); ok {
				eg.RollCalls = append(eg.RollCalls, model.RollCallGraph{
					MotionIndex: len(eg.Motions) - 1,
					RollCall:    model.RollCall{Result: statedResult(after), SourceRecordID: recID},
					Votes:       votes,
				})
			}
		default:
			notes = append(notes, line)
		}
	}
	e.NotesRaw = strings.Join(notes, "\n")
	return eg
}

var (
	motionLine     = regexp.MustCompile(`^Motion to (.+?):\s*Moved by (.+?) and seconded by (.+?)\.\s*(.*)$`)
	voteCalledLine = regexp.MustCompile(`^Vote called on (.+?):\s*(\(.*)$`)
	amendLabel     = regexp.MustCompile(`(?i)as shown in (.+)$`)
	tallyGroup     = regexp.MustCompile(`(?i)\b(Aye|Yea|Yes|Nay|No|Absent|Abstain|Abstained|Recused|Excused)\s*\((\d+)\):`)
	groupHead      = regexp.MustCompile(`(?i)^[A-Za-z]+`)
	titlePrefix    = regexp.MustCompile(`^(?i)(Council President|Council Vice President|Councilor|Commissioner|Mayor)\s+`)
)

// actionLines returns the cell's free-text lines (after the disposition),
// split at <br>, excluding the structured vote list.
func actionLines(td *goquery.Selection) []string {
	c := td.Clone()
	c.Find("strong").First().Remove()
	c.Find("ul").Remove()
	c.Find(".visually-hidden").Remove()
	h, _ := c.Html()
	h = regexp.MustCompile(`(?i)<br\s*/?>`).ReplaceAllString(h, "\n")
	h = regexp.MustCompile(`<[^>]+>`).ReplaceAllString(h, "")
	var out []string
	for _, l := range strings.Split(html.UnescapeString(h), "\n") {
		if l = clean(l); l != "" {
			out = append(out, l)
		}
	}
	return out
}

// extractTally finds a parenthesized tally like "(Aye (6): A, B; Nay (6): C)"
// in s and returns the votes and the text after it.
func extractTally(s string, recID model.ID) ([]model.Vote, string, bool) {
	start := strings.Index(s, "(")
	if start < 0 || !tallyGroup.MatchString(s[start:]) {
		return nil, s, false
	}
	// Find the matching close paren (groups contain "(n)").
	depth, end := 0, -1
	for i := start; i < len(s); i++ {
		switch s[i] {
		case '(':
			depth++
		case ')':
			depth--
			if depth == 0 {
				end = i
			}
		}
		if end >= 0 {
			break
		}
	}
	if end < 0 {
		end = len(s) - 1
	}
	votes := parseTally(s[start+1 : end])
	return votes, strings.TrimSpace(s[end+1:]), len(votes) > 0
}

// parseTally parses "Aye (6): A, B; Nay (6): C, D".
func parseTally(s string) []model.Vote {
	var out []model.Vote
	locs := tallyGroup.FindAllStringSubmatchIndex(s, -1)
	for i, loc := range locs {
		raw := s[loc[2]:loc[3]]
		end := len(s)
		if i+1 < len(locs) {
			end = locs[i+1][0]
		}
		names := strings.Trim(strings.TrimSpace(s[loc[1]:end]), ";")
		value, valueRaw := voteValue(raw)
		for _, n := range strings.Split(names, ",") {
			if n = cleanName(n); n != "" {
				out = append(out, model.Vote{NameRaw: n, Value: value, ValueRaw: valueRaw})
			}
		}
	}
	return out
}

func voteValue(raw string) (model.VoteValue, string) {
	raw = strings.TrimSpace(raw)
	if i := strings.Index(raw, "("); i >= 0 {
		raw = strings.TrimSpace(raw[:i])
	}
	switch strings.ToLower(raw) {
	case "aye", "yea", "yes":
		return model.VoteYes, raw
	case "nay", "no":
		return model.VoteNo, raw
	case "absent":
		return model.VoteAbsent, raw
	case "abstain", "abstained":
		return model.VoteAbstain, raw
	case "recused":
		return model.VoteRecused, raw
	case "excused":
		return model.VoteExcused, raw
	}
	return model.VoteValue(strings.ToLower(raw)), raw
}

func cleanName(s string) string {
	s = clean(strings.TrimSuffix(clean(s), "."))
	return titlePrefix.ReplaceAllString(s, "")
}

// statedResult reads an explicit outcome sentence. It never infers.
func statedResult(s string) model.MotionResult {
	l := strings.ToLower(s)
	switch {
	case strings.Contains(l, "withdrawn"):
		return model.ResultWithdrawn
	case strings.Contains(l, "vote not called"), strings.Contains(l, "not voted"):
		return model.ResultNotCalled
	case strings.Contains(l, "failed"), strings.Contains(l, "did not pass"):
		return model.ResultFailed
	case strings.Contains(l, "motion passed"), strings.Contains(l, "motion carried"), strings.Contains(l, "motion adopted"):
		return model.ResultPassed
	}
	return model.ResultUnstated
}

func motionKind(text string) string {
	l := strings.ToLower(text)
	switch {
	case strings.HasPrefix(l, "amend"):
		return "amend"
	case strings.HasPrefix(l, "replace"), strings.HasPrefix(l, "substitute"):
		return "substitute"
	case strings.HasPrefix(l, "refer"):
		return "refer"
	case strings.HasPrefix(l, "adopt"), strings.HasPrefix(l, "pass"), strings.HasPrefix(l, "approve"), strings.HasPrefix(l, "accept"):
		return "adopt"
	case strings.HasPrefix(l, "continue"):
		return "continue"
	case strings.HasPrefix(l, "suspend"), strings.HasPrefix(l, "reconsider"), strings.HasPrefix(l, "table"):
		return "procedural"
	}
	return "other"
}

func normalizeAction(raw string) (model.EventAction, bool) {
	l := strings.ToLower(raw)
	amended := strings.Contains(l, "as amended")
	switch {
	case l == "":
		return model.ActionOther, false
	case strings.Contains(l, "second reading"):
		return model.ActionPassedToSecondReading, amended
	case strings.HasPrefix(l, "continued"), strings.HasPrefix(l, "rescheduled"):
		return model.ActionContinued, amended
	case strings.HasPrefix(l, "passed"):
		return model.ActionPassed, amended
	case strings.HasPrefix(l, "adopted"):
		return model.ActionAdopted, amended
	case strings.HasPrefix(l, "accepted"), strings.HasPrefix(l, "confirmed"), strings.HasPrefix(l, "approved"):
		return model.ActionAccepted, amended
	case strings.HasPrefix(l, "failed"), strings.HasPrefix(l, "not adopted"), strings.HasPrefix(l, "rejected"):
		return model.ActionFailed, amended
	case strings.HasPrefix(l, "referred"):
		return model.ActionReferred, amended
	case strings.HasPrefix(l, "withdrawn"), strings.HasPrefix(l, "item withdrawn"):
		return model.ActionWithdrawn, amended
	case strings.HasPrefix(l, "placed on file"):
		return model.ActionPlacedOnFile, amended
	case strings.HasPrefix(l, "amended"):
		return model.ActionAmended, true
	case strings.HasPrefix(l, "introduced"), strings.HasPrefix(l, "first reading"):
		return model.ActionIntroduced, amended
	}
	return model.ActionOther, amended
}

// resultFromAction gives a final-passage roll call the outcome the source
// states as the item's disposition.
func resultFromAction(a model.EventAction) model.MotionResult {
	switch a {
	case model.ActionPassed, model.ActionAdopted, model.ActionAccepted, model.ActionPassedToSecondReading:
		return model.ResultPassed
	case model.ActionFailed:
		return model.ResultFailed
	}
	return model.ResultUnstated
}

// TallyCounts returns the stated count for each vote group in a tally
// string, for validation ("Aye (6): ..." -> {"Aye": 6}).
func TallyCounts(s string) map[string]int {
	out := map[string]int{}
	for _, m := range tallyGroup.FindAllStringSubmatch(s, -1) {
		n, _ := strconv.Atoi(m[2])
		out[m[1]] += n
	}
	return out
}
