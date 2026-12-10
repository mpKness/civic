package portland

import (
	"strings"
	"testing"

	"github.com/PuerkitoBio/goquery"

	"github.com/mpKness/civic/internal/model"
)

const refPage = `<article>
<p>Section 1. The Council finds:</p>
<p>In 2016, as part of the Comprehensive Plan (Ordinances 187832, 188177 and 188695), Council adopted Policy 6.48.</p>
<p>The Climate Emergency Declaration (Resolution No. 37494) declared an emergency. This builds on Report 2025-418.</p>
<p>Funds are in the FY 2026-2027 budget for the 2026-2029 agreement. This is document 2026-312 itself.</p>
<p>Amend Code Titles 33 and 24 and add Code Chapter 17.112, as described in Section 17.112.070.A.3.</p>
<p>See <a href="https://www.portland.gov/council/documents/ordinance/passed/192163">the tax ordinance</a>,
<a href="/council/documents/presentation/placed-file/2026-379">a briefing</a>,
<a href="https://efiles.portlandoregon.gov/record/13894324/">37168</a> and
<a href="https://efiles.portlandoregon.gov/record/999">Presentation</a>.</p>
<div class="field--name-field-documents-and-exhibits"><div class="field__item">Exhibit citing Ordinance 111111</div></div>
<div class="view"><h2>Document history</h2><p>Document number: 2026-312</p><p>Ordinance 222222</p></div>
</article>`

func TestExtractReferences(t *testing.T) {
	doc, err := goquery.NewDocumentFromReader(strings.NewReader(refPage))
	if err != nil {
		t.Fatal(err)
	}
	refs := extractReferences(doc.Find("article"), map[string]bool{"2026-312": true}, 9)
	got := map[string]string{}
	for _, r := range refs {
		got[r.Kind+" "+r.Value] = r.Context
		if r.SourceRecordID != 9 {
			t.Errorf("%s %s: source record %d", r.Kind, r.Value, r.SourceRecordID)
		}
	}
	want := []string{
		"ordinance 187832", "ordinance 188177", "ordinance 188695",
		"resolution 37494", "document 2025-418",
		"code title 33", "code title 24", "code chapter 17.112", "code section 17.112.070",
		"ordinance 192163", "document 2026-379", "resolution 37168",
	}
	for _, w := range want {
		if _, ok := got[w]; !ok {
			t.Errorf("missing %q", w)
		}
	}
	if len(got) != len(want) {
		t.Errorf("got %d references, want %d: %v", len(got), len(want), keys(got))
	}
	for _, bad := range []string{"document 2026-312", "document 2026-2029", "document 2026-2027", "ordinance 111111", "ordinance 222222", "code section 1"} {
		if _, ok := got[bad]; ok {
			t.Errorf("unexpected %q", bad)
		}
	}
	if c := got["ordinance 188177"]; !strings.HasPrefix(c, "In 2016, as part of") || !strings.HasSuffix(c, "Policy 6.48.") {
		t.Errorf("context = %q", c)
	}
	if c := got["resolution 37168"]; !strings.Contains(c, "efiles.portlandoregon.gov/record/13894324") {
		t.Errorf("archive context = %q", c)
	}
}

func keys(m map[string]string) []string {
	var out []string
	for k := range m {
		out = append(out, k)
	}
	return out
}

func TestDocumentReferences(t *testing.T) {
	g, _, err := ParseDocument(model.SourceRecord{ID: 1, URL: "https://www.portland.gov/x"}, readFixture(t, "document-2026-312.html"))
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]bool{}
	for _, r := range g.References {
		got[r.Kind+" "+r.Value] = true
	}
	for _, w := range []string{"resolution 37664", "code chapter 17.112", "code title 17", "code section 17.112.070"} {
		if !got[w] {
			t.Errorf("missing %q in %v", w, got)
		}
	}
	if got["document 2026-312"] {
		t.Error("document references itself")
	}
}
