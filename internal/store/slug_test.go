package store

import "testing"

func TestSlug(t *testing.T) {
	for in, want := range map[string]string{
		"Tiffany Koyama Lane":  "tiffany-koyama-lane",
		"Elana Pirtle-Guiney":  "elana-pirtle-guiney",
		"Juan Carlos González": "juan-carlos-gonzalez",
		"  Peña, José ":        "pena-jose",
	} {
		if got := Slug(in); got != want {
			t.Errorf("Slug(%q) = %q, want %q", in, got, want)
		}
	}
}
