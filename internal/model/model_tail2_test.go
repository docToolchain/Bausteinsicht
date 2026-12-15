package model

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

type fakeTemp struct {
	chmodErr, writeErr, closeErr error
	closed                       bool
}

func (f *fakeTemp) Chmod(os.FileMode) error     { return f.chmodErr }
func (f *fakeTemp) Write(p []byte) (int, error) { return len(p), f.writeErr }
func (f *fakeTemp) Close() error                { f.closed = true; return f.closeErr }

func TestFillTempReportsEveryFailure(t *testing.T) {
	boom := errors.New("boom")
	for name, c := range map[string]struct {
		f        *fakeTemp
		replaces bool
		want     string
	}{
		"chmod": {&fakeTemp{chmodErr: boom}, true, "setting the mode"},
		"write": {&fakeTemp{writeErr: boom}, false, "writing temp file"},
		"close": {&fakeTemp{closeErr: boom}, false, "closing temp file"},
		"ok":    {&fakeTemp{}, true, ""},
	} {
		err := fillTemp(c.f, 0o600, c.replaces, []byte("x"))
		if c.want == "" {
			if err != nil {
				t.Errorf("%s: %v", name, err)
			}
			continue
		}
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v", name, err)
		}
		if !c.f.closed && name != "chmod" {
			t.Errorf("%s: the file is closed", name)
		}
	}
}

func TestWriteFileAtomicRemovesTheTempFileWhenTheRenameFails(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "target")
	if err := os.Mkdir(target, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := WriteFileAtomic(target, ".tmp-*", []byte("x")); err == nil {
		t.Fatal("a directory cannot be replaced by a file")
	}
	if left, _ := filepath.Glob(filepath.Join(dir, ".tmp-*")); len(left) != 0 {
		t.Errorf("the temp file is removed: %v", left)
	}
}

func TestLockModelErrors(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("a working directory cannot be removed on Windows")
	}
	dir := t.TempDir()
	// A relative path cannot be made absolute without a working directory.
	old, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	gone := filepath.Join(dir, "gone")
	if err := os.Mkdir(gone, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(gone); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = os.Chdir(old) }()
	if err := os.Remove(gone); err != nil {
		t.Skip("the working directory cannot be removed here")
	}
	if _, err := LockModel("model.jsonc"); err == nil || !strings.Contains(err.Error(), "locking model") {
		t.Errorf("a relative path without a working directory: %v", err)
	}
	_ = os.Chdir(old)

	// The lock file path is a directory: refused before it is opened.
	model := filepath.Join(dir, "m.jsonc")
	if err := os.Mkdir(model+lockSuffix, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := LockModel(model); err == nil || !strings.Contains(err.Error(), "not a regular file") {
		t.Errorf("a directory as the lock file: %v", err)
	}
}

func TestMustBeTheRegularFile_OtherFileAndClosedFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "lock")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := mustBeTheRegularFile(f, path); err != nil {
		t.Errorf("the file it names: %v", err)
	}
	// The path now names another file: not the one that was opened.
	other := filepath.Join(dir, "other")
	if err := os.WriteFile(other, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := mustBeTheRegularFile(f, other); err == nil || !strings.Contains(err.Error(), "not a regular file") {
		t.Errorf("another file: %v", err)
	}
	// A closed file cannot be examined.
	closed, _ := os.Create(filepath.Join(dir, "closed"))
	_ = closed.Close()
	if err := mustBeTheRegularFile(closed, path); err == nil {
		t.Error("a closed file is an error")
	}
}

func TestPatternExpansionAndMatching(t *testing.T) {
	p := PatternDefinition{
		Elements: []PatternElement{{ID: "{base}", Kind: "container", Title: "{Title}", Children: []PatternElement{{ID: "db", Kind: "container", Title: "DB"}}}},
		Relationships: []PatternRelationship{
			{ID: "{base}-reads", From: "{base}", To: "{base}.db", Label: "reads {BASE}", Kind: "uses", Description: "d {base}"},
		},
	}
	elems, rels, err := ExpandPattern(p, "pay", "") // no title: the base ID is the title
	if err != nil || len(elems) != 1 || elems[0].Title != "Pay" && elems[0].Title != "pay" || len(rels) != 1 || rels[0].Label != "reads PAY" || rels[0].Description != "d pay" {
		t.Errorf("expanded: %+v %+v %v", elems, rels, err)
	}
	ids, relIDs, err := ExpandPatternIDs(p, "pay")
	if err != nil || strings.Join(ids, ",") != "pay,db" || strings.Join(relIDs, ",") != "pay-reads" {
		t.Errorf("IDs: %v %v %v", ids, relIDs, err)
	}

	flat := map[string]*Element{"a": {}, "a.b": {}, "a.b.c": {}, "d": {}}
	for pattern, want := range map[string]string{"**": "a,a.b,a.b.c,d", "*": "a,d", "a.**": "a.b,a.b.c", "a.*": "a.b", "a.b": "a.b", "zzz": ""} {
		got := MatchPattern(flat, pattern)
		sortStrings(got)
		if strings.Join(got, ",") != want {
			t.Errorf("MatchPattern(%q) = %v, want %s", pattern, got, want)
		}
	}
}

func sortStrings(s []string) {
	for i := range s {
		for j := i + 1; j < len(s); j++ {
			if s[j] < s[i] {
				s[i], s[j] = s[j], s[i]
			}
		}
	}
}

func TestSmallModelHelpers(t *testing.T) {
	m := &BausteinsichtModel{}
	if err := m.AddSpecificationRelationship("uses", RelationshipKind{Notation: "uses"}); err != nil || m.Specification.Relationships["uses"].Notation != "uses" {
		t.Errorf("a first relationship kind creates the map: %v", err)
	}
	var changes []Change
	for i := 0; i < 10; i++ {
		changes = append(changes, Change{Path: "model.x" + string(rune('a'+i))})
	}
	if got := joinPaths(changes); !strings.HasSuffix(got, "and 2 more") || strings.Count(got, ",") != 8 {
		t.Errorf("more than eight paths are cut: %q", got)
	}
	if exists, checked := DecisionFileExists(t.TempDir(), "https://example.com/adr"); exists || checked {
		t.Error("a URL is not checked")
	}
	if exists, checked := DecisionFileExists(t.TempDir(), "../outside.adoc"); exists || checked {
		t.Error("a path outside the project is not checked")
	}
	if _, err := Load(filepath.Join(t.TempDir(), "missing.jsonc")); err == nil || !strings.Contains(err.Error(), "reading") {
		t.Errorf("Load of a missing file: %v", err)
	}
}

func TestPatchChangesErrors(t *testing.T) {
	doc := []byte(`{"model": {"a": {"title": "A"}}, "relationships": [{"from": "a", "to": "b"}]}`)
	// A field of an element that is not there cannot be inserted.
	if _, err := PatchUpdateChanges(doc, []Change{{Path: "model.nope.title", To: "x"}}); err == nil {
		t.Error("an update of an element that is not there")
	}
	// A path with one segment is not a field path.
	if _, err := PatchUpdateChanges(doc, []Change{{Path: "title", To: "x"}}); err == nil || !strings.Contains(err.Error(), "unexpected path") {
		t.Errorf("a short path: %v", err)
	}
	// A rename whose reference is not there; a new key that is a dotted path keeps the last part.
	if _, err := PatchRenameChanges(doc, []Change{{Path: "model.a", To: "z"}, {Path: "relationships[5].from", To: "z"}}); err == nil {
		t.Error("a reference that is not there")
	}
	got, err := PatchRenameChanges(doc, []Change{{Path: "model.a", To: "parent.z"}, {Path: "relationships[0].from", To: "parent.z"}})
	if err != nil || !strings.Contains(string(got), `"z": {`) || !strings.Contains(string(got), `"from": "parent.z"`) {
		t.Errorf("rename with a dotted new ID: %s %v", got, err)
	}
	if got, err := PatchRenameChanges(doc, nil); err != nil || string(got) != string(doc) {
		t.Errorf("no changes: %v", err)
	}
	// Removal: an element that is not there; an array entry that is not there; a dynamic view that is already gone.
	if _, err := PatchRemoveChanges(doc, []Change{{Path: "model.nope"}}); err == nil {
		t.Error("an element that is not there")
	}
	if _, err := PatchRemoveChanges(doc, []Change{{Path: "relationships[7]"}}); err == nil {
		t.Error("an array entry that is not there")
	}
	if _, err := PatchRemoveChanges(doc, []Change{{Path: "something.else"}}); err == nil || !strings.Contains(err.Error(), "unexpected path") {
		t.Errorf("an unknown path: %v", err)
	}
	gone, err := PatchRemoveChanges(doc, []Change{{Path: "dynamicViews[0].steps[1].from"}, {Path: "dynamicViews[0].steps[0].to"}})
	if err != nil || string(gone) != string(doc) {
		t.Errorf("steps of a dynamic view that is not there are skipped: %v", err)
	}
}

func TestEditHelpersOnOddText(t *testing.T) {
	// readMember and locateEntry on text that is not a model.
	for name, text := range map[string]string{"key without quote": `{ a: 1 }`, "no colon": `{ "a" 1 }`} {
		if _, err := RemoveEntry([]byte(text), []string{"a"}); err == nil {
			t.Errorf("%s: RemoveEntry must be an error", name)
		}
	}
	if _, err := RenameObjectKey([]byte(`{"a": 1}`), []string{"b"}, "c"); err == nil {
		t.Error("renaming a key that is not there")
	}
	// Removing an entry directly below the start of the text, with only comments before it.
	got, err := RemoveEntry([]byte("{\n// first\n\"a\": 1\n}"), []string{"a"})
	if err != nil || strings.Contains(string(got), `"a"`) {
		t.Errorf("remove below a comment: %q %v", got, err)
	}
	// The last entry goes: the comma of the one before goes with it.
	got, err = RemoveEntry([]byte("{\n  \"a\": 1,\n\n  \"b\": 2\n}"), []string{"b"})
	if err != nil || strings.Contains(string(got), ",") {
		t.Errorf("remove the last entry: %q %v", got, err)
	}
	// Trailing comments and blanks after the last value of an object and an array.
	for _, text := range []string{"{\"o\": {\"x\": 1} // c\n}", "{\"o\": {\"x\": 1} /* c */\n}"} {
		if _, err := InsertObjectEntry([]byte(text), []string{"o"}, "y", "2"); err != nil {
			t.Errorf("insert after a comment: %v", err)
		}
	}
	if _, err := AppendArrayEntry([]byte("{\"a\": [1] // c\n}"), []string{"a"}, "2"); err != nil {
		t.Errorf("append after a comment: %v", err)
	}
	// Unterminated strings, comments and values do not hang.
	for _, text := range []string{`{"a": "x`, `{"a": 1 /* open`, `{"a": [1, {"b": "}`, `{"a": 1`} {
		_, _ = PatchValue([]byte(text), []string{"a"}, "2")
		_ = HasPath([]byte(text), []string{"a"})
	}
	if skipValue([]byte(""), 0, 0) != 0 {
		t.Error("skipValue at the end")
	}
	if next, ok := skipComment([]byte("/"), 0, 1); ok || next != 0 {
		t.Error("a lone slash is not a comment")
	}
}
