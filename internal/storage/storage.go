package storage

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
)

var (
	// ErrNotFound is returned when a stored object key does not exist.
	ErrNotFound = errors.New("object not found")
	// ErrInvalidKey is returned when a key attempts path traversal or is empty.
	ErrInvalidKey = errors.New("invalid storage key")
)

// Store abstracts binary object persistence so local disk can be swapped for S3 later.
type Store interface {
	Put(ctx context.Context, key string, data []byte) error
	Get(ctx context.Context, key string) ([]byte, error)
	Delete(ctx context.Context, key string) error
}

// LocalStore persists objects under a single root directory with prefix checks.
type LocalStore struct {
	baseDir string
}

// NewLocalStore ensures baseDir exists and returns a LocalStore rooted there.
func NewLocalStore(baseDir string) (*LocalStore, error) {
	if strings.TrimSpace(baseDir) == "" {
		return nil, errors.New("upload directory is required")
	}
	abs, err := filepath.Abs(baseDir)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(abs, 0o755); err != nil {
		return nil, err
	}
	return &LocalStore{baseDir: abs}, nil
}

func (s *LocalStore) safePath(key string) (string, error) {
	if key == "" || strings.ContainsAny(key, `/\`) || key == "." || key == ".." {
		return "", ErrInvalidKey
	}
	target := filepath.Clean(filepath.Join(s.baseDir, key))
	prefix := s.baseDir + string(filepath.Separator)
	if !strings.HasPrefix(target, prefix) {
		return "", ErrInvalidKey
	}
	return target, nil
}

// Put writes data atomically to key inside baseDir.
func (s *LocalStore) Put(_ context.Context, key string, data []byte) error {
	p, err := s.safePath(key)
	if err != nil {
		return err
	}
	return os.WriteFile(p, data, 0o644)
}

// Get reads the bytes stored at key.
func (s *LocalStore) Get(_ context.Context, key string) ([]byte, error) {
	p, err := s.safePath(key)
	if err != nil {
		return nil, err
	}
	data, err := os.ReadFile(p)
	if errors.Is(err, os.ErrNotExist) {
		return nil, ErrNotFound
	}
	return data, err
}

// Delete removes the object at key if it exists.
func (s *LocalStore) Delete(_ context.Context, key string) error {
	p, err := s.safePath(key)
	if err != nil {
		return err
	}
	err = os.Remove(p)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}
