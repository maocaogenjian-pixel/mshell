package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

const configFileName = "sessions.json"

type Session struct {
	ID                 string `json:"id"`
	Name               string `json:"name"`
	Folder             string `json:"folder,omitempty"`
	Host               string `json:"host"`
	Port               int    `json:"port"`
	Username           string `json:"username"`
	AuthMethod         string `json:"auth_method"`
	Password           string `json:"password,omitempty"`
	PrivateKeyPath     string `json:"private_key_path,omitempty"`
	HostKeyFingerprint string `json:"host_key_fingerprint,omitempty"`
}

type Store struct {
	path string
}

func NewStore(path string) *Store {
	return &Store{path: path}
}

func DefaultStore() (*Store, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return nil, fmt.Errorf("locate user config directory: %w", err)
	}
	return NewStore(filepath.Join(dir, "mshell", configFileName)), nil
}

func (s *Store) Path() string { return s.path }

func (s *Store) Load() ([]Session, error) {
	data, err := os.ReadFile(s.path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read sessions: %w", err)
	}
	var sessions []Session
	if err := json.Unmarshal(data, &sessions); err != nil {
		return nil, fmt.Errorf("decode sessions: %w", err)
	}
	for i := range sessions {
		sessions[i] = Normalize(sessions[i])
	}
	sort.SliceStable(sessions, func(i, j int) bool {
		return strings.ToLower(sessions[i].Name) < strings.ToLower(sessions[j].Name)
	})
	return sessions, nil
}

func (s *Store) Save(sessions []Session) error {
	if err := os.MkdirAll(filepath.Dir(s.path), 0o700); err != nil {
		return fmt.Errorf("create config directory: %w", err)
	}
	data, err := json.MarshalIndent(sessions, "", "  ")
	if err != nil {
		return fmt.Errorf("encode sessions: %w", err)
	}
	tmp, err := os.CreateTemp(filepath.Dir(s.path), "sessions-*.tmp")
	if err != nil {
		return fmt.Errorf("create temporary config: %w", err)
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
	if err := os.Rename(tmpName, s.path); err != nil {
		return fmt.Errorf("replace sessions: %w", err)
	}
	return nil
}

func Normalize(session Session) Session {
	session.Name = strings.TrimSpace(session.Name)
	session.Folder = strings.TrimSpace(session.Folder)
	session.Host = strings.TrimSpace(session.Host)
	session.Username = strings.TrimSpace(session.Username)
	session.PrivateKeyPath = strings.TrimSpace(session.PrivateKeyPath)
	if session.Port == 0 {
		session.Port = 22
	}
	if session.AuthMethod != "key" {
		session.AuthMethod = "password"
	}
	if session.ID == "" {
		session.ID = fmt.Sprintf("%d", time.Now().UnixNano())
	}
	if session.Name == "" {
		session.Name = session.Host
	}
	return session
}

func Validate(session Session) error {
	if strings.TrimSpace(session.Name) == "" {
		return errors.New("会话名称不能为空")
	}
	if strings.TrimSpace(session.Host) == "" {
		return errors.New("主机地址不能为空")
	}
	if session.Port < 1 || session.Port > 65535 {
		return errors.New("端口必须在 1 到 65535 之间")
	}
	if strings.TrimSpace(session.Username) == "" {
		return errors.New("用户名不能为空")
	}
	if session.AuthMethod == "key" && strings.TrimSpace(session.PrivateKeyPath) == "" {
		return errors.New("私钥认证需要选择私钥文件")
	}
	return nil
}
