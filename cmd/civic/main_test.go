package main

import (
	"bytes"
	"context"
	"os"
	"strings"
	"testing"
)

func TestShowMissing(t *testing.T) {
	var out, errb bytes.Buffer
	err := run(context.Background(), []string{"--data", t.TempDir(), "show", "2026-999"}, &out, &errb)
	if err == nil || !strings.Contains(err.Error(), "civic fetch") {
		t.Fatalf("err = %v", err)
	}
}

func TestUsage(t *testing.T) {
	var out, errb bytes.Buffer
	if err := run(context.Background(), []string{"--data", t.TempDir(), "bogus"}, &out, &errb); err == nil {
		t.Fatal("want error for unknown command")
	}
	if !strings.Contains(errb.String(), "crawl --since YYYY-MM-DD") {
		t.Errorf("usage not printed: %s", errb.String())
	}
	if err := run(context.Background(), []string{"--interval", "100ms", "--data", t.TempDir(), "show", "x"}, &out, &errb); err == nil {
		t.Error("sub-second interval accepted")
	}
}

func TestReparseEmpty(t *testing.T) {
	var out, errb bytes.Buffer
	if err := run(context.Background(), []string{"--data", t.TempDir(), "reparse"}, &out, &errb); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "reparsed: 0 documents") {
		t.Errorf("out = %s", out.String())
	}
}

func TestHelpNeedsNoDatabase(t *testing.T) {
	var out, errb bytes.Buffer
	dir := t.TempDir() + "/never-created"
	if err := run(context.Background(), []string{"--data", dir, "help"}, &out, &errb); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Error("help created the data directory")
	}
}
