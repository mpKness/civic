package model

import "testing"

func TestDate(t *testing.T) {
	d, err := ParseDate("2026-09-24")
	if err != nil {
		t.Fatal(err)
	}
	if d.String() != "2026-09-24" || d.IsZero() {
		t.Errorf("got %v", d)
	}
	if !d.Before(Date{2026, 10, 1}) || (Date{2026, 10, 1}).Before(d) {
		t.Error("Before is wrong")
	}
	if (Date{}).String() != "" {
		t.Error("zero date should format empty")
	}
	if _, err := ParseDate("Sept 24"); err == nil {
		t.Error("want error")
	}
}
