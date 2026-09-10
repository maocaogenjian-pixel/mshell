package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestStoreRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nested", "sessions.json")
	store := NewStore(path)
	want := []Session{{ID: "1", Name: "server", Folder: "production", Host: "example.com", Port: 22, Username: "root", AuthMethod: "password", Password: "saved-secret"}}
	if err := store.Save(want); err != nil {
		t.Fatal(err)
	}
	got, err := store.Load()
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0] != want[0] {
		t.Fatalf("got %#v, want %#v", got, want)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("mode = %o, want 600", info.Mode().Perm())
	}
}

func TestValidate(t *testing.T) {
	s := Session{Name: "local", Host: "127.0.0.1", Port: 22, Username: "me", AuthMethod: "key"}
	if err := Validate(s); err == nil {
		t.Fatal("expected missing key validation error")
	}
	s.PrivateKeyPath = "/tmp/key"
	if err := Validate(s); err != nil {
		t.Fatalf("unexpected validation error: %v", err)
	}
}
