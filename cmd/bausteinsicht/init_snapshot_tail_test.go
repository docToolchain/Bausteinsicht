package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/docToolchain/Bausteinsicht/internal/model"
	"github.com/docToolchain/Bausteinsicht/internal/snapshot"
)

func TestInitFailsAtEveryFileItWrites(t *testing.T) {
	for _, name := range []string{"architecture.jsonc", "template.drawio", ".bausteinsicht-sync"} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			t.Chdir(dir)
			if name == ".bausteinsicht-sync" {
				// A directory in the place of the state file cannot be replaced by it.
				if err := os.Mkdir(name, 0o755); err != nil {
					t.Fatal(err)
				}
			} else if err := os.Symlink(filepath.Join(dir, "no", "such", "dir", name), name); err != nil {
				t.Skip("no symlinks here:", err)
			}
			if _, err := runIn(t, "init"); err == nil {
				t.Errorf("init must fail when %s cannot be written", name)
			}
		})
	}
}

func TestInitWithGeneratedTemplateAsJSON(t *testing.T) {
	t.Chdir(t.TempDir())
	if out, err := runIn(t, "init", "--generate-template", "--format", "json"); err != nil {
		t.Errorf("%v %q", err, out)
	}
}

func TestSnapshotDiffOfEveryKindOfChange(t *testing.T) {
	m1 := &model.BausteinsichtModel{
		Model: map[string]model.Element{
			"keep":   {Title: "Keep", Kind: "a", Description: "d", Technology: "t", Status: "design"},
			"gone":   {Title: "Gone", Kind: "a"},
			"parent": {Title: "P", Kind: "a", Children: map[string]model.Element{"kid": {Title: "K", Kind: "a"}}},
		},
		Relationships: []model.Relationship{{From: "keep", To: "gone", Label: "old"}, {From: "keep", To: "parent"}},
	}
	m2 := &model.BausteinsichtModel{
		Model: map[string]model.Element{
			"keep":   {Title: "Keep2", Kind: "b", Description: "d2", Technology: "t2", Status: "deployed"},
			"new":    {Title: "New", Kind: "a"},
			"parent": {Title: "P", Kind: "a", Children: map[string]model.Element{"kid": {Title: "K", Kind: "a"}}},
		},
		Relationships: []model.Relationship{{From: "keep", To: "parent"}, {From: "new", To: "keep", Label: "added"}},
	}
	d := diffModels(m1, m2)
	text := formatDiffText(d)
	for _, want := range []string{
		"- gone", "+ new", `title: "Keep" → "Keep2"`, `kind: "a" → "b"`, `description: "d" → "d2"`,
		`technology: "t" → "t2"`, `status: "design" → "deployed"`,
		"Added Relationships (1):", "+ new → keep (added)", "Removed Relationships (1):", "- keep → gone (old)",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("missing %q in:\n%s", want, text)
		}
	}
}

func TestSnapshotDiffCommandFailures(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	manager := snapshot.NewManager(".")
	snap := snapshot.NewSnapshot("one", &model.BausteinsichtModel{Model: map[string]model.Element{"a": {Title: "A", Kind: "k"}}})
	if err := manager.Save(snap); err != nil {
		t.Fatal(err)
	}
	// Against the current model: missing file, then a broken one.
	if _, err := runIn(t, "snapshot", "diff", snap.ID, "--model", "missing.jsonc"); err == nil {
		t.Error("the current model is missing")
	}
	// A snapshot that cannot be loaded.
	files, _ := filepath.Glob(filepath.Join(".bausteinsicht-snapshots", "*"+snap.ID+"*"))
	if len(files) == 0 {
		t.Fatal("snapshot file not found")
	}
	if err := os.WriteFile(files[0], []byte("garbage"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := runIn(t, "snapshot", "diff", snap.ID, snap.ID); err == nil {
		t.Error("a snapshot that does not parse")
	}
	// JSON output of a diff.
	var buf bytes.Buffer
	cmd := newSnapshotDiffCmd()
	cmd.SetOut(&buf)
	if err := writeDiffOutput(cmd, &ModelDiff{}, "json"); err != nil || !strings.Contains(buf.String(), "{") {
		t.Errorf("%v %q", err, buf.String())
	}
}
