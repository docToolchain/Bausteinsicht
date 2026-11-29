package e2e

import (
	"strings"
	"testing"
)

// TestWorkspaceConfigurationUnknownKeys (#805): a misspelt key of the workspace
// configuration used to be dropped without a word; `depthh` imported the whole
// subtree instead of a black box and `validate` said "valid".
func TestWorkspaceConfigurationUnknownKeys(t *testing.T) {
	bin := buildBinary(t)
	const typos = `{
  "workspace": { "name": "l", "allowedHost": ["x"] },
  "models": [ { "id": "a", "path": "a.jsonc", "elements": ["shop"], "depthh": 1 } ]
}`
	dir, cfg := writeWorkspace(t, typos)

	out, code := runCLIAllowFail(t, bin, dir, "workspace", "validate", cfg)
	if code != 2 {
		t.Fatalf("validate exit code %d, want 2:\n%s", code, out)
	}
	for _, want := range []string{`unknown`, `"depthh"`, `did you mean "depth"`, `"allowedHost"`, `did you mean "allowedHosts"`} {
		if !strings.Contains(out, want) {
			t.Errorf("validate output lacks %q:\n%s", want, out)
		}
	}

	// list and merge go on, but say what they ignore.
	stdout, stderr, code := runCLISplit(t, bin, dir, "workspace", "merge", cfg, "out.jsonc")
	if code != 0 {
		t.Fatalf("merge exit code %d:\n%s%s", code, stdout, stderr)
	}
	if !strings.Contains(stderr, `"depthh"`) || !strings.Contains(stderr, "warning") {
		t.Errorf("merge must warn on stderr about the unknown key:\n%s", stderr)
	}
}

// TestWorkspaceConfigurationIsJSONC (#805): the specification shows the
// configuration with comments; a configuration copied from it must load.
func TestWorkspaceConfigurationIsJSONC(t *testing.T) {
	bin := buildBinary(t)
	dir, cfg := writeWorkspace(t, `{
  // the workspace of the landscape
  "workspace": { "name": "l" },
  "models": [
    { "id": "a", "path": "a.jsonc" }, // team A
    { "id": "b", "path": "b.jsonc", },
  ],
}`)
	if out, code := runCLIAllowFail(t, bin, dir, "workspace", "validate", cfg); code != 0 || strings.Contains(out, "unknown") {
		t.Errorf("validate: exit %d\n%s", code, out)
	}
	if out := runCLI(t, bin, dir, "workspace", "list", cfg); !strings.Contains(out, "ID: a") || !strings.Contains(out, "ID: b") {
		t.Errorf("list:\n%s", out)
	}
}

// TestWorkspaceBranchSourceWarns (#805): a remote source on a branch is not
// pinned by its URL; the lock hash is the pin, but the user is told.
func TestWorkspaceBranchSourceWarns(t *testing.T) {
	bin := buildBinary(t)
	for _, c := range []struct {
		url  string
		warn bool
	}{
		{"https://raw.githubusercontent.com/o/r/main/architecture.jsonc", true},
		{"https://raw.githubusercontent.com/o/r/refs/heads/dev/architecture.jsonc", true},
		{"https://raw.githubusercontent.com/o/r/v1.4.0/architecture.jsonc", false},
		{"https://raw.githubusercontent.com/o/r/0123456789abcdef0123456789abcdef01234567/architecture.jsonc", false},
	} {
		dir, cfg := writeWorkspace(t, `{
  "workspace": { "name": "l", "allowedHosts": ["raw.githubusercontent.com"] },
  "models": [ { "id": "r", "source": "`+c.url+`" } ]
}`)
		out, _ := runCLIAllowFail(t, bin, dir, "workspace", "validate", cfg)
		if got := strings.Contains(out, "not pinned"); got != c.warn {
			t.Errorf("%s: warning = %v, want %v:\n%s", c.url, got, c.warn, out)
		}
	}
}
