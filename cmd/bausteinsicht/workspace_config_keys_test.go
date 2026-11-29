package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// #805: validate fails on unknown keys of the configuration; list, merge and
// fetch say so on stderr and go on; a source on a branch is warned about by all.
func TestWorkspaceCommandsReportDoubtfulConfiguration(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "a.jsonc"), []byte(fetchTestModel), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg := filepath.Join(dir, "ws.jsonc")
	config := `{
  // typo in "allowedHosts" and "depth"
  "workspace": { "name": "l", "allowedHost": ["x"] },
  "models": [ { "id": "a", "path": "a.jsonc", "depthh": 1 } ]
}`
	if err := os.WriteFile(cfg, []byte(config), 0o600); err != nil {
		t.Fatal(err)
	}

	out, err := runWorkspaceCmd(t, "validate", cfg)
	if err == nil || exitCodeOf(t, err) != 2 {
		t.Fatalf("validate must fail with exit code 2, got %v", err)
	}
	for _, want := range []string{`"depthh"`, `did you mean "depth"`, `"allowedHost"`} {
		if !strings.Contains(out, want) {
			t.Errorf("validate output lacks %q:\n%s", want, out)
		}
	}

	out, err = runWorkspaceCmd(t, "list", cfg)
	if err != nil || !strings.Contains(out, "warning") || !strings.Contains(out, `"depthh"`) {
		t.Errorf("list must warn and go on: %v\n%s", err, out)
	}
	out, err = runWorkspaceCmd(t, "merge", cfg, filepath.Join(dir, "out.jsonc"))
	if err != nil || !strings.Contains(out, `"depthh"`) {
		t.Errorf("merge must warn and go on: %v\n%s", err, out)
	}

	// A source on a branch: the warning comes before the "not locked" error.
	branch := filepath.Join(dir, "branch.jsonc")
	if err := os.WriteFile(branch, []byte(`{"workspace":{"name":"l","allowedHosts":["raw.githubusercontent.com"]},
  "models":[{"id":"r","source":"https://raw.githubusercontent.com/o/r/main/m.jsonc"}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, sub := range []string{"validate", "list"} { // not "fetch": it would use the network
		out, _ = runWorkspaceCmd(t, sub, branch)
		if !strings.Contains(out, "not pinned by a tag or commit") {
			t.Errorf("%s: no warning about the branch source:\n%s", sub, out)
		}
	}
}
