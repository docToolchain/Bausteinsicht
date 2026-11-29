package workspace

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeConfig(t *testing.T, content string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "ws.jsonc")
	if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

// #805: comments and trailing commas, a $schema key and every key of the types
// are accepted; misspelt keys are reported with the nearest field.
func TestLoadConfigJSONCAndUnknownKeys(t *testing.T) {
	cfg, err := LoadConfig(writeConfig(t, `{
  "$schema": "ws.schema.json",
  // comment
  "workspace": { "name": "l", "allowedHosts": ["h"], },
  "models": [ { "id": "a", "path": "a.jsonc", "elements": ["x"], "depth": 1, "prefix": "p" }, ],
  "crossModelRelationships": [ { "id": "r", "from": "a:x", "to": "b:y", "label": "l", "kind": "uses", "description": "d" } ],
  "views": { "v": { "title": "V", "include-from": ["a"], "include-kinds": ["k"], "exclude-kinds": ["e"], "layout": "grid", "description": "d" } },
}`))
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.UnknownKeys) != 0 {
		t.Errorf("a correct configuration has no unknown keys: %v", cfg.UnknownKeys)
	}
	if cfg.Schema != "ws.schema.json" || len(cfg.Models) != 1 {
		t.Errorf("config = %+v", cfg)
	}

	cfg, err = LoadConfig(writeConfig(t, `{"workspace":{"name":"l","allowedHost":["x"]},"models":[{"id":"a","path":"a","depthh":1}],"view":{}}`))
	if err != nil {
		t.Fatal(err)
	}
	joined := strings.Join(cfg.UnknownKeys, "\n")
	for _, want := range []string{`"allowedHost"`, `did you mean "allowedHosts"`, `"depthh"`, `did you mean "depth"`, `"view"`, "models[0]"} {
		if !strings.Contains(joined, want) {
			t.Errorf("unknown keys lack %q:\n%s", want, joined)
		}
	}
}

func TestSourceWarnings(t *testing.T) {
	cfg := &Config{Models: []ModelRef{
		{ID: "local", Path: "a.jsonc"},
		{ID: "main", Source: "https://h.example/o/r/main/m.jsonc"},
		{ID: "head", Source: "https://h.example/o/r/refs/heads/x/m.jsonc"},
		{ID: "tag", Source: "https://h.example/o/r/v1.4.0/m.jsonc"},
		{ID: "sha", Source: "https://h.example/o/r/0123456789abcdef0123456789abcdef01234567/m.jsonc"},
		{ID: "bad", Source: "://nope"},
	}}
	warns := SourceWarnings(cfg)
	if len(warns) != 2 || !strings.Contains(warns[0], `"main"`) || !strings.Contains(warns[1], `"head"`) {
		t.Fatalf("warnings = %v", warns)
	}
	if !strings.Contains(warns[0], "not pinned") || !strings.Contains(warns[0], LockFileName) {
		t.Errorf("the warning must say what is wrong and what pins: %s", warns[0])
	}
}
