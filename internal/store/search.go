package store

import (
	"context"
	"database/sql"
	"fmt"
	"math"
	"sort"
	"strings"
	"unicode"

	"github.com/mpKness/civic/internal/model"
)

// Full-text search. Documents are indexed in document_fts (see migration
// 0014) whenever they are saved. A visitor's words become an FTS5 query
// with ftsQuery; ListDocuments uses it for DocumentFilter.Query alongside
// exact number matches.

// Snippet markers around matched words. They are control characters, so
// they never occur in page text, and the browser turns them into
// highlights without parsing any HTML.
const (
	SnippetOpen  = "\x02"
	SnippetClose = "\x03"
)

// indexDocument replaces a document's row in the search index.
func indexDocument(ctx context.Context, tx *sql.Tx, g *model.DocumentGraph) error {
	d := &g.Document
	names := []string{d.ShortTitle, d.ExternalID}
	for _, x := range g.Identifiers {
		names = append(names, x.Value)
	}
	names = append(names, d.Department, d.IntroducedByText)
	if _, err := tx.ExecContext(ctx, `DELETE FROM document_fts WHERE rowid = ?`, d.ID); err != nil {
		return fmt.Errorf("search index: %w", err)
	}
	_, err := tx.ExecContext(ctx, `INSERT INTO document_fts(rowid, title, names, summary, body) VALUES (?, ?, ?, ?, ?)`,
		d.ID, d.Title, strings.Join(strings.Fields(strings.Join(names, " ")), " "), d.Summary, g.Text)
	if err != nil {
		return fmt.Errorf("search index: %w", err)
	}
	return nil
}

// ftsQuery turns what a visitor typed into an FTS5 query, or "" when it
// holds no words. Words must all appear (in any order); "quoted words"
// must appear together; OR between two words accepts either; a leading
// minus (-word) leaves out documents with that word. Punctuation inside a
// word ("2026-312", "SW 5th") makes it a phrase. There is no prefix
// matching: FTS5 stems a prefix too, so "housing*" would become "hous*"
// and match "household" and "housekeeping". (Titles still match part of a
// word through LIKE.) Nothing the visitor types reaches FTS5 as syntax: every term is
// quoted.
func ftsQuery(s string) string {
	type term struct {
		text string // quoted FTS5 string
		not  bool
		or   bool // joined to the previous term with OR
	}
	var terms []term
	phrase := func(raw string) string {
		var toks []string
		for _, t := range strings.FieldsFunc(raw, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) }) {
			toks = append(toks, t)
		}
		if len(toks) == 0 {
			return ""
		}
		return `"` + strings.Join(toks, " ") + `"`
	}
	or := false
	rest := s
	for {
		rest = strings.TrimLeftFunc(rest, unicode.IsSpace)
		if rest == "" {
			break
		}
		not := false
		if rest[0] == '-' {
			not, rest = true, rest[1:]
		}
		var raw string
		if strings.HasPrefix(rest, `"`) {
			end := strings.Index(rest[1:], `"`)
			if end < 0 {
				raw, rest = rest[1:], ""
			} else {
				raw, rest = rest[1:1+end], rest[2+end:]
			}
		} else {
			end := strings.IndexFunc(rest, unicode.IsSpace)
			if end < 0 {
				raw, rest = rest, ""
			} else {
				raw, rest = rest[:end], rest[end:]
			}
			if raw == "OR" {
				or = len(terms) > 0
				continue
			}
		}
		p := phrase(raw)
		if p == "" {
			continue
		}
		terms = append(terms, term{text: p, not: not, or: or && !not})
		or = false
	}
	var pos []string
	var neg []string
	for _, t := range terms {
		x := t.text
		switch {
		case t.not:
			neg = append(neg, x)
		case t.or && len(pos) > 0:
			pos[len(pos)-1] = "(" + strings.TrimSuffix(strings.TrimPrefix(pos[len(pos)-1], "("), ")") + " OR " + x + ")"
		default:
			pos = append(pos, x)
		}
	}
	if len(pos) == 0 {
		return ""
	}
	q := strings.Join(pos, " AND ")
	for _, n := range neg {
		q = "(" + q + ") NOT " + n
	}
	return q
}

// searchCond is a WHERE condition on document d matching what a visitor
// typed, unranked: full text, exact numbers or title substrings. "" when q
// is blank.
func searchCond(q string) (string, []any) {
	q = strings.TrimSpace(q)
	if q == "" {
		return "", nil
	}
	like := "%" + escapeLike(q) + "%"
	cond := `d.external_id = ? OR d.title LIKE ? ESCAPE '\' OR d.short_title LIKE ? ESCAPE '\'
		OR d.id IN (SELECT document_id FROM document_identifier WHERE value = ?)`
	args := []any{q, like, like, q}
	if fq := ftsQuery(q); fq != "" {
		cond += ` OR d.id IN (SELECT rowid FROM document_fts WHERE document_fts MATCH ?)`
		args = append(args, fq)
	}
	return "(" + cond + ")", args
}

// Search columns weights for bm25: title, names, summary, body.
const bm25Weights = "10.0, 6.0, 3.0, 1.0"

// RelatedDocument is a document connected to search results without
// matching the search itself.
type RelatedDocument struct {
	DocumentSummary
	// Reasons says how it is connected, e.g. "Cited by 2026-312", most
	// telling first.
	Reasons []string
	score   float64
}

// IssueHit is an approved Issue that holds documents matching a search.
type IssueHit struct {
	ID      model.ID
	Slug    string
	Title   string
	Summary string
	Matches int // member documents that match
	Members int // approved member documents
}

// relatedFrom is how many top results are followed for related documents.
const relatedFrom = 100

// SearchRelated returns documents connected to f's results (by approved
// links, by citations in either direction, or by sharing an approved Issue)
// that do not match f themselves, best connected first, and the approved
// Issues holding matching documents. Suggested links and Issues are not
// used: the public sees approved ones only. f.Query must be set.
func (s *Store) SearchRelated(ctx context.Context, f DocumentFilter, limit int) ([]RelatedDocument, []IssueHit, error) {
	if strings.TrimSpace(f.Query) == "" {
		return nil, nil, nil
	}
	f.Limit, f.Offset, f.Sort = 1<<30, 0, SortRelevance
	all, _, err := s.ListDocuments(ctx, f)
	if err != nil {
		return nil, nil, err
	}
	if len(all) == 0 {
		return nil, nil, nil
	}
	matched := make(map[model.ID]bool, len(all))
	for _, d := range all {
		matched[d.ID] = true
	}
	top := all[:min(len(all), relatedFrom)]
	number := map[model.ID]string{}
	rank := map[model.ID]int{}
	ids := make([]any, 0, len(top))
	for i, d := range top {
		number[d.ID] = d.ExternalID
		rank[d.ID] = i
		ids = append(ids, d.ID)
	}
	in := "(" + strings.TrimSuffix(strings.Repeat("?,", len(ids)), ",") + ")"

	cand := map[model.ID]*RelatedDocument{}
	type reason struct {
		text   string
		weight float64
	}
	reasons := map[model.ID][]reason{}
	add := func(id, via model.ID, text string, weight float64) {
		if matched[id] || id == 0 {
			return
		}
		if cand[id] == nil {
			cand[id] = &RelatedDocument{}
		}
		// Connections to better results count a little more.
		cand[id].score += weight * (1 + 1/float64(1+rank[via]))
		reasons[id] = append(reasons[id], reason{text, weight})
	}

	// Approved links, both directions.
	linkPhrase := map[string][2]string{
		"amends": {"Amends", "Amended by"}, "replaces": {"Replaces", "Replaced by"}, "repeals": {"Repeals", "Repealed by"},
		"cites": {"Cites", "Cited by"}, "related": {"Related to", "Related to"}, "companion": {"Companion to", "Companion to"},
	}
	err = s.each(ctx, `SELECT from_document_id, to_document_id, kind FROM document_link
		WHERE status = 'approved' AND to_document_id IS NOT NULL
		  AND (from_document_id IN `+in+` OR to_document_id IN `+in+`)`, append(append([]any{}, ids...), ids...), func(r *sql.Rows) error {
		var from, to model.ID
		var kind string
		if err := r.Scan(&from, &to, &kind); err != nil {
			return err
		}
		p, ok := linkPhrase[kind]
		if !ok {
			p = [2]string{"Linked to", "Linked to"}
		}
		if _, ok := number[from]; ok {
			// A result links to `to`: `to` is <reverse> the result.
			add(to, from, p[1]+" "+number[from], 3)
		}
		if _, ok := number[to]; ok {
			add(from, to, p[0]+" "+number[to], 3)
		}
		return nil
	})
	if err != nil {
		return nil, nil, err
	}

	// Citations in the page text, both directions, leaving out boilerplate
	// cited by many documents (Portland's impact statement rule).
	var total int
	if err := s.db.QueryRowContext(ctx, `SELECT count(*) FROM document`).Scan(&total); err != nil {
		return nil, nil, err
	}
	boiler := max(10, int(math.Ceil(0.05*float64(total))))
	const refKinds = `r.kind IN ('ordinance', 'resolution', 'document')`
	notBoiler := `(SELECT count(DISTINCT r2.document_id) FROM document_reference r2 WHERE r2.kind = r.kind AND r2.value = r.value) < ?`
	scan := func(q string, args []any, cites bool) error {
		return s.each(ctx, q, args, func(r *sql.Rows) error {
			var result, other model.ID
			if err := r.Scan(&result, &other); err != nil {
				return err
			}
			if cites {
				add(other, result, "Cited by "+number[result], 2)
			} else {
				add(other, result, "Cites "+number[result], 2)
			}
			return nil
		})
	}
	// Results citing other documents.
	err = scan(`SELECT DISTINCT r.document_id, i.document_id FROM document_reference r
		JOIN document_identifier i ON i.value = r.value AND i.document_id <> r.document_id
		WHERE r.document_id IN `+in+` AND `+refKinds+` AND `+notBoiler, append(append([]any{}, ids...), boiler), true)
	if err != nil {
		return nil, nil, err
	}
	// Other documents citing results.
	err = scan(`SELECT DISTINCT i.document_id, r.document_id FROM document_reference r
		JOIN document_identifier i ON i.value = r.value AND i.document_id <> r.document_id
		WHERE i.document_id IN `+in+` AND `+refKinds+` AND `+notBoiler, append(append([]any{}, ids...), boiler), false)
	if err != nil {
		return nil, nil, err
	}

	// Approved Issues holding matching documents (any match, not just the
	// top ones), and their other approved members.
	issues := map[model.ID]*IssueHit{}
	var order []model.ID
	err = s.each(ctx, `SELECT i.id, i.slug, i.title, i.summary, m.document_id FROM issue i
		JOIN issue_document m ON m.issue_id = i.id AND m.status = 'approved'
		WHERE i.status = 'approved' ORDER BY i.id`, nil, func(r *sql.Rows) error {
		var id, doc model.ID
		var slug, title, summary string
		if err := r.Scan(&id, &slug, &title, &summary, &doc); err != nil {
			return err
		}
		h := issues[id]
		if h == nil {
			h = &IssueHit{ID: id, Slug: slug, Title: title, Summary: summary}
			issues[id] = h
			order = append(order, id)
		}
		h.Members++
		if matched[doc] {
			h.Matches++
		}
		return nil
	})
	if err != nil {
		return nil, nil, err
	}
	var hits []IssueHit
	for _, id := range order {
		if h := issues[id]; h.Matches > 0 {
			hits = append(hits, *h)
		}
	}
	sort.SliceStable(hits, func(i, j int) bool { return hits[i].Matches > hits[j].Matches })
	if len(hits) > 0 {
		hitIDs := make([]any, 0, len(hits))
		title := map[model.ID]string{}
		for _, h := range hits {
			hitIDs = append(hitIDs, h.ID)
			title[h.ID] = h.Title
		}
		err = s.each(ctx, `SELECT issue_id, document_id FROM issue_document WHERE status = 'approved' AND issue_id IN (`+
			strings.TrimSuffix(strings.Repeat("?,", len(hitIDs)), ",")+`)`, hitIDs, func(r *sql.Rows) error {
			var issue, doc model.ID
			if err := r.Scan(&issue, &doc); err != nil {
				return err
			}
			if cand[doc] == nil && !matched[doc] {
				cand[doc] = &RelatedDocument{}
			}
			if !matched[doc] {
				cand[doc].score += 2.5
				reasons[doc] = append(reasons[doc], reason{"In the Issue “" + title[issue] + "”", 2.5})
			}
			return nil
		})
		if err != nil {
			return nil, nil, err
		}
	}

	if len(cand) == 0 {
		return nil, hits, nil
	}
	candIDs := make([]model.ID, 0, len(cand))
	for id := range cand {
		candIDs = append(candIDs, id)
	}
	// Load summaries, keeping the caller's government scope.
	docs, _, err := s.ListDocuments(ctx, DocumentFilter{IDs: candIDs, JurisdictionID: f.JurisdictionID, Limit: 1 << 30})
	if err != nil {
		return nil, nil, err
	}
	out := make([]RelatedDocument, 0, len(docs))
	for _, d := range docs {
		c := cand[d.ID]
		rs := reasons[d.ID]
		sort.SliceStable(rs, func(i, j int) bool { return rs[i].weight > rs[j].weight })
		seen := map[string]bool{}
		var texts []string
		for _, x := range rs {
			if !seen[x.text] {
				seen[x.text] = true
				texts = append(texts, x.text)
			}
		}
		out = append(out, RelatedDocument{DocumentSummary: d, Reasons: texts, score: c.score})
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].score != out[j].score {
			return out[i].score > out[j].score
		}
		return out[i].LastActivity.String() > out[j].LastActivity.String()
	})
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out, hits, nil
}
