package main

import (
	"bytes"
	"strings"
	"testing"

	"github.com/mpKness/civic/internal/auth"
)

func TestHashPasswordCommand(t *testing.T) {
	var out, errb bytes.Buffer
	if err := hashPassword(strings.NewReader("a long enough password\n"), &out, &errb); err != nil {
		t.Fatal(err)
	}
	h, err := auth.ParseHash(out.String())
	if err != nil {
		t.Fatal(err)
	}
	if !h.Verify("a long enough password") {
		t.Error("hash does not match the password")
	}
	if err := hashPassword(strings.NewReader("short\n"), &out, &errb); err == nil {
		t.Error("short password accepted")
	}
	if err := hashPassword(strings.NewReader(""), &out, &errb); err == nil {
		t.Error("empty stdin accepted")
	}
}

func TestAdminPassword(t *testing.T) {
	if h, w, err := adminPassword("", ""); h != nil || w != "" || err != nil {
		t.Errorf("unset: %v %q %v", h, w, err)
	}
	text, _ := auth.HashPassword("a long enough password")
	if h, w, err := adminPassword(text, ""); err != nil || w != "" || !h.Verify("a long enough password") {
		t.Errorf("hash: %v %q %v", h, w, err)
	}
	if _, _, err := adminPassword("pbkdf2-sha256:bad", ""); err == nil {
		t.Error("bad hash accepted")
	}
	if _, _, err := adminPassword(text, "pw"); err == nil {
		t.Error("both accepted")
	}
	if h, w, err := adminPassword("", "pw"); err != nil || !strings.Contains(w, "shorter") || !h.Verify("pw") {
		t.Errorf("plain short: %v %q %v", h, w, err)
	}
}
