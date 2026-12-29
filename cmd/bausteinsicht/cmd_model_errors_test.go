package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/docToolchain/Bausteinsicht/internal/model"
)

// modelCommands are commands that read the model; each must report a model that
// cannot be found, cannot be parsed, or is nested deeper than allowed.
var modelCommands = map[string][]string{
	"add element":       {"add", "element", "--id", "x", "--kind", "k", "--title", "T"},
	"add from-pattern":  {"add", "add-from-pattern", "microservice", "--prefix", "p"},
	"add relationship":  {"add", "relationship", "--from", "a", "--to", "b"},
	"add view":          {"add", "view", "v", "--include", "a"},
	"add pattern list":  {"add", "pattern", "list"},
	"adr list":          {"adr", "list"},
	"adr show":          {"adr", "show", "ADR-001"},
	"diff":              {"diff"},
	"export":            {"export", "--no-validate"},
	"export-diagram":    {"export-diagram", "--no-validate"},
	"export-sequence":   {"export-sequence", "--no-validate"},
	"export-table":      {"export-table", "--no-validate"},
	"find":              {"find", "x"},
	"generate-template": {"generate-template"},
	"graph":             {"graph"},
	"repl":              {"repl"},
	"health":            {"health"},
	"lint":              {"lint"},
	"overlay apply":     {"overlay", "apply", "--metrics", "m.json", "--metric", "x"},
	"overlay list":      {"overlay", "list", "--metrics", "m.json"},
	"show":              {"show", "x"},
	"stale":             {"stale"},
	"snapshot diff":     {"snapshot", "diff"},
	"snapshot save":     {"snapshot", "save"},
	"status":            {"status"},
}

func runIn(t *testing.T, args ...string) (string, error) {
	t.Helper()
	cmd := NewRootCmd()
	buf := new(bytes.Buffer)
	cmd.SetOut(buf)
	cmd.SetErr(buf)
	cmd.SetArgs(args)
	err := cmd.Execute()
	return buf.String(), err
}

func TestModelCommandsReportAModelThatCannotBeRead(t *testing.T) {
	broken := filepath.Join(t.TempDir(), "broken.jsonc")
	if err := os.WriteFile(broken, []byte("{ not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	for name, args := range modelCommands {
		t.Run(name+" with a broken model", func(t *testing.T) {
			if _, err := runIn(t, append(args, "--model", broken)...); err == nil {
				t.Error("a model that does not parse is an error")
			}
		})
		t.Run(name+" without a model", func(t *testing.T) {
			t.Chdir(t.TempDir())
			if _, err := runIn(t, args...); err == nil {
				t.Error("no model in the directory is an error")
			}
		})
	}
}

func TestCommandsReportAModelThatIsTooDeep(t *testing.T) {
	deep := "{}"
	for i := 0; i < model.MaxElementDepth+2; i++ {
		deep = `{"kind":"k","title":"n","children":{"c":` + deep + `}}`
	}
	src := `{"specification":{"elements":{"k":{"notation":"K"}}},"model":{"root":` + deep + `},"views":{},"dynamicViews":[{"key":"d","title":"D","steps":[{"from":"root","to":"root","description":"x"}]}]}`
	path := filepath.Join(t.TempDir(), "deep.jsonc")
	if err := os.WriteFile(path, []byte(src), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"show", "root"}, {"export-sequence", "--no-validate"}, {"status"}, {"stale"}} {
		out, err := runIn(t, append(args, "--model", path)...)
		if err == nil || !strings.Contains(err.Error(), "depth") {
			t.Errorf("%v: %v %.200q", args, err, out)
		}
	}
}
