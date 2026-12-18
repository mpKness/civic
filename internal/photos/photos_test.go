package photos

import "testing"

func TestHeadshot(t *testing.T) {
	page := []byte(`<html><body><header><img src="/themes/logo.png"></header><main>
<img loading="lazy" srcset="/sites/default/files/styles/1_1_160w/public/2025/Kanal.jpg?itok=A 1x, /sites/default/files/styles/1_1_320w/public/2025/Kanal.jpg?itok=B 2x" width="160" height="160" src="/sites/default/files/styles/1_1_160w/public/2025/Kanal.jpg?itok=A" alt="">
<img src="/sites/default/files/styles/2_1_600w/public/2026/Team.jpg">
</main></body></html>`)
	got, err := Headshot(page, "https://www.portland.gov/council/districts/2/sameer-kanal")
	if err != nil {
		t.Fatal(err)
	}
	if want := "https://www.portland.gov/sites/default/files/styles/1_1_320w/public/2025/Kanal.jpg?itok=B"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
	if _, err := Headshot([]byte(`<main><img src="/x/2_1_600w/a.jpg"></main>`), "https://example.org/"); err == nil {
		t.Error("expected no headshot")
	}
}
