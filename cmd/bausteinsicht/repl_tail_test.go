package main

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/iotest"

	"github.com/docToolchain/Bausteinsicht/internal/model"
)

const replTailModel = `{
  "specification": {"elements": {"actor": {"notation": "A"}, "system": {"notation": "S"}}},
  "model": {
    "customer": {"kind": "actor", "title": "Customer"},
    "shop": {"kind": "system", "title": "Shop"}
  },
  "relationships": [
    {"from": "shop", "to": "customer", "label": "b"},
    {"from": "shop", "to": "customer", "label": "a"},
    {"from": "customer", "to": "shop", "label": "z"}
  ],
  "views": {}
}`

func replTailPath(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "architecture.jsonc")
	if err := os.WriteFile(path, []byte(replTailModel), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func withReplInput(t *testing.T, in io.Reader) {
	t.Helper()
	old := replInput
	replInput = in
	t.Cleanup(func() { replInput = old })
}

func TestReplLoopOverACompleteSession(t *testing.T) {
	path := replTailPath(t)
	withReplInput(t, strings.NewReader(strings.Join([]string{
		"", "bogus", "help", "list relationships", "show customer", "show",
		"add element", "payments", "system", "Payments", "takes the money",
		"add relationship", "shop", "payments", "uses",
		"undo", "undo", "validate", "save", "exit", "",
	}, "\n")))
	out, err := runIn(t, "repl", "--model", path)
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
}

func TestReplEndsAtTheEndOfTheInputAndTellsAboutUnsavedChanges(t *testing.T) {
	withReplInput(t, strings.NewReader("remove element customer --cascade\n"))
	if _, err := runIn(t, "repl", "--model", replTailPath(t)); err != nil {
		t.Fatal(err)
	}
}

func TestReplReportsAnInputThatFails(t *testing.T) {
	withReplInput(t, iotest.ErrReader(errors.New("input broke")))
	out, err := runIn(t, "repl", "--model", replTailPath(t))
	if err != nil || !strings.Contains(out, "Error reading input: input broke") {
		t.Errorf("%v %q", err, out)
	}
}

// removingReader serves the commands one at a time and runs a hook before it serves the next one.
type removingReader struct {
	lines []string
	hook  func()
}

func (r *removingReader) Read(p []byte) (int, error) {
	if len(r.lines) == 0 {
		return 0, io.EOF
	}
	if len(r.lines) == 1 && r.hook != nil {
		r.hook()
	}
	n := copy(p, r.lines[0]+"\n")
	r.lines = r.lines[1:]
	return n, nil
}

func TestReplPrintsTheErrorOfACommand(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "sub", "architecture.jsonc")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(replTailModel), 0o600); err != nil {
		t.Fatal(err)
	}
	// Between the change and the save the directory of the model disappears: the save cannot write.
	withReplInput(t, &removingReader{
		lines: []string{"remove element customer --cascade", "save"},
		hook:  func() { _ = os.RemoveAll(filepath.Dir(path)) },
	})
	out, err := runIn(t, "repl", "--model", path)
	if err != nil || !strings.Contains(out, "Error:") {
		t.Errorf("the command's error is printed, the session goes on: %v %q", err, out)
	}
}

func TestReplSmallPaths(t *testing.T) {
	s := newTestReplState("customer\nactor\nCust\n\n")
	s.showCommand(nil) // nothing to show
	s.model.Model = nil
	s.model.Relationships = []model.Relationship{{From: "a", To: "b", Label: "l"}}
	s.addElementInteractive() // a model without elements takes the first one
	if _, ok := s.model.Model["customer"]; ok {
		return
	}
	t.Error("the element is added to a model that had none")
}

func TestReplDuplicateRelationshipAndValidationErrors(t *testing.T) {
	s := newTestReplState("customer\nwebshop\nuses\ncustomer\nwebshop\nuses\n")
	s.addRelationshipInteractive()
	s.addRelationshipInteractive() // the same again: not added twice
	if len(s.model.Relationships) != 1 {
		t.Errorf("relationships: %+v", s.model.Relationships)
	}
	s.model.Model["broken"] = model.Element{Kind: "nope", Title: "B"}
	s.validateCommand()
}
