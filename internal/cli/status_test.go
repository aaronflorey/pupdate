package cli

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/aaronflorey/pupdate/internal/detection"
	"github.com/aaronflorey/pupdate/internal/freshness"
	"github.com/aaronflorey/pupdate/internal/repolock"
	"github.com/aaronflorey/pupdate/internal/state"
)

func TestStatusShowsReadyTarget(t *testing.T) {
	dir := t.TempDir()
	homeDir := t.TempDir()
	configHome := filepath.Join(homeDir, ".config")
	configPath := filepath.Join(configHome, "pupdate", "config.yaml")
	writeFixtureFiles(t, dir, "bun.lock")
	writeFixtureFiles(t, configHome, filepath.Join("pupdate", "config.yaml"))
	if err := os.WriteFile(configPath, []byte("quiet: true\nallow_scripts: true\n"), 0o644); err != nil {
		t.Fatalf("write config: %v", err)
	}
	withChdir(t, dir)
	t.Setenv("HOME", homeDir)
	t.Setenv("XDG_CONFIG_HOME", configHome)

	t.Cleanup(func() {
		detectFn = detection.DetectWithOptions
		evaluateFreshnessFn = freshness.EvaluateContext
		lookPath = exec.LookPath
	})
	detectFn = func(string, detection.Options) ([]detection.DetectionResult, error) {
		return []detection.DetectionResult{{
			Ecosystem:    detection.EcosystemNode,
			Managers:     []string{"bun"},
			MatchedFiles: []string{"bun.lock"},
		}}, nil
	}
	evaluateFreshnessFn = func(context.Context, string, []detection.DetectionResult, state.FileState) ([]freshness.EcosystemDecision, error) {
		return []freshness.EcosystemDecision{{
			Ecosystem:        string(detection.EcosystemNode),
			StateKey:         "node",
			Decision:         freshness.DecisionUpdate,
			Reason:           "dependency lockfiles changed since last successful run",
			Lockfiles:        map[string]string{"bun.lock": "new"},
			LockfileMetadata: map[string]state.LockfileMetadata{"bun.lock": {Size: 1}},
		}}, nil
	}
	lookPath = func(file string) (string, error) {
		if file == "bun" {
			return "/fake/bin/bun", nil
		}
		return "", exec.ErrNotFound
	}

	var stdout bytes.Buffer
	var stderr bytes.Buffer
	cmd := newTestRootCmd()
	cmd.SetArgs([]string{"status"})
	cmd.SetOut(&stdout)
	cmd.SetErr(&stderr)

	if err := cmd.Execute(); err != nil {
		t.Fatalf("status command failed: %v (stderr=%q)", err, stderr.String())
	}

	out := stdout.String()
	if !strings.Contains(out, "run_status: ready") {
		t.Fatalf("expected ready run status, got %q", out)
	}
	if !strings.Contains(out, "background_hook_lock_status: idle") {
		t.Fatalf("expected idle background hook status, got %q", out)
	}
	if !strings.Contains(out, "run_reason: 1 ecosystem needs updates") {
		t.Fatalf("expected ready run reason, got %q", out)
	}
	if !strings.Contains(out, "run_guidance: (none)") {
		t.Fatalf("expected no top-level guidance for ready status, got %q", out)
	}
	if !strings.Contains(out, "detected_targets: 1") {
		t.Fatalf("expected one detected target, got %q", out)
	}
	if !strings.Contains(out, "[node]") {
		t.Fatalf("expected node target section, got %q", out)
	}
	if !strings.Contains(out, "freshness: update") {
		t.Fatalf("expected freshness update, got %q", out)
	}
	if !strings.Contains(out, "install_status: ready") {
		t.Fatalf("expected ready install status, got %q", out)
	}
	if !strings.Contains(out, "manager_path: /fake/bin/bun") {
		t.Fatalf("expected manager path, got %q", out)
	}
	if !strings.Contains(out, "install_guidance: (none)") {
		t.Fatalf("expected no install guidance for ready target, got %q", out)
	}
	if !strings.Contains(out, "quiet: true") {
		t.Fatalf("expected quiet config in output, got %q", out)
	}
	if !strings.Contains(out, "allow_scripts: true") {
		t.Fatalf("expected allow_scripts config in output, got %q", out)
	}
	if !strings.Contains(out, "effective_allow_scripts: true") {
		t.Fatalf("expected effective allow_scripts in output, got %q", out)
	}
	if !strings.Contains(out, "install_command: bun install --frozen-lockfile") || strings.Contains(out, "install_command: bun install --frozen-lockfile --ignore-scripts") {
		t.Fatalf("expected status command to reflect allow_scripts config, got %q", out)
	}
	if stderr.Len() != 0 {
		t.Fatalf("expected no stderr output, got %q", stderr.String())
	}
}

func TestStatusShowsRepoSkipForHomeDirectory(t *testing.T) {
	homeDir := t.TempDir()
	t.Setenv("HOME", homeDir)
	withChdir(t, homeDir)

	detectCalls := 0
	freshnessCalls := 0
	t.Cleanup(func() {
		detectFn = detection.DetectWithOptions
		evaluateFreshnessFn = freshness.EvaluateContext
	})
	detectFn = func(string, detection.Options) ([]detection.DetectionResult, error) {
		detectCalls++
		return nil, errors.New("detect should not run")
	}
	evaluateFreshnessFn = func(context.Context, string, []detection.DetectionResult, state.FileState) ([]freshness.EcosystemDecision, error) {
		freshnessCalls++
		return nil, errors.New("freshness should not run")
	}

	var stdout bytes.Buffer
	var stderr bytes.Buffer
	cmd := newTestRootCmd()
	cmd.SetArgs([]string{"status"})
	cmd.SetOut(&stdout)
	cmd.SetErr(&stderr)

	if err := cmd.Execute(); err != nil {
		t.Fatalf("status command failed: %v (stderr=%q)", err, stderr.String())
	}

	out := stdout.String()
	if !strings.Contains(out, "run_status: skip") {
		t.Fatalf("expected skip run status, got %q", out)
	}
	if !strings.Contains(out, "run_reason: current directory is $HOME") {
		t.Fatalf("expected home-directory skip reason, got %q", out)
	}
	if !strings.Contains(out, "run_guidance: run pupdate from a project directory instead of $HOME") {
		t.Fatalf("expected home-directory guidance, got %q", out)
	}
	if !strings.Contains(out, "detected_targets: 0") {
		t.Fatalf("expected zero detected targets, got %q", out)
	}
	if detectCalls != 0 {
		t.Fatalf("expected detectFn to be skipped, got %d calls", detectCalls)
	}
	if freshnessCalls != 0 {
		t.Fatalf("expected freshness to be skipped, got %d calls", freshnessCalls)
	}
	if stderr.Len() != 0 {
		t.Fatalf("expected no stderr output, got %q", stderr.String())
	}
}

func TestStatusShowsRepoSkipForPupIgnore(t *testing.T) {
	dir := t.TempDir()
	writeFixtureFiles(t, dir, ".pupignore")
	if err := os.WriteFile(filepath.Join(dir, state.FileName), []byte("not-json"), 0o644); err != nil {
		t.Fatalf("write invalid state: %v", err)
	}
	withChdir(t, dir)

	detectCalls := 0
	t.Cleanup(func() {
		detectFn = detection.DetectWithOptions
	})
	detectFn = func(string, detection.Options) ([]detection.DetectionResult, error) {
		detectCalls++
		return nil, errors.New("detect should not run")
	}

	var stdout bytes.Buffer
	var stderr bytes.Buffer
	cmd := newTestRootCmd()
	cmd.SetArgs([]string{"status"})
	cmd.SetOut(&stdout)
	cmd.SetErr(&stderr)

	if err := cmd.Execute(); err != nil {
		t.Fatalf("status command failed: %v (stderr=%q)", err, stderr.String())
	}

	out := stdout.String()
	if !strings.Contains(out, "run_status: skip") {
		t.Fatalf("expected skip run status, got %q", out)
	}
	if !strings.Contains(out, "run_reason: repo marked with .pupignore") {
		t.Fatalf("expected .pupignore skip reason, got %q", out)
	}
	if !strings.Contains(out, "run_guidance: remove .pupignore if you want pupdate to manage this repo") {
		t.Fatalf("expected .pupignore guidance, got %q", out)
	}
	if !strings.Contains(out, "state_warnings: state file is invalid; treating as empty") {
		t.Fatalf("expected invalid state warning, got %q", out)
	}
	if !strings.Contains(out, "detected_targets: 0") {
		t.Fatalf("expected zero detected targets, got %q", out)
	}
	if !strings.Contains(out, "background_hook_lock_status: idle") {
		t.Fatalf("expected idle background hook status, got %q", out)
	}
	if detectCalls != 0 {
		t.Fatalf("expected detectFn to be skipped, got %d calls", detectCalls)
	}
}

func TestStatusShowsRepoSkipOutsideConfiguredRootDirectories(t *testing.T) {
	configHome := t.TempDir()
	allowedRoot := filepath.Join(configHome, "workspace")
	projectDir := t.TempDir()
	writeFixtureFiles(t, configHome, filepath.Join("pupdate", "config.yaml"))
	configPath := filepath.Join(configHome, "pupdate", "config.yaml")
	if err := os.WriteFile(configPath, []byte("root_directories:\n  - "+allowedRoot+"\n"), 0o644); err != nil {
		t.Fatalf("write config: %v", err)
	}
	t.Setenv("XDG_CONFIG_HOME", configHome)
	withChdir(t, projectDir)

	detectCalls := 0
	freshnessCalls := 0
	t.Cleanup(func() {
		detectFn = detection.DetectWithOptions
		evaluateFreshnessFn = freshness.EvaluateContext
	})
	detectFn = func(string, detection.Options) ([]detection.DetectionResult, error) {
		detectCalls++
		return nil, errors.New("detect should not run")
	}
	evaluateFreshnessFn = func(context.Context, string, []detection.DetectionResult, state.FileState) ([]freshness.EcosystemDecision, error) {
		freshnessCalls++
		return nil, errors.New("freshness should not run")
	}

	var stdout bytes.Buffer
	var stderr bytes.Buffer
	cmd := newTestRootCmd()
	cmd.SetArgs([]string{"status"})
	cmd.SetOut(&stdout)
	cmd.SetErr(&stderr)

	if err := cmd.Execute(); err != nil {
		t.Fatalf("status command failed: %v (stderr=%q)", err, stderr.String())
	}

	out := stdout.String()
	if !strings.Contains(out, "run_status: skip") {
		t.Fatalf("expected skip run status, got %q", out)
	}
	if !strings.Contains(out, "run_reason: current directory is outside configured root_directories") {
		t.Fatalf("expected configured-root skip reason, got %q", out)
	}
	if !strings.Contains(out, "run_guidance: move this project under root_directories, or update root_directories to include it") {
		t.Fatalf("expected configured-root guidance, got %q", out)
	}
	if !strings.Contains(out, "detected_targets: 0") {
		t.Fatalf("expected zero detected targets, got %q", out)
	}
	if detectCalls != 0 {
		t.Fatalf("expected detectFn to be skipped, got %d calls", detectCalls)
	}
	if freshnessCalls != 0 {
		t.Fatalf("expected freshness to be skipped, got %d calls", freshnessCalls)
	}
	if stderr.Len() != 0 {
		t.Fatalf("expected no stderr output, got %q", stderr.String())
	}
}

func TestStatusPassesResolvedDetectionOptionsToDetection(t *testing.T) {
	dir := t.TempDir()
	configHome := t.TempDir()
	configPath := filepath.Join(configHome, "pupdate", "config.yaml")
	writeFixtureFiles(t, configHome, filepath.Join("pupdate", "config.yaml"))
	if err := os.WriteFile(configPath, []byte("workspace_globs:\n  - ' apps/* '\n  - ./services/*\nfolder_blacklist:\n  - ' blah '\n  - vendor\n"), 0o644); err != nil {
		t.Fatalf("write config: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, projectConfigFileName), []byte("workspace_globs: [services/*, packages/*]\nfolder_blacklist: [dist, vendor]\n"), 0o644); err != nil {
		t.Fatalf("write project config: %v", err)
	}
	t.Setenv("XDG_CONFIG_HOME", configHome)
	withChdir(t, dir)

	t.Cleanup(func() {
		detectFn = detection.DetectWithOptions
		evaluateFreshnessFn = freshness.EvaluateContext
	})

	var gotDir string
	var gotOptions detection.Options
	detectFn = func(dir string, options detection.Options) ([]detection.DetectionResult, error) {
		gotDir = dir
		gotOptions = detection.Options{
			WorkspaceGlobs:  append([]string(nil), options.WorkspaceGlobs...),
			FolderBlacklist: append([]string(nil), options.FolderBlacklist...),
		}
		return nil, nil
	}
	evaluateFreshnessFn = func(context.Context, string, []detection.DetectionResult, state.FileState) ([]freshness.EcosystemDecision, error) {
		return nil, nil
	}

	var stdout bytes.Buffer
	var stderr bytes.Buffer
	cmd := newTestRootCmd()
	cmd.SetArgs([]string{"status"})
	cmd.SetOut(&stdout)
	cmd.SetErr(&stderr)

	if err := cmd.Execute(); err != nil {
		t.Fatalf("status command failed: %v (stderr=%q)", err, stderr.String())
	}

	if !sameDirectory(gotDir, dir) {
		t.Fatalf("expected detectFn dir to be %q, got %q", dir, gotDir)
	}
	if !slices.Equal(gotOptions.WorkspaceGlobs, []string{"apps/*", "services/*", "packages/*"}) {
		t.Fatalf("expected resolved workspace globs, got %#v", gotOptions.WorkspaceGlobs)
	}
	if !slices.Equal(gotOptions.FolderBlacklist, []string{"blah", "vendor", "dist"}) {
		t.Fatalf("expected resolved folder blacklist, got %#v", gotOptions.FolderBlacklist)
	}
	if !strings.Contains(stdout.String(), "run_status: idle") {
		t.Fatalf("expected idle status when detector returns nothing, got %q", stdout.String())
	}
	if !strings.Contains(stdout.String(), "project_config_exists: true") || !strings.Contains(stdout.String(), "effective_workspace_globs: apps/*, services/*, packages/*") {
		t.Fatalf("expected project and effective config fields, got %q", stdout.String())
	}
	if stderr.Len() != 0 {
		t.Fatalf("expected no stderr output, got %q", stderr.String())
	}
}

func TestStatusInstallDisabledMatchesRunPolicyAndShowsLastSuccess(t *testing.T) {
	dir := t.TempDir()
	writeFixtureFiles(t, dir, "bun.lock")
	withChdir(t, dir)
	t.Setenv("PUPDATE_SKIP_INSTALL", "1")

	seed := state.Empty()
	seed.Ecosystems["node"] = state.EcosystemState{
		LastSuccessAt: "2026-07-20T12:34:56Z",
		Lockfiles:     map[string]string{"bun.lock": "outdated"},
	}
	if err := state.NewStore(dir).Save(seed); err != nil {
		t.Fatalf("seed state: %v", err)
	}

	previousLookPath := lookPath
	t.Cleanup(func() { lookPath = previousLookPath })
	lookPathCalls := 0
	lookPath = func(string) (string, error) {
		lookPathCalls++
		return "", errors.New("must not be called while installs are disabled")
	}

	var stdout bytes.Buffer
	cmd := newTestRootCmd()
	cmd.SetArgs([]string{"status"})
	cmd.SetOut(&stdout)
	cmd.SetErr(&bytes.Buffer{})
	if err := cmd.Execute(); err != nil {
		t.Fatalf("status command failed: %v", err)
	}
	out := stdout.String()
	for _, expected := range []string{
		"run_status: disabled",
		"install_status: disabled",
		"install_reason: installs disabled via PUPDATE_SKIP_INSTALL",
		"last_success_at: 2026-07-20T12:34:56Z",
	} {
		if !strings.Contains(out, expected) {
			t.Fatalf("expected %q in disabled status output, got %q", expected, out)
		}
	}
	if lookPathCalls != 0 {
		t.Fatalf("disabled action must precede manager lookup, got %d calls", lookPathCalls)
	}
}

func TestWriteStatusSnapshotQuotesRepositoryControlCharacters(t *testing.T) {
	snapshot := statusSnapshot{
		preflightResult: preflightResult{WorkingDirectory: "repo\x1b[31m"},
		RunStatus:       "ready",
		RunReason:       "needs\nupdate",
		HookLockPath:    filepath.Join(string(filepath.Separator), "home", ".local", "state", "pupdate", "0123456789abcdef0123456789abcdef01234567"),
		HookLockStatus:  "idle",
		Targets: []statusTarget{{
			Name:            "node\nforged",
			Directory:       "packages/\x7fweb",
			MatchedFiles:    []string{"packages/\n/package-lock.json"},
			Freshness:       "update",
			FreshnessReason: "changed",
			InstallStatus:   "blocked",
			ManagerPath:     "/tmp/bin\x1b[2J",
		}},
		DetectedTargets: 1,
	}
	var output bytes.Buffer
	if err := writeStatusSnapshot(&output, snapshot); err != nil {
		t.Fatalf("write status: %v", err)
	}
	out := output.String()
	for _, expected := range []string{`"repo\x1b[31m"`, `"needs\nupdate"`, `"node\nforged"`, `"packages/\x7fweb"`, `"/tmp/bin\x1b[2J"`} {
		if !strings.Contains(out, expected) {
			t.Fatalf("expected safely quoted %q in %q", expected, out)
		}
	}
}

func TestStatusShowsActiveBackgroundHookLock(t *testing.T) {
	dir := t.TempDir()
	withChdir(t, dir)
	lock, acquired, err := repolock.Acquire(dir, currentEnvironment())
	if err != nil || !acquired {
		t.Fatalf("acquire repository lock: acquired=%t err=%v", acquired, err)
	}
	t.Cleanup(func() { _ = lock.Release() })

	var stdout bytes.Buffer
	var stderr bytes.Buffer
	cmd := newTestRootCmd()
	cmd.SetArgs([]string{"status"})
	cmd.SetOut(&stdout)
	cmd.SetErr(&stderr)

	if err := cmd.Execute(); err != nil {
		t.Fatalf("status command failed: %v (stderr=%q)", err, stderr.String())
	}

	out := stdout.String()
	if !strings.Contains(out, "background_hook_lock_status: active") {
		t.Fatalf("expected active background hook status, got %q", out)
	}
	if !strings.Contains(out, "background_hook_lock_path: "+repositoryLockPathForTest(t, dir)) {
		t.Fatalf("expected centralized background hook lock path, got %q", out)
	}
	if !strings.Contains(out, "run_guidance: wait for the current background hook run to finish before expecting another async hook run") {
		t.Fatalf("expected active-hook guidance, got %q", out)
	}
}

func TestStatusReturnsConfigParseErrorWhenYAMLIsInvalid(t *testing.T) {
	homeDir := t.TempDir()
	configHome := filepath.Join(homeDir, ".config")
	projectDir := t.TempDir()
	configPath := filepath.Join(configHome, "pupdate", "config.yaml")
	writeFixtureFiles(t, configHome, filepath.Join("pupdate", "config.yaml"))
	if err := os.WriteFile(configPath, []byte("root_directories: [oops\n"), 0o644); err != nil {
		t.Fatalf("write config: %v", err)
	}
	t.Setenv("HOME", homeDir)
	t.Setenv("XDG_CONFIG_HOME", configHome)
	withChdir(t, projectDir)

	cmd := newTestRootCmd()
	cmd.SetArgs([]string{"status"})
	cmd.SetOut(&bytes.Buffer{})
	cmd.SetErr(&bytes.Buffer{})

	err := cmd.Execute()
	if err == nil {
		t.Fatalf("expected status command to fail")
	}
	if !strings.Contains(err.Error(), "failed to parse "+configPath) {
		t.Fatalf("expected parse error with config path, got %q", err.Error())
	}
}

func TestStatusRejectsForbiddenProjectPolicyBeforeDetection(t *testing.T) {
	dir := t.TempDir()
	withChdir(t, dir)
	if err := os.WriteFile(filepath.Join(dir, projectConfigFileName), []byte("quiet: true\n"), 0o600); err != nil {
		t.Fatalf("write project config: %v", err)
	}
	previousDetect := detectFn
	t.Cleanup(func() { detectFn = previousDetect })
	detectCalls := 0
	detectFn = func(string, detection.Options) ([]detection.DetectionResult, error) {
		detectCalls++
		return nil, nil
	}

	cmd := newTestRootCmd()
	cmd.SetArgs([]string{"status"})
	cmd.SetOut(&bytes.Buffer{})
	cmd.SetErr(&bytes.Buffer{})
	err := cmd.Execute()
	if err == nil || !strings.Contains(err.Error(), "field quiet not found") {
		t.Fatalf("expected forbidden project policy error, got %v", err)
	}
	if detectCalls != 0 {
		t.Fatalf("project policy must fail before detection, got %d calls", detectCalls)
	}
}

func TestStatusShowsBlockedTargetWhenManagerMissing(t *testing.T) {
	dir := t.TempDir()
	writeFixtureFiles(t, dir, "bun.lock")
	withChdir(t, dir)

	t.Cleanup(func() {
		detectFn = detection.DetectWithOptions
		evaluateFreshnessFn = freshness.EvaluateContext
		lookPath = exec.LookPath
	})
	detectFn = func(string, detection.Options) ([]detection.DetectionResult, error) {
		return []detection.DetectionResult{{
			Ecosystem:    detection.EcosystemNode,
			Managers:     []string{"bun"},
			MatchedFiles: []string{"bun.lock"},
		}}, nil
	}
	evaluateFreshnessFn = func(context.Context, string, []detection.DetectionResult, state.FileState) ([]freshness.EcosystemDecision, error) {
		return []freshness.EcosystemDecision{{
			Ecosystem:        string(detection.EcosystemNode),
			StateKey:         "node",
			Decision:         freshness.DecisionUpdate,
			Reason:           "dependency lockfiles changed since last successful run",
			Lockfiles:        map[string]string{"bun.lock": "new"},
			LockfileMetadata: map[string]state.LockfileMetadata{"bun.lock": {Size: 1}},
		}}, nil
	}
	lookPath = func(string) (string, error) {
		return "", exec.ErrNotFound
	}

	var stdout bytes.Buffer
	var stderr bytes.Buffer
	cmd := newTestRootCmd()
	cmd.SetArgs([]string{"status"})
	cmd.SetOut(&stdout)
	cmd.SetErr(&stderr)

	if err := cmd.Execute(); err != nil {
		t.Fatalf("status command failed: %v (stderr=%q)", err, stderr.String())
	}

	out := stdout.String()
	if !strings.Contains(out, "run_status: blocked") {
		t.Fatalf("expected blocked run status, got %q", out)
	}
	if !strings.Contains(out, "install_status: blocked") {
		t.Fatalf("expected blocked install status, got %q", out)
	}
	if !strings.Contains(out, "install_reason: bun not found on PATH") {
		t.Fatalf("expected missing manager reason, got %q", out)
	}
	if !strings.Contains(out, "manager_path: (none)") {
		t.Fatalf("expected empty manager path, got %q", out)
	}
	if !strings.Contains(out, "install_guidance: install bun or add it to PATH, then rerun pupdate status") {
		t.Fatalf("expected missing-manager guidance, got %q", out)
	}
}

func TestStatusShowsPythonAllowScriptsGateReason(t *testing.T) {
	dir := t.TempDir()
	writeFixtureFiles(t, dir, "uv.lock")
	withChdir(t, dir)

	t.Cleanup(func() {
		detectFn = detection.DetectWithOptions
		evaluateFreshnessFn = freshness.EvaluateContext
		lookPath = exec.LookPath
	})
	detectFn = func(string, detection.Options) ([]detection.DetectionResult, error) {
		return []detection.DetectionResult{{
			Ecosystem:    detection.EcosystemPython,
			Managers:     []string{"uv"},
			MatchedFiles: []string{"uv.lock"},
		}}, nil
	}
	evaluateFreshnessFn = func(context.Context, string, []detection.DetectionResult, state.FileState) ([]freshness.EcosystemDecision, error) {
		return []freshness.EcosystemDecision{{
			Ecosystem:        string(detection.EcosystemPython),
			StateKey:         "python",
			Decision:         freshness.DecisionUpdate,
			Reason:           "dependency lockfiles changed since last successful run",
			Lockfiles:        map[string]string{"uv.lock": "new"},
			LockfileMetadata: map[string]state.LockfileMetadata{"uv.lock": {Size: 1}},
		}}, nil
	}
	lookPath = func(file string) (string, error) {
		return file, nil
	}

	var stdout bytes.Buffer
	var stderr bytes.Buffer
	cmd := newTestRootCmd()
	cmd.SetArgs([]string{"status"})
	cmd.SetOut(&stdout)
	cmd.SetErr(&stderr)

	if err := cmd.Execute(); err != nil {
		t.Fatalf("status command failed: %v (stderr=%q)", err, stderr.String())
	}

	out := stdout.String()
	if !strings.Contains(out, "run_reason: 1 ecosystem needs updates but updates are blocked by the allow-scripts policy") {
		t.Fatalf("expected blocked policy run reason, got %q", out)
	}
	if !strings.Contains(out, "run_guidance: rerun with --allow-scripts, or set allow_scripts: true in config to allow Python installs") {
		t.Fatalf("expected blocked policy run guidance, got %q", out)
	}
	if strings.Contains(out, "run_reason: uv not found on PATH") {
		t.Fatalf("expected top-level run reason to stay on allow-scripts policy, got %q", out)
	}
	if strings.Contains(out, "run_guidance: install uv or add it to PATH, then rerun pupdate status") {
		t.Fatalf("expected top-level run guidance to stay on allow-scripts policy, got %q", out)
	}
	expectedReason := "install_reason: python manager uv can execute install/build code; rerun with --allow-scripts to allow"
	if !strings.Contains(out, "run_status: blocked") {
		t.Fatalf("expected blocked run status, got %q", out)
	}
	if !strings.Contains(out, "install_status: blocked") {
		t.Fatalf("expected blocked install status, got %q", out)
	}
	if !strings.Contains(out, expectedReason) {
		t.Fatalf("expected python allow-scripts gate reason %q, got %q", expectedReason, out)
	}
	if !strings.Contains(out, "install_command: (none)") {
		t.Fatalf("expected blocked python target to omit install command, got %q", out)
	}
	if stderr.Len() != 0 {
		t.Fatalf("expected no stderr output, got %q", stderr.String())
	}
}

func TestStatusShowsAllowScriptsGuidanceWithMixedBlockers(t *testing.T) {
	dir := t.TempDir()
	writeFixtureFiles(t, dir, "uv.lock", "bun.lock")
	withChdir(t, dir)

	t.Cleanup(func() {
		detectFn = detection.DetectWithOptions
		evaluateFreshnessFn = freshness.EvaluateContext
		lookPath = exec.LookPath
	})
	detectFn = func(string, detection.Options) ([]detection.DetectionResult, error) {
		return []detection.DetectionResult{
			{
				Ecosystem:    detection.EcosystemPython,
				Managers:     []string{"uv"},
				MatchedFiles: []string{"uv.lock"},
			},
			{
				Ecosystem:    detection.EcosystemNode,
				Managers:     []string{"bun"},
				MatchedFiles: []string{"bun.lock"},
			},
		}, nil
	}
	evaluateFreshnessFn = func(context.Context, string, []detection.DetectionResult, state.FileState) ([]freshness.EcosystemDecision, error) {
		return []freshness.EcosystemDecision{
			{
				Ecosystem:        string(detection.EcosystemPython),
				StateKey:         "python",
				Decision:         freshness.DecisionUpdate,
				Reason:           "dependency lockfiles changed since last successful run",
				Lockfiles:        map[string]string{"uv.lock": "new"},
				LockfileMetadata: map[string]state.LockfileMetadata{"uv.lock": {Size: 1}},
			},
			{
				Ecosystem:        string(detection.EcosystemNode),
				StateKey:         "node",
				Decision:         freshness.DecisionUpdate,
				Reason:           "dependency lockfiles changed since last successful run",
				Lockfiles:        map[string]string{"bun.lock": "new"},
				LockfileMetadata: map[string]state.LockfileMetadata{"bun.lock": {Size: 1}},
			},
		}, nil
	}
	lookPath = func(string) (string, error) {
		return "", exec.ErrNotFound
	}

	var stdout bytes.Buffer
	var stderr bytes.Buffer
	cmd := newTestRootCmd()
	cmd.SetArgs([]string{"status"})
	cmd.SetOut(&stdout)
	cmd.SetErr(&stderr)

	if err := cmd.Execute(); err != nil {
		t.Fatalf("status command failed: %v (stderr=%q)", err, stderr.String())
	}

	out := stdout.String()
	if !strings.Contains(out, "run_status: blocked") {
		t.Fatalf("expected blocked run status, got %q", out)
	}
	if !strings.Contains(out, "run_reason: 2 ecosystems need updates but updates are blocked") {
		t.Fatalf("expected generic blocked run reason, got %q", out)
	}
	if !strings.Contains(out, "run_guidance: rerun with --allow-scripts, or set allow_scripts: true in config to allow Python installs") {
		t.Fatalf("expected allow-scripts guidance with mixed blockers, got %q", out)
	}
	if !strings.Contains(out, "install_reason: python manager uv can execute install/build code; rerun with --allow-scripts to allow") {
		t.Fatalf("expected python policy blocker reason, got %q", out)
	}
	if !strings.Contains(out, "install_reason: bun not found on PATH") {
		t.Fatalf("expected missing-manager blocker reason, got %q", out)
	}
	if stderr.Len() != 0 {
		t.Fatalf("expected no stderr output, got %q", stderr.String())
	}
}
