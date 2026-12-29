package changelog

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/docToolchain/Bausteinsicht/internal/diff"
	"github.com/docToolchain/Bausteinsicht/internal/model"
)

func fullChangelog() *Changelog {
	el := func(kind, title string) *model.Element {
		return &model.Element{Kind: kind, Title: title, Description: "d"}
	}
	return &Changelog{
		From: Reference{Ref: "v1", Date: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)},
		To:   Reference{Ref: "v2", Date: time.Date(2026, 2, 1, 0, 0, 0, 0, time.UTC)},
		Elements: ElementChanges{
			Added:   []diff.ElementChange{{ID: "a", ToBe: el("system", "A")}, {ID: "skipped"}},
			Removed: []diff.ElementChange{{ID: "r", AsIs: el("system", "R")}, {ID: "skipped"}},
			Changed: []diff.ElementChange{
				{ID: "c", AsIs: &model.Element{Kind: "k1", Title: "T1", Technology: "t1", Description: "d1", Status: "active"}, ToBe: &model.Element{Kind: "k2", Title: "T2", Technology: "t2", Description: "d2", Status: "archived"}},
				{ID: "skipped"},
			},
		},
		Relationships: RelationshipChanges{
			Added:   []diff.RelationshipChange{{From: "a", To: "b", ToBe: &model.Relationship{Label: "uses"}}, {From: "a", To: "c"}},
			Removed: []diff.RelationshipChange{{From: "x", To: "y", AsIs: &model.Relationship{Label: "old"}}, {From: "x", To: "z"}},
		},
	}
}

func TestRenderEveryKindOfEntry(t *testing.T) {
	cl := fullChangelog()
	md, adoc := RenderMarkdown(cl), RenderAsciiDoc(cl)
	for _, want := range []string{"**a**", "~~**r**~~", "title: \"T1\" → \"T2\"; kind: \"k1\" → \"k2\"; technology: \"t1\" → \"t2\"; description: changed; status: \"active\" → \"archived\"", "a → b (uses)", "~~x → y~~ (old)", "a → c", "~~x → z~~"} {
		if !strings.Contains(md, want) {
			t.Errorf("Markdown lacks %q:\n%s", want, md)
		}
	}
	if !strings.Contains(adoc, "[line-through]#x → y# (old)") || !strings.Contains(adoc, "v1 → v2 (2026-01-01 → 2026-02-01)") {
		t.Errorf("AsciiDoc:\n%s", adoc)
	}
	if strings.Contains(md, "skipped") {
		t.Error("changes without a side are not written")
	}
	js, err := RenderJSON(cl)
	if err != nil || !strings.Contains(js, `"ref": "v1"`) {
		t.Errorf("JSON: %v", err)
	}
	if got := renderElementChanges(model.Element{}, model.Element{}); got != "" {
		t.Errorf("nothing changed: %q", got)
	}
	empty := RenderMarkdown(&Changelog{From: Reference{Ref: "a"}, To: Reference{Ref: "b"}})
	if !strings.Contains(empty, "No architectural changes detected.") || !strings.Contains(empty, "a → b") {
		t.Errorf("an empty changelog:\n%s", empty)
	}
}

func TestExtractElementOrderOfOddText(t *testing.T) {
	for _, text := range []string{`not json`, `{}`, `{"specification": 5}`, `{"specification": {}}`, `{"specification": {"elements": 5}}`} {
		if got := extractElementOrder([]byte(text)); got != nil {
			t.Errorf("extractElementOrder(%q) = %v", text, got)
		}
	}
	if got := extractElementOrder([]byte(`{"specification": {"elements": {"a": {}}}}`)); len(got) != 1 || got[0] != "a" {
		t.Errorf("a kind: %v", got)
	}
}

func TestModelAtACommitThatCannotBeRead(t *testing.T) {
	dir := setupGitRepo(t)
	chdir(t, dir)
	commit := func(content string) string {
		if err := os.WriteFile(filepath.Join(dir, "architecture.jsonc"), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		gitIn(t, dir, "commit", "-q", "-am", "change")
		return gitIn(t, dir, "rev-parse", "HEAD")
	}
	for name, c := range map[string]struct{ content, want string }{
		"null":    {"null", "empty or null"},
		"empty":   {"  // only a comment\n", "empty or null"},
		"invalid": {`{"model": 5}`, "parsing model"},
	} {
		hash := commit(c.content)
		if _, err := loadModelFromGit("architecture.jsonc", hash); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestGitIsNotAvailable(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	if _, _, err := resolveGitRef("HEAD"); err == nil || !strings.Contains(err.Error(), "git not available") {
		t.Errorf("resolveGitRef: %v", err)
	}
	if _, err := loadModelFromGit("m.jsonc", "abc"); err == nil || !strings.Contains(err.Error(), "git not available") {
		t.Errorf("loadModelFromGit: %v", err)
	}
	if _, err := runGit("status"); err == nil || !strings.Contains(err.Error(), "git not available") {
		t.Errorf("runGit: %v", err)
	}
	if _, err := LoadModelAtGitRef("m.jsonc", "HEAD"); err == nil {
		t.Error("LoadModelAtGitRef")
	}
	if _, err := GetCommitInfo("HEAD"); err == nil {
		t.Error("GetCommitInfo")
	}
}

// fakeGit puts a program named git on the PATH that answers by its arguments.
func fakeGit(t *testing.T, script string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the stand-in is a shell script")
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "git"), []byte("#!/bin/sh\n"+script+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
}

func TestGitThatFailsAfterTheRefWasResolved(t *testing.T) {
	// rev-parse works; the date, the author or the message do not.
	for name, c := range map[string]struct{ script, want string }{
		"date fails":      {`case "$1" in rev-parse) echo abc123;; *) exit 1;; esac`, "failed to get commit date"},
		"date not number": {`case "$1" in rev-parse) echo abc123;; log) echo notanumber;; esac`, "failed to parse commit timestamp"},
		"author fails": {`case "$1" in rev-parse) echo abc123;; log) case "$4" in --format=%ct) echo 100;; --format=%an) exit 1;; esac;; esac
if [ "$1" = log ] && [ "$3" = "--format=%an" ]; then exit 1; fi`, ""},
	} {
		fakeGit(t, c.script)
		_, err := GetCommitInfo("HEAD")
		if c.want == "" {
			continue
		}
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestGitThatFailsOnAuthorAndMessage(t *testing.T) {
	// $3 is the format of the log call: %ct (date), %an (author), %s (message).
	fakeGit(t, `case "$1" in
rev-parse) echo abc123;;
log) case "$3" in
  --format=%ct) echo 100;;
  --format=%an) exit 1;;
  *) echo x;;
 esac;;
esac`)
	if _, err := GetCommitInfo("HEAD"); err == nil || !strings.Contains(err.Error(), "failed to get commit author") {
		t.Errorf("author: %v", err)
	}
	fakeGit(t, `case "$1" in
rev-parse) echo abc123;;
log) case "$3" in
  --format=%ct) echo 100;;
  --format=%an) echo someone;;
  *) exit 1;;
 esac;;
esac`)
	if _, err := GetCommitInfo("HEAD"); err == nil || !strings.Contains(err.Error(), "failed to get commit message") {
		t.Errorf("message: %v", err)
	}
}

func TestRunGitFailureWithoutAMessage(t *testing.T) {
	fakeGit(t, `exit 3`)
	if _, err := runGit("anything"); err == nil || !strings.Contains(err.Error(), "exit status 3") {
		t.Errorf("a failure without a message returns the exit error: %v", err)
	}
}

func TestSmallChangelogHelpers(t *testing.T) {
	// A model that is not there gives an empty snapshot.
	snap := modelToSnapshot(nil)
	if snap.Elements == nil || snap.Relationships == nil || len(snap.Elements) != 0 {
		t.Errorf("empty snapshot: %+v", snap)
	}
	rels := []diff.RelationshipChange{{From: "a", Type: diff.ChangeAdded}, {From: "b", Type: diff.ChangeRemoved}}
	if got := filterRelationshipsByType(rels, diff.ChangeRemoved); len(got) != 1 || got[0].From != "b" {
		t.Errorf("filter by type: %v", got)
	}
	// Filtering by kind looks at the new side, then the old one; a change with neither has no kind.
	ec := ElementChanges{Added: []diff.ElementChange{
		{ID: "n", ToBe: &model.Element{Kind: "k"}},
		{ID: "o", AsIs: &model.Element{Kind: "k"}},
		{ID: "none"},
		{ID: "other", ToBe: &model.Element{Kind: "x"}},
	}}
	if got := ec.FilterByKind("k"); len(got.Added) != 2 {
		t.Errorf("by kind: %v", got.Added)
	}
	if got := ec.FilterByKind(""); len(got.Added) != 1 || got.Added[0].ID != "none" {
		t.Errorf("a change without a kind has the empty kind: %v", got.Added)
	}
}

func TestRenderJSONWithATimeThatJSONCannotWrite(t *testing.T) {
	// time.Parse accepts the offset +24:00, json.Marshal refuses it.
	date, err := time.Parse(time.RFC3339, "2026-01-01T00:00:00+24:00")
	if err != nil {
		t.Skip("this Go version rejects the offset already:", err)
	}
	cl := &Changelog{From: Reference{Ref: "a", Date: date}, To: Reference{Ref: "b"}}
	if out, err := RenderJSON(cl); err == nil || out != "" {
		t.Errorf("an error, not empty output with success: %q %v", out, err)
	}
}
