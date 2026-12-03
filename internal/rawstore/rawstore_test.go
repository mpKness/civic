package rawstore

import (
	"os"
	"testing"
)

func TestPutGet(t *testing.T) {
	s, err := New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	sum, err := s.Put([]byte("hello"))
	if err != nil {
		t.Fatal(err)
	}
	if sum != "2cf24dba5fb0a30e26e83b2ac5b9e29e1b161e5c1fa7425e73043362938b9824" {
		t.Errorf("sum = %s", sum)
	}
	if again, _ := s.Put([]byte("hello")); again != sum {
		t.Error("second put changed hash")
	}
	got, err := s.Get(sum)
	if err != nil || string(got) != "hello" {
		t.Fatalf("get = %q, %v", got, err)
	}
	if _, err := s.Get(Sum([]byte("nope"))); err != ErrMissing {
		t.Errorf("want ErrMissing, got %v", err)
	}
	os.WriteFile(s.Path(sum), []byte("tampered"), 0o644)
	if _, err := s.Get(sum); err == nil {
		t.Error("corruption not detected")
	}
}
