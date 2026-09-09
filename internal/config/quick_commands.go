package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

const quickCommandsFileName = "quick_commands.json"

type QuickCommand struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Command string `json:"command"`
}

func DefaultQuickCommands() []QuickCommand {
	return []QuickCommand{
		{ID: "1", Name: "ll", Command: "ls -la"},
		{ID: "2", Name: "pwd", Command: "pwd"},
		{ID: "3", Name: "df", Command: "df -h"},
		{ID: "4", Name: "top", Command: "top"},
		{ID: "5", Name: "clear", Command: "clear"},
	}
}

func (s *Store) QuickCommandsPath() string {
	return filepath.Join(filepath.Dir(s.path), quickCommandsFileName)
}

func (s *Store) LoadQuickCommands() ([]QuickCommand, error) {
	path := s.QuickCommandsPath()
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return DefaultQuickCommands(), nil
	}
	if err != nil {
		return nil, fmt.Errorf("read quick commands: %w", err)
	}
	var commands []QuickCommand
	if err := json.Unmarshal(data, &commands); err != nil {
		return nil, fmt.Errorf("decode quick commands: %w", err)
	}
	for i := range commands {
		commands[i].Name = strings.TrimSpace(commands[i].Name)
		commands[i].Command = strings.TrimSpace(commands[i].Command)
	}
	return commands, nil
}

func (s *Store) SaveQuickCommands(commands []QuickCommand) error {
	path := s.QuickCommandsPath()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return fmt.Errorf("create config directory: %w", err)
	}
	data, err := json.MarshalIndent(commands, "", "  ")
	if err != nil {
		return fmt.Errorf("encode quick commands: %w", err)
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), "quick_commands-*.tmp")
	if err != nil {
		return fmt.Errorf("create temporary quick commands config: %w", err)
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if err := tmp.Chmod(0o600); err != nil {
		tmp.Close()
		return fmt.Errorf("secure temporary config: %w", err)
	}
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return fmt.Errorf("write temporary config: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("close temporary config: %w", err)
	}
	if err := os.Rename(tmpName, path); err != nil {
		return fmt.Errorf("replace quick commands: %w", err)
	}
	return nil
}
