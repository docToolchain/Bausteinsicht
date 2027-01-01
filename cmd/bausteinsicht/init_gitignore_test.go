package main

import (
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// runInitJSON runs "init --format json" in a fresh temporary directory, after
// prepare has had the chance to put files there, and returns the parsed output.
func runInitJSON(t *testing.T, prepare func(dir string)) (string, map[string]interface{}) {
	t.Helper()
	dir := t.TempDir()
	if prepare != nil {
		prepare(dir)
	}
	origDir, _ := os.Getwd()
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(origDir) })

	oldStdout := os.Stdout
	r, w, _ := os.Pipe()
	os.Stdout = w
	cmd := NewRootCmd()
	cmd.SetArgs([]string{"init", "--format", "json"})
	err := cmd.Execute()
	_ = w.Close()
	os.Stdout = oldStdout
	if err != nil {
		t.Fatalf("init failed: %v", err)
	}
	out, _ := io.ReadAll(r)
	var result map[string]interface{}
	if err := json.Unmarshal([]byte(strings.TrimSpace(string(out))), &result); err != nil {
		t.Fatalf("invalid JSON output: %v\noutput: %s", err, out)
	}
	return dir, result
}

func readGitignore(t *testing.T, dir string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(dir, ".gitignore")) // #nosec G304 -- test temp dir
	if err != nil {
		t.Fatalf("reading .gitignore: %v", err)
	}
	return string(data)
}

func hasLine(content, line string) bool {
	for _, l := range strings.Split(content, "\n") {
		if strings.TrimSpace(l) == line {
			return true
		}
	}
	return false
}

func TestInitCreatesGitignoreForLockFile(t *testing.T) {
	dir, result := runInitJSON(t, nil)
	if result["gitignore"] != "created" {
		t.Errorf("gitignore = %v, want created", result["gitignore"])
	}
	if got := readGitignore(t, dir); !hasLine(got, "*.jsonc.lock") {
		t.Errorf(".gitignore does not ignore the lock file:\n%s", got)
	}
}

func TestInitExtendsExistingGitignore(t *testing.T) {
	dir, result := runInitJSON(t, func(dir string) {
		// No newline at the end, so the pattern must not be glued to the last line.
		if err := os.WriteFile(filepath.Join(dir, ".gitignore"), []byte("node_modules/\n*.log"), 0o600); err != nil {
			t.Fatal(err)
		}
	})
	if result["gitignore"] != "updated" {
		t.Errorf("gitignore = %v, want updated", result["gitignore"])
	}
	got := readGitignore(t, dir)
	if !strings.HasPrefix(got, "node_modules/\n*.log\n") {
		t.Errorf("existing entries were not kept as they were:\n%s", got)
	}
	if !hasLine(got, "*.jsonc.lock") {
		t.Errorf(".gitignore does not ignore the lock file:\n%s", got)
	}
}

func TestInitLeavesGitignoreThatAlreadyIgnoresLocks(t *testing.T) {
	const content = "dist/\n*.jsonc.lock  \n"
	dir, result := runInitJSON(t, func(dir string) {
		if err := os.WriteFile(filepath.Join(dir, ".gitignore"), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	})
	if result["gitignore"] != "unchanged" {
		t.Errorf("gitignore = %v, want unchanged", result["gitignore"])
	}
	if got := readGitignore(t, dir); got != content {
		t.Errorf(".gitignore changed:\n%q\nwant\n%q", got, content)
	}
}

func TestInitAppendsWhenExistingPatternHasLeadingSpaces(t *testing.T) {
	// Git keeps leading spaces as part of the pattern, so "  *.jsonc.lock" ignores nothing.
	const content = "dist/\n  *.jsonc.lock\n"
	dir, result := runInitJSON(t, func(dir string) {
		if err := os.WriteFile(filepath.Join(dir, ".gitignore"), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	})
	if result["gitignore"] != "updated" {
		t.Errorf("gitignore = %v, want updated", result["gitignore"])
	}
	if got := readGitignore(t, dir); !strings.HasSuffix(got, "\n*.jsonc.lock\n") {
		t.Errorf("rule not appended:\n%q", got)
	}
}

func TestInitAppendsWhenLaterRuleReincludesLock(t *testing.T) {
	const content = "*.jsonc.lock\n!architecture.jsonc.lock\n"
	dir, result := runInitJSON(t, func(dir string) {
		if err := os.WriteFile(filepath.Join(dir, ".gitignore"), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	})
	if result["gitignore"] != "updated" {
		t.Errorf("gitignore = %v, want updated", result["gitignore"])
	}
	if got := readGitignore(t, dir); !strings.HasSuffix(got, "*.jsonc.lock\n") || got == content {
		t.Errorf("rule not appended after the exception:\n%q", got)
	}
}

func TestInitGitignoreFailureLeavesNoProjectFiles(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, ".gitignore"), 0o700); err != nil {
		t.Fatal(err)
	}
	origDir, _ := os.Getwd()
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(origDir) })
	cmd := NewRootCmd()
	cmd.SetArgs([]string{"init"})
	cmd.SetOut(io.Discard)
	cmd.SetErr(io.Discard)
	if err := cmd.Execute(); err == nil {
		t.Fatal("init succeeded although .gitignore is a directory")
	}
	for _, name := range []string{defaultModelFile, defaultDrawioFile, defaultTemplFile, defaultSyncState} {
		if _, err := os.Stat(name); err == nil {
			t.Errorf("%s was written before the .gitignore step failed", name)
		}
	}
}

func TestInitTreatsAnchoredAndRecursiveLockRulesAsIgnored(t *testing.T) {
	for _, rule := range []string{"/*.jsonc.lock", "**/*.jsonc.lock"} {
		content := "dist/\n" + rule + "\n"
		dir, result := runInitJSON(t, func(dir string) {
			if err := os.WriteFile(filepath.Join(dir, ".gitignore"), []byte(content), 0o600); err != nil {
				t.Fatal(err)
			}
		})
		if result["gitignore"] != "unchanged" {
			t.Errorf("%s: gitignore = %v, want unchanged", rule, result["gitignore"])
		}
		if got := readGitignore(t, dir); got != content {
			t.Errorf("%s: .gitignore changed:\n%q", rule, got)
		}
	}
}

func TestInitAppendsWhenExistingPatternEndsInATab(t *testing.T) {
	// Git keeps a trailing tab as part of the pattern, so it does not match the lock file.
	const content = "dist/\n*.jsonc.lock\t\n"
	dir, result := runInitJSON(t, func(dir string) {
		if err := os.WriteFile(filepath.Join(dir, ".gitignore"), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	})
	if result["gitignore"] != "updated" {
		t.Errorf("gitignore = %v, want updated", result["gitignore"])
	}
	if got := readGitignore(t, dir); !strings.HasSuffix(got, "\n*.jsonc.lock\n") {
		t.Errorf("rule not appended:\n%q", got)
	}
}

func TestLockIgnorePatternSparesWorkspaceLock(t *testing.T) {
	for name, want := range map[string]bool{
		"architecture.jsonc.lock": true,  // model lock (internal/model/lock.go)
		"landscape.jsonc.lock":    true,  // model lock of another model
		"bausteinsicht.lock":      false, // workspace pins: commit this one
		".bausteinsicht-sync":     false, // sync state: commit this one
	} {
		got, err := filepath.Match(lockIgnorePattern, name)
		if err != nil {
			t.Fatal(err)
		}
		if got != want {
			t.Errorf("%s matched by %s = %v, want %v", name, lockIgnorePattern, got, want)
		}
	}
}

// The scenario from #869: init, then sync, and git status must not offer the
// lock file for committing.
func TestInitThenSyncLeavesNoUntrackedLockFile(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	dir, _ := runInitJSON(t, func(dir string) {
		out, err := exec.Command("git", "-C", dir, "init", "-q").CombinedOutput() // #nosec G204 -- test
		if err != nil {
			t.Fatalf("git init: %v: %s", err, out)
		}
	})
	cmd := NewRootCmd()
	cmd.SetOut(io.Discard)
	cmd.SetArgs([]string{"sync"})
	oldStdout := os.Stdout
	devnull, _ := os.Open(os.DevNull)
	os.Stdout = devnull
	err := cmd.Execute()
	os.Stdout = oldStdout
	_ = devnull.Close()
	if err != nil {
		t.Fatalf("sync failed: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "architecture.jsonc.lock")); err != nil {
		t.Fatalf("expected sync to leave the lock file: %v", err)
	}
	out, err := exec.Command("git", "-C", dir, "status", "--porcelain", "--untracked-files=all").CombinedOutput() // #nosec G204 -- test
	if err != nil {
		t.Fatalf("git status: %v: %s", err, out)
	}
	if strings.Contains(string(out), ".lock") {
		t.Errorf("git status still lists the lock file:\n%s", out)
	}
	if !strings.Contains(string(out), ".bausteinsicht-sync") {
		t.Errorf("git status should still offer .bausteinsicht-sync for committing:\n%s", out)
	}
}
