package config

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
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
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(raw, []byte("saved-secret")) {
		t.Fatal("sessions file contains a plaintext password")
	}
	var stored []Session
	if err := json.Unmarshal(raw, &stored); err != nil {
		t.Fatal(err)
	}
	if len(stored) != 1 || !strings.HasPrefix(stored[0].Password, passwordCipherPrefix) {
		t.Fatalf("stored password is not encrypted: %#v", stored)
	}
	keyInfo, err := os.Stat(store.EncryptionKeyPath())
	if err != nil {
		t.Fatal(err)
	}
	if keyInfo.Mode().Perm() != 0o600 {
		t.Fatalf("key mode = %o, want 600", keyInfo.Mode().Perm())
	}
}

func TestStoreMigratesPlaintextPassword(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sessions.json")
	store := NewStore(path)
	plain := []byte(`[{"id":"1","name":"server","host":"example.com","port":22,"username":"root","auth_method":"password","password":"legacy-secret"}]`)
	if err := os.WriteFile(path, plain, 0o600); err != nil {
		t.Fatal(err)
	}
	sessions, err := store.Load()
	if err != nil {
		t.Fatal(err)
	}
	if len(sessions) != 1 || sessions[0].Password != "legacy-secret" {
		t.Fatalf("loaded sessions = %#v", sessions)
	}
	migrated, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(migrated, []byte("legacy-secret")) || !bytes.Contains(migrated, []byte(passwordCipherPrefix)) {
		t.Fatal("plaintext password was not migrated to encrypted storage")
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
