package repolock

import (
	"crypto/sha1"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/aaronflorey/pupdate/internal/userenv"
)

func environmentWithHome(home string) userenv.Environment {
	return userenv.Environment{
		UserHomeDir: func() (string, error) {
			return home, nil
		},
		CurrentUserHomeDir: func() (string, error) {
			return "", errors.New("unavailable")
		},
	}
}

func TestPathUsesSHA1OfNormalizedWorkingDirectoryInUserState(t *testing.T) {
	home := t.TempDir()
	project := t.TempDir()
	otherProject := t.TempDir()
	environment := environmentWithHome(home)

	path, err := Path(project, environment)
	if err != nil {
		t.Fatalf("resolve lock path: %v", err)
	}
	sum := sha1.Sum([]byte(userenv.ResolveDirectory(project)))
	expected := filepath.Join(home, ".local", "state", "pupdate", hex.EncodeToString(sum[:]))
	if path != expected {
		t.Fatalf("expected lock path %q, got %q", expected, path)
	}
	if filepath.Base(path) != hex.EncodeToString(sum[:]) || len(filepath.Base(path)) != sha1.Size*2 {
		t.Fatalf("expected lowercase hexadecimal SHA-1 lock name, got %q", filepath.Base(path))
	}

	linkParent := t.TempDir()
	linkPath := filepath.Join(linkParent, "project-link")
	if err := os.Symlink(project, linkPath); err != nil {
		t.Fatalf("create project symlink: %v", err)
	}

	unnormalized := linkPath + string(filepath.Separator) + "." + string(filepath.Separator) + "nested" + string(filepath.Separator) + ".."
	unnormalizedPath, err := Path(unnormalized, environment)
	if err != nil {
		t.Fatalf("resolve unnormalized lock path: %v", err)
	}
	if unnormalizedPath != path {
		t.Fatalf("expected normalized paths to share a lock, got %q and %q", path, unnormalizedPath)
	}

	linkedLockPath, err := Path(linkPath, environment)
	if err != nil {
		t.Fatalf("resolve symlinked lock path: %v", err)
	}
	if linkedLockPath != path {
		t.Fatalf("expected symlinked working directories to share a lock, got %q and %q", path, linkedLockPath)
	}

	otherPath, err := Path(otherProject, environment)
	if err != nil {
		t.Fatalf("resolve other lock path: %v", err)
	}
	if otherPath == path {
		t.Fatalf("expected distinct working directories to use distinct locks, got %q", path)
	}
}

func TestPathFailsWhenHomeCannotResolve(t *testing.T) {
	_, err := Path(t.TempDir(), userenv.Environment{
		UserHomeDir: func() (string, error) {
			return "", errors.New("no home")
		},
		CurrentUserHomeDir: func() (string, error) {
			return "", errors.New("no current user home")
		},
	})
	if err == nil || !strings.Contains(err.Error(), "failed to resolve user home directory for repository lock") {
		t.Fatalf("expected clear home resolution error, got %v", err)
	}
}

func TestPathFallsBackToCurrentUserHome(t *testing.T) {
	home := t.TempDir()
	path, err := Path(t.TempDir(), userenv.Environment{
		UserHomeDir: func() (string, error) {
			return "", errors.New("no home")
		},
		CurrentUserHomeDir: func() (string, error) {
			return home, nil
		},
	})
	if err != nil {
		t.Fatalf("resolve fallback lock path: %v", err)
	}
	if !strings.HasPrefix(path, filepath.Join(home, ".local", "state", "pupdate")+string(filepath.Separator)) {
		t.Fatalf("expected fallback home state path, got %q", path)
	}
}

func TestActiveInspectsWithoutCreatingLockState(t *testing.T) {
	home := t.TempDir()
	project := t.TempDir()
	environment := environmentWithHome(home)

	active, err := Active(project, environment)
	if err != nil {
		t.Fatalf("inspect inactive lock: %v", err)
	}
	if active {
		t.Fatal("expected missing lock to be inactive")
	}
	if _, err := os.Stat(filepath.Join(home, ".local")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("active inspection must not create state directories, err=%v", err)
	}
}

func TestAcquireCreatesCentralLockAndSerializesSameDirectory(t *testing.T) {
	home := t.TempDir()
	project := t.TempDir()
	environment := environmentWithHome(home)
	path, err := Path(project, environment)
	if err != nil {
		t.Fatalf("resolve lock path: %v", err)
	}

	lock, acquired, err := Acquire(project, environment)
	if err != nil || !acquired {
		t.Fatalf("acquire lock: acquired=%t err=%v", acquired, err)
	}
	if _, acquired, err := Acquire(project, environment); err != nil || acquired {
		t.Fatalf("expected same-directory acquisition to contend: acquired=%t err=%v", acquired, err)
	}

	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("expected central lock file: %v", err)
	}
	if runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
		t.Fatalf("expected private lock file mode, got %v", info.Mode().Perm())
	}
	stateDirInfo, err := os.Stat(filepath.Dir(path))
	if err != nil {
		t.Fatalf("expected central lock directory: %v", err)
	}
	if runtime.GOOS != "windows" && stateDirInfo.Mode().Perm() != 0o700 {
		t.Fatalf("expected private state directory mode, got %v", stateDirInfo.Mode().Perm())
	}
	if _, err := os.Stat(filepath.Join(project, ".pupdate.hook.lock")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("repository-local lock must not be created, err=%v", err)
	}

	active, err := Active(project, environment)
	if err != nil || !active {
		t.Fatalf("expected held lock to be active: active=%t err=%v", active, err)
	}
	if err := lock.Release(); err != nil {
		t.Fatalf("release lock: %v", err)
	}
	active, err = Active(project, environment)
	if err != nil || active {
		t.Fatalf("expected released lock to be idle: active=%t err=%v", active, err)
	}

	_, statErr := os.Stat(path)
	if runtime.GOOS == "linux" || runtime.GOOS == "darwin" {
		if statErr != nil {
			t.Fatalf("coordination file should remain after release: %v", statErr)
		}
	} else if !errors.Is(statErr, os.ErrNotExist) {
		t.Fatalf("fallback coordination file should be removed after release, err=%v", statErr)
	}
}

func TestDifferentDirectoriesDoNotContend(t *testing.T) {
	home := t.TempDir()
	firstProject := t.TempDir()
	secondProject := t.TempDir()
	environment := environmentWithHome(home)

	first, acquired, err := Acquire(firstProject, environment)
	if err != nil || !acquired {
		t.Fatalf("acquire first lock: acquired=%t err=%v", acquired, err)
	}
	defer func() { _ = first.Release() }()

	second, acquired, err := Acquire(secondProject, environment)
	if err != nil || !acquired {
		t.Fatalf("expected different-directory acquisition to succeed: acquired=%t err=%v", acquired, err)
	}
	defer func() { _ = second.Release() }()

	firstPath, err := Path(firstProject, environment)
	if err != nil {
		t.Fatalf("resolve first path: %v", err)
	}
	secondPath, err := Path(secondProject, environment)
	if err != nil {
		t.Fatalf("resolve second path: %v", err)
	}
	if firstPath == secondPath {
		t.Fatalf("expected distinct lock paths, got %q", firstPath)
	}
}
