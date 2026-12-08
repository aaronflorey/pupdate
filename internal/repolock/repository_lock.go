package repolock

import (
	"crypto/sha1"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/aaronflorey/pupdate/internal/userenv"
)

type Lock struct {
	file *os.File
	path string
}

func Path(root string, environment userenv.Environment) (string, error) {
	normalizedRoot, err := normalizeWorkingDirectory(root)
	if err != nil {
		return "", err
	}
	home, err := primaryHomeDirectory(environment)
	if err != nil {
		return "", err
	}

	sum := sha1.Sum([]byte(normalizedRoot))
	return filepath.Join(home, ".local", "state", "pupdate", hex.EncodeToString(sum[:])), nil
}

func primaryHomeDirectory(environment userenv.Environment) (string, error) {
	for _, resolve := range []func() (string, error){environment.UserHomeDir, environment.CurrentUserHomeDir} {
		if resolve == nil {
			continue
		}
		home, err := resolve()
		if err != nil || strings.TrimSpace(home) == "" {
			continue
		}
		return filepath.Clean(home), nil
	}
	return "", fmt.Errorf("failed to resolve user home directory for repository lock")
}

func normalizeWorkingDirectory(root string) (string, error) {
	if root == "" {
		return "", fmt.Errorf("working directory is empty")
	}
	if !filepath.IsAbs(root) {
		absolute, err := filepath.Abs(root)
		if err != nil {
			return "", fmt.Errorf("failed to resolve absolute working directory %s: %w", root, err)
		}
		root = absolute
	}
	root = filepath.Clean(root)
	return userenv.ResolveDirectory(root), nil
}

func Acquire(root string, environment userenv.Environment) (*Lock, bool, error) {
	path, err := Path(root, environment)
	if err != nil {
		return nil, false, err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, false, fmt.Errorf("failed to create repository lock directory %s: %w", filepath.Dir(path), err)
	}
	file, acquired, err := tryAcquireRepositoryLock(path)
	if err != nil {
		return nil, false, fmt.Errorf("failed to acquire repository lock %s: %w", path, err)
	}
	if !acquired {
		return nil, false, nil
	}
	return &Lock{file: file, path: path}, true, nil
}

func (lock *Lock) Release() error {
	if lock == nil || lock.file == nil {
		return nil
	}
	err := releaseRepositoryLock(lock.file, lock.path)
	lock.file = nil
	if err != nil {
		return fmt.Errorf("failed to release repository lock %s: %w", lock.path, err)
	}
	return nil
}

func Active(root string, environment userenv.Environment) (bool, error) {
	path, err := Path(root, environment)
	if err != nil {
		return false, err
	}
	active, err := repositoryLockFileActive(path)
	if err != nil {
		return false, fmt.Errorf("failed to inspect repository lock %s: %w", path, err)
	}
	return active, nil
}
