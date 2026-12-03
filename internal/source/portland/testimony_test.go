package portland

import (
	"strings"
	"testing"

	"github.com/mpKness/civic/internal/model"
	"github.com/mpKness/civic/internal/source"
)

func TestParseTestimonyPage(t *testing.T) {
	rec := model.SourceRecord{ID: 9, URL: "https://www.portland.gov/council/documents/ordinance/climate-and-health-standards-buildings-code/testimony"}
	res, err := ParseTestimony(rec, readFixture(t, "testimony-2026-377-page0.html"))
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Testimony) != 1 || res.Testimony[0].DocumentExternalID != "2026-377" {
		t.Fatalf("batches = %+v", res.Testimony)
	}
	items := res.Testimony[0].Items
	if len(items) != 25 {
		t.Fatalf("items = %d, want 25", len(items))
	}
	first := items[0]
	if first.SubmitterName != "Sunrise Reed" || first.Position != model.PositionSupport || first.PositionRaw != "Support" ||
		first.Channel != "written" || first.SourceRecordID != 9 || first.ExternalID == "" {
		t.Errorf("first = %+v", first)
	}
	if !strings.HasPrefix(first.Comment, "Dear Portland City Councilors,\nWe as students at Reed College") || strings.Contains(first.Comment, "Read more") {
		t.Errorf("comment = %q", first.Comment)
	}
	// Kind is not guessed from the name.
	if first.SubmitterKind != model.SubmitterUnknown {
		t.Errorf("kind = %q", first.SubmitterKind)
	}

	nw := items[1]
	if nw.SubmitterName != "NW Natural" || nw.Position != model.PositionOppose || !strings.Contains(nw.Comment, "Attachment: ") ||
		!strings.Contains(nw.Comment, "https://www.portland.gov/sheet/") {
		t.Errorf("attachment row = %+v", nw)
	}
	if items[2].Position != model.PositionUnstated || items[2].PositionRaw != "" {
		t.Errorf("blank position = %+v", items[2])
	}

	var next, details int
	for _, l := range res.Links {
		switch l.Kind {
		case source.KindTestimony:
			next++
			if l.URL != rec.URL+"?page=1" || !l.Follow {
				t.Errorf("next = %+v", l)
			}
		case KindTestimonyItem:
			details++
			if l.Follow {
				t.Error("detail pages must not be auto-followed")
			}
		}
	}
	if next != 1 || details == 0 {
		t.Errorf("next %d details %d", next, details)
	}
}

func TestParseEmptyTestimonyPage(t *testing.T) {
	res, err := ParseTestimony(model.SourceRecord{URL: "https://www.portland.gov/council/documents/ordinance/passed/192251/testimony"}, readFixture(t, "testimony-2026-312.html"))
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Testimony) != 1 || res.Testimony[0].DocumentExternalID != "2026-312" || len(res.Testimony[0].Items) != 0 {
		t.Errorf("result = %+v", res.Testimony)
	}
}

func TestNormalizePosition(t *testing.T) {
	for raw, want := range map[string]model.Position{"Support": model.PositionSupport, "Oppose": model.PositionOppose,
		"Support with changes": model.PositionSupportWithChanges, "": model.PositionUnstated, "Other": model.PositionOther} {
		if got := normalizePosition(raw); got != want {
			t.Errorf("%q -> %q, want %q", raw, got, want)
		}
	}
}
