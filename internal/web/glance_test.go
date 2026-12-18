package web

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/mpKness/civic/internal/model"
)

func TestOutcomeOf(t *testing.T) {
	for action, want := range map[string]string{
		"passed": outcomePassed, "adopted": outcomePassed, "failed": outcomeFailed,
		"continued": outcomeDelayed, "passed_to_second_reading": outcomeAdvanced,
		"referred": outcomeReferred, "withdrawn": outcomeWithdrawn, "placed_on_file": outcomeHeard,
	} {
		if got, _ := outcomeOf(model.EventAction(action)); got != want {
			t.Errorf("outcomeOf(%q) = %q, want %q", action, got, want)
		}
	}
}

func TestWeekAPI(t *testing.T) {
	defer func(f func() time.Time) { now = f }(now)
	now = func() time.Time { return time.Date(2026, 11, 14, 20, 0, 0, 0, time.UTC) }
	h := New(testStore(t), Options{UI: testUI}).Handler()

	w := get(t, h, "GET", "/api/week")
	if w.Code != 200 {
		t.Fatalf("status %d: %s", w.Code, w.Body)
	}
	var wk weekJSON
	if err := json.Unmarshal(w.Body.Bytes(), &wk); err != nil {
		t.Fatal(err)
	}
	if wk.Since != "2026-11-09" || wk.Until != "2026-11-15" || wk.Previous != "2026-11-02" || wk.Following != "" {
		t.Errorf("range = %s..%s prev %s next %q", wk.Since, wk.Until, wk.Previous, wk.Following)
	}
	if len(wk.Decisions) != 1 || wk.Decisions[0].Document != "2026-1" || wk.Decisions[0].Outcome != outcomePassed {
		t.Fatalf("decisions = %+v", wk.Decisions)
	}
	if wk.Counts[outcomePassed] != 1 || wk.New != 1 {
		t.Errorf("counts = %v, new = %d", wk.Counts, wk.New)
	}
	if len(wk.Meetings) != 1 || wk.Meetings[0].Outcomes[outcomePassed] != 1 {
		t.Errorf("meetings = %+v", wk.Meetings)
	}

	// An earlier week has nothing; a bad start is refused.
	w = get(t, h, "GET", "/api/week?start=2026-10-05")
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"decisions":[]`) {
		t.Errorf("empty week: %d %s", w.Code, w.Body)
	}
	if w := get(t, h, "GET", "/api/week?start=soon"); w.Code != 400 {
		t.Errorf("bad start: %d", w.Code)
	}
}

func TestDocumentGlanceAPI(t *testing.T) {
	h := New(testStore(t), Options{UI: testUI}).Handler()
	var list documentListJSON
	if err := json.Unmarshal(get(t, h, "GET", "/api/documents").Body.Bytes(), &list); err != nil {
		t.Fatal(err)
	}
	d := list.Documents[0]
	// The main tally is the final passage roll call, not the amendment vote.
	if d.Tally == nil || d.Tally.Yes != 1 || d.Tally.No != 0 || d.FirstHeard != "2026-11-12" {
		t.Errorf("glance = %+v tally %+v", d.glanceFields, d.Tally)
	}
	// The amendment roll call was 1-1, so it counts as close.
	for q, want := range map[string]int{"view=close": 1, "view=emergency": 0, "topic=governance": 0, "topic=housing": 0} {
		var l documentListJSON
		if err := json.Unmarshal(get(t, h, "GET", "/api/documents?"+q).Body.Bytes(), &l); err != nil {
			t.Fatal(err)
		}
		if len(l.Documents) != want {
			t.Errorf("%s: %d documents, want %d", q, len(l.Documents), want)
		}
	}
	var doc documentJSON
	if err := json.Unmarshal(get(t, h, "GET", "/api/documents/2026-1").Body.Bytes(), &doc); err != nil {
		t.Fatal(err)
	}
	if doc.Tally == nil || doc.Tally.Yes != 1 || doc.Events[0].Outcome != outcomePassed {
		t.Errorf("document tally %+v outcome %q", doc.Tally, doc.Events[0].Outcome)
	}
}

func TestPhotoAPI(t *testing.T) {
	st := testStore(t)
	h := New(st, Options{UI: testUI}).Handler()
	if w := get(t, h, "GET", "/api/photos/pat-green"); w.Code != 404 {
		t.Fatalf("no photo yet: %d", w.Code)
	}
	ctx := context.Background()
	ms, err := st.Members(ctx)
	if err != nil {
		t.Fatal(err)
	}
	id := ms[0].Person.ID
	if err := st.SetPhotoPage(ctx, id, "https://example.test/pat", "City of Testville"); err != nil {
		t.Fatal(err)
	}
	if err := st.SavePhoto(ctx, id, "https://example.test/pat.jpg", "image/jpeg", []byte("\xff\xd8jpeg"), time.Unix(1000, 0)); err != nil {
		t.Fatal(err)
	}
	w := get(t, h, "GET", "/api/photos/pat-green")
	if w.Code != 200 || w.Header().Get("Content-Type") != "image/jpeg" || w.Body.String() != "\xff\xd8jpeg" {
		t.Fatalf("photo: %d %q", w.Code, w.Header().Get("Content-Type"))
	}
	var c councilorJSON
	if err := json.Unmarshal(get(t, h, "GET", "/api/councilors/pat-green").Body.Bytes(), &c); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(c.Photo, "/api/photos/pat-green") || c.PhotoCredit == nil || c.PhotoCredit.Credit != "City of Testville" {
		t.Errorf("councilor photo %q credit %+v", c.Photo, c.PhotoCredit)
	}
}
