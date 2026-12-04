package main

import (
	"bytes"
	"context"
	"os"
	"strings"
	"sync"
	"testing"
	"time"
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

func TestServeStartsAndStops(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	var out lockedBuffer
	var errb bytes.Buffer
	done := make(chan error, 1)
	go func() {
		done <- run(ctx, []string{"--data", t.TempDir(), "serve", "--addr", "127.0.0.1:0"}, &out, &errb)
	}()
	// The server prints its address once listening; then cancel and expect a clean shutdown.
	for i := 0; i < 100 && !strings.Contains(out.String(), "civic UI on http://127.0.0.1:"); i++ {
		time.Sleep(10 * time.Millisecond)
	}
	cancel()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "civic UI on http://127.0.0.1:") {
		t.Errorf("out = %q", out.String())
	}
	if err := run(context.Background(), []string{"--data", t.TempDir(), "serve", "extra"}, &errb, &errb); err == nil {
		t.Error("serve accepted a positional argument")
	}
}

// lockedBuffer is a bytes.Buffer safe for one writer and one reader.
type lockedBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (l *lockedBuffer) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

func (l *lockedBuffer) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.String()
}
