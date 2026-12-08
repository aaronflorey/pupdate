package cli

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/aaronflorey/pupdate/internal/repolock"
)

func TestMain(m *testing.M) {
	os.Exit(runTestsWithIsolatedUserDirectories(m))
}

func runTestsWithIsolatedUserDirectories(m *testing.M) int {
	configHome, err := os.MkdirTemp("", "pupdate-cmd-test-config-*")
	if err != nil {
		fmt.Fprintf(os.Stderr, "create isolated config home: %v\n", err)
		return 1
	}
	defer os.RemoveAll(configHome)

	stateHome, err := os.MkdirTemp("", "pupdate-cmd-test-home-*")
	if err != nil {
		fmt.Fprintf(os.Stderr, "create isolated state home: %v\n", err)
		return 1
	}
	defer os.RemoveAll(stateHome)

	previous, hadPrevious := os.LookupEnv("XDG_CONFIG_HOME")
	if err := os.Setenv("XDG_CONFIG_HOME", configHome); err != nil {
		fmt.Fprintf(os.Stderr, "set XDG_CONFIG_HOME: %v\n", err)
		return 1
	}
	defer func() {
		if hadPrevious {
			_ = os.Setenv("XDG_CONFIG_HOME", previous)
			return
		}
		_ = os.Unsetenv("XDG_CONFIG_HOME")
	}()

	previousHome, hadPreviousHome := os.LookupEnv("HOME")
	if err := os.Setenv("HOME", stateHome); err != nil {
		fmt.Fprintf(os.Stderr, "set HOME: %v\n", err)
		return 1
	}
	defer func() {
		if hadPreviousHome {
			_ = os.Setenv("HOME", previousHome)
			return
		}
		_ = os.Unsetenv("HOME")
	}()

	return m.Run()
}

func executeRootCommand(t *testing.T, args ...string) (string, string, error) {
	t.Helper()

	var stdout bytes.Buffer
	var stderr bytes.Buffer

	cmd := newTestRootCmd()
	cmd.SetArgs(args)
	cmd.SetOut(&stdout)
	cmd.SetErr(&stderr)

	err := cmd.Execute()
	return stdout.String(), stderr.String(), err
}

func repositoryLockPathForTest(t *testing.T, dir string) string {
	t.Helper()
	path, err := repolock.Path(dir, currentEnvironment())
	if err != nil {
		t.Fatalf("resolve repository lock path: %v", err)
	}
	return path
}

func assertNoRepositoryLocalLock(t *testing.T, dir string) {
	t.Helper()
	if _, err := os.Stat(filepath.Join(dir, ".pupdate.hook.lock")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("repository-local lock must not exist, err=%v", err)
	}
}
