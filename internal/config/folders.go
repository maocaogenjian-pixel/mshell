package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

const foldersFileName = "folders.json"

func (s *Store) FoldersPath() string {
	return filepath.Join(filepath.Dir(s.path), foldersFileName)
}

func (s *Store) LoadFolders() ([]string, error) {
	data, err := os.ReadFile(s.FoldersPath())
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read folders: %w", err)
	}
	var folders []string
	if err := json.Unmarshal(data, &folders); err != nil {
		return nil, fmt.Errorf("decode folders: %w", err)
	}
	return normalizeFolders(folders), nil
}

func (s *Store) SaveFolders(folders []string) error {
	path := s.FoldersPath()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return fmt.Errorf("create config directory: %w", err)
	}
	data, err := json.MarshalIndent(normalizeFolders(folders), "", "  ")
	if err != nil {
		return fmt.Errorf("encode folders: %w", err)
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), "folders-*.tmp")
	if err != nil {
		return fmt.Errorf("create temporary folders config: %w", err)
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if err := tmp.Chmod(0o600); err != nil {
		tmp.Close()
		return fmt.Errorf("secure temporary folders config: %w", err)
	}
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return fmt.Errorf("write folders config: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("close folders config: %w", err)
	}
	if err := os.Rename(tmpName, path); err != nil {
		return fmt.Errorf("replace folders: %w", err)
	}
	return nil
}

func normalizeFolders(folders []string) []string {
	seen := make(map[string]bool)
	result := make([]string, 0, len(folders))
	for _, folder := range folders {
		folder = strings.TrimSpace(folder)
		if folder == "" || folder == "未分组" || seen[folder] {
			continue
		}
		seen[folder] = true
		result = append(result, folder)
	}
	sort.Strings(result)
	return result
}
