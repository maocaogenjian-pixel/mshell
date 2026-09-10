package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestFolderStoreRoundTrip(t *testing.T) {
	store := NewStore(filepath.Join(t.TempDir(), "sessions.json"))
	if err := store.SaveFolders([]string{"生产环境", "测试环境", "生产环境", ""}); err != nil {
		t.Fatal(err)
	}
	folders, err := store.LoadFolders()
	if err != nil {
		t.Fatal(err)
	}
	if len(folders) != 2 || folders[0] != "测试环境" || folders[1] != "生产环境" {
		t.Fatalf("folders = %#v", folders)
	}
	info, err := os.Stat(store.FoldersPath())
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("mode = %o", info.Mode().Perm())
	}
}
