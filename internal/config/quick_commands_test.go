package config

import (
	"path/filepath"
	"testing"
)

func TestQuickCommandsRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sessions.json")
	store := NewStore(path)

	// Default when file does not exist
	defaults, err := store.LoadQuickCommands()
	if err != nil {
		t.Fatalf("load default quick commands: %v", err)
	}
	if len(defaults) == 0 {
		t.Fatal("expected default quick commands, got none")
	}

	// Save custom
	custom := []QuickCommand{
		{ID: "c1", Name: "custom", Command: "echo hello"},
	}
	if err := store.SaveQuickCommands(custom); err != nil {
		t.Fatalf("save quick commands: %v", err)
	}

	loaded, err := store.LoadQuickCommands()
	if err != nil {
		t.Fatalf("load saved quick commands: %v", err)
	}
	if len(loaded) != 1 || loaded[0].Command != "echo hello" {
		t.Fatalf("unexpected loaded quick commands: %#v", loaded)
	}
}
