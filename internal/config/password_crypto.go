package config

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

const (
	passwordCipherPrefix  = "enc:v1:"
	encryptionKeyFileName = ".encryption-key"
	encryptionKeySize     = 32
)

var errEncryptionKeyMissing = errors.New("password encryption key is missing")

func (s *Store) EncryptionKeyPath() string {
	return filepath.Join(filepath.Dir(s.path), encryptionKeyFileName)
}

func (s *Store) encryptPassword(password string) (string, error) {
	if password == "" {
		return "", nil
	}
	key, err := s.loadOrCreateEncryptionKey()
	if err != nil {
		return "", err
	}
	gcm, err := newGCM(key)
	if err != nil {
		return "", err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return "", fmt.Errorf("generate password nonce: %w", err)
	}
	sealed := gcm.Seal(nonce, nonce, []byte(password), nil)
	return passwordCipherPrefix + base64.RawStdEncoding.EncodeToString(sealed), nil
}

func (s *Store) decryptPassword(value string) (password string, encrypted bool, err error) {
	if value == "" || !strings.HasPrefix(value, passwordCipherPrefix) {
		return value, false, nil
	}
	encoded := strings.TrimPrefix(value, passwordCipherPrefix)
	sealed, err := base64.RawStdEncoding.DecodeString(encoded)
	if err != nil {
		return "", true, fmt.Errorf("decode encrypted password: %w", err)
	}
	key, err := s.loadEncryptionKey()
	if err != nil {
		return "", true, err
	}
	gcm, err := newGCM(key)
	if err != nil {
		return "", true, err
	}
	if len(sealed) < gcm.NonceSize() {
		return "", true, errors.New("encrypted password is incomplete")
	}
	nonce, ciphertext := sealed[:gcm.NonceSize()], sealed[gcm.NonceSize():]
	plain, err := gcm.Open(nil, nonce, ciphertext, nil)
	if err != nil {
		return "", true, fmt.Errorf("decrypt password: %w", err)
	}
	return string(plain), true, nil
}

func newGCM(key []byte) (cipher.AEAD, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, fmt.Errorf("create password cipher: %w", err)
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, fmt.Errorf("create password encryption mode: %w", err)
	}
	return gcm, nil
}

func (s *Store) loadEncryptionKey() ([]byte, error) {
	key, err := os.ReadFile(s.EncryptionKeyPath())
	if errors.Is(err, os.ErrNotExist) {
		return nil, errEncryptionKeyMissing
	}
	if err != nil {
		return nil, fmt.Errorf("read password encryption key: %w", err)
	}
	if len(key) != encryptionKeySize {
		return nil, errors.New("password encryption key has an invalid size")
	}
	if err := os.Chmod(s.EncryptionKeyPath(), 0o600); err != nil {
		return nil, fmt.Errorf("secure password encryption key: %w", err)
	}
	return key, nil
}

func (s *Store) loadOrCreateEncryptionKey() ([]byte, error) {
	key, err := s.loadEncryptionKey()
	if err == nil {
		return key, nil
	}
	if !errors.Is(err, errEncryptionKeyMissing) {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Dir(s.path), 0o700); err != nil {
		return nil, fmt.Errorf("create config directory: %w", err)
	}
	key = make([]byte, encryptionKeySize)
	if _, err := io.ReadFull(rand.Reader, key); err != nil {
		return nil, fmt.Errorf("generate password encryption key: %w", err)
	}
	file, err := os.OpenFile(s.EncryptionKeyPath(), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if errors.Is(err, os.ErrExist) {
		return s.loadEncryptionKey()
	}
	if err != nil {
		return nil, fmt.Errorf("create password encryption key: %w", err)
	}
	keySaved := false
	defer func() {
		if !keySaved {
			_ = os.Remove(s.EncryptionKeyPath())
		}
	}()
	if _, err := file.Write(key); err != nil {
		file.Close()
		return nil, fmt.Errorf("write password encryption key: %w", err)
	}
	if err := file.Close(); err != nil {
		return nil, fmt.Errorf("close password encryption key: %w", err)
	}
	keySaved = true
	return key, nil
}
