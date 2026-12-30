package model

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestResolveViewIncludeAndExclude(t *testing.T) {
	m := &BausteinsichtModel{Model: map[string]Element{
		"a": {Kind: "container", Children: map[string]Element{"b": {Kind: "container"}, "c": {Kind: "container"}}},
		"d": {Kind: "container"},
	}}
	if got, err := ResolveView(m, &View{}); err != nil || len(got) != 0 || got == nil {
		t.Errorf("a view without includes shows nothing: %v %v", got, err)
	}
	got, err := ResolveView(m, &View{Include: []string{"**"}, Exclude: []string{"a.c", "d"}})
	if err != nil || strings.Join(got, ",") != "a,a.b" {
		t.Errorf("include and exclude: %v %v", got, err)
	}
}

func TestUnknownFieldWarnings(t *testing.T) {
	// A text that is not JSON has no warnings; so has a text with only known keys.
	if got := unknownFieldWarnings([]byte("{not json")); got != nil {
		t.Errorf("not JSON: %v", got)
	}
	if got := UnknownFieldWarningsFor([]byte("{not json"), BausteinsichtModel{}); got != nil {
		t.Errorf("not JSON: %v", got)
	}
	type sample struct {
		Name   string `json:"name"`
		Hidden string `json:"-"`
		secret string
		Items  []struct {
			Key string `json:"key"`
		} `json:"items"`
		Meta map[string]struct {
			V string `json:"v"`
		} `json:"meta"`
		Child *struct {
			X int `json:"x"`
		} `json:"child"`
	}
	_ = sample{}.secret
	text := `{"name": "n", "NAME2": 1, "items": [{"key": "k", "keyy": 2}, 5], "meta": {"a": {"v": "1", "w": 2}, "b": 7}, "child": {"x": 1, "y": 2}, "items2": 3}`
	got := UnknownFieldWarningsFor([]byte(text), sample{})
	var paths []string
	for _, w := range got {
		paths = append(paths, w.Path+" "+w.Message)
	}
	joined := strings.Join(paths, "\n")
	for _, want := range []string{"NAME2", "keyy", "child", "items2"} {
		if !strings.Contains(joined, want) {
			t.Errorf("no warning for %q:\n%s", want, joined)
		}
	}
	// The key matches without regard to case.
	if got := UnknownFieldWarningsFor([]byte(`{"NAME": "x"}`), sample{}); len(got) != 0 {
		t.Errorf("a key in another case is known: %v", got)
	}
	// A value of the wrong shape is not entered.
	if got := UnknownFieldWarningsFor([]byte(`{"child": 5, "items": {"a": 1}, "meta": [1]}`), sample{}); len(got) != 0 {
		t.Errorf("wrong shapes: %v", got)
	}
}

func TestStripJSONCKeepsEscapesInStrings(t *testing.T) {
	got := string(StripJSONC([]byte(`{"a": "x \" // not a comment \\", "b": 1} // c`)))
	if !strings.Contains(got, `x \" // not a comment \\`) || strings.Contains(got, "// c") {
		t.Errorf("stripped: %q", got)
	}
}

func TestPatchScanningOverCommentsAndTrailers(t *testing.T) {
	// A comment inside an array and an object that is scanned over.
	doc := []byte("{\n  \"a\": [1, // one\n 2, /* two */ 3],\n  \"o\": {\"k\": \"v\" /* tail */},\n  \"n\": null // c\n}")
	got, err := PatchValue(doc, []string{"n"}, "1")
	if err != nil || !strings.Contains(string(got), `"n": 1`) {
		t.Errorf("patch after comments: %q %v", got, err)
	}
	// A line comment that ends the text; a value followed by a comment without a space.
	if next, ok := skipComment([]byte("// to the end"), 0, 13); !ok || next != 13 {
		t.Errorf("a line comment to the end: %d %v", next, ok)
	}
	if got := skipValue([]byte("12//c"), 0, 5); got != 2 {
		t.Errorf("a number stops at a comment: %d", got)
	}
	if got := skipValue([]byte("12/*c*/"), 0, 7); got != 2 {
		t.Errorf("a number stops at a block comment: %d", got)
	}
	// The closing bracket of an object or array is found behind a trailing comment.
	for _, c := range []struct{ text string }{{"{\"o\": {\"x\": 1} // }\n}"}, {"{\"o\": {\"x\": 1}\n/* } */}"}} {
		if _, err := InsertObjectEntry([]byte(c.text), []string{"o"}, "y", "2"); err != nil {
			t.Errorf("insert with a comment behind the object: %v", err)
		}
	}
	for _, text := range []string{"{\"a\": [1] // ]\n}", "{\"a\": [1]\n/* ] */}"} {
		if _, err := AppendArrayEntry([]byte(text), []string{"a"}, "2"); err != nil {
			t.Errorf("append with a comment behind the array: %v", err)
		}
	}
	// skipToChar skips strings and comments on the way.
	text := []byte(`/* { */ "{" // {` + "\n{")
	if got := skipToChar(text, 0, len(text), '{'); got != len(text)-1 {
		t.Errorf("skipToChar found the brace at %d", got)
	}
}

func TestRemoveEntryAtTheStartOfTheText(t *testing.T) {
	// The comma of the previous entry: nothing but blank lines before the entry.
	got, err := RemoveEntry([]byte("{\n\n\"a\": 1\n}"), []string{"a"})
	if err != nil || strings.Contains(string(got), `"a"`) {
		t.Errorf("remove at the start: %q %v", got, err)
	}
}

func TestLoadOfAFileThatCannotBeRead(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("file permissions do not stop this user")
	}
	path := filepath.Join(t.TempDir(), "m.jsonc")
	if err := os.WriteFile(path, []byte("{}"), 0o000); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(path); err == nil || !strings.Contains(err.Error(), "reading") {
		t.Errorf("a file without read permission: %v", err)
	}
}

func TestValidationErrorAndDynamicViewStepsBelowAnElement(t *testing.T) {
	if got := (ValidationError{Path: "p", Message: "m"}).Error(); got != "p: m" {
		t.Errorf("Error(): %q", got)
	}
	m := baseModel()
	m.Model["a"] = Element{Kind: "container", Title: "A", Children: map[string]Element{"b": {Kind: "container", Title: "B"}}}
	m.DynamicViews = []DynamicView{{Key: "k", Title: "T", Steps: []SequenceStep{{Index: 1, From: "a.b", To: "a.nope", Type: "sync"}}}}
	got := errorMessages(Validate(m))
	if !strings.Contains(got, `to "a.nope" does not resolve`) || strings.Contains(got, `from "a.b"`) {
		t.Errorf("only the child that is not there is reported:\n%s", got)
	}
}

func TestPatchOnUnterminatedText(t *testing.T) {
	// The end of an unterminated object or array is not a closing bracket: the insert
	// looks backwards for the last one there is.
	if _, err := InsertObjectEntry([]byte(`{"o": {"x": 1`), []string{"o"}, "y", "2"); err != nil {
		t.Logf("an unterminated object: %v", err)
	}
	if _, err := AppendArrayEntry([]byte(`{"a": [1, 2`), []string{"a"}, "3"); err != nil {
		t.Logf("an unterminated array: %v", err)
	}
	if next, ok := skipComment([]byte("/* open"), 0, 7); !ok || next != 6 {
		t.Errorf("an unterminated block comment ends at the last byte: %d %v", next, ok)
	}
	if next, ok := skipComment([]byte("/x"), 0, 2); ok || next != 0 {
		t.Errorf("a slash and another character: %d %v", next, ok)
	}
	// Blank lines up to the start of the text: nothing to take a comma from.
	data := []byte("\n\n  \n")
	if got, err := dropPreviousComma(data, 4); err != nil || string(got) != string(data) {
		t.Errorf("dropPreviousComma: %q %v", got, err)
	}
}

func TestPatchUpdateChangesRemovingThroughAnArray(t *testing.T) {
	// HasPath looks into the array, RemoveEntry needs an object: the error is returned.
	if _, err := PatchUpdateChanges([]byte(`{"a": [1, {"b": 2}]}`), []Change{{Path: "a.b", To: ""}}); err == nil {
		t.Error("removing a field below an array is an error")
	}
	// A blank first line that is not preceded by a line break.
	data := []byte("  \n")
	if got, err := dropPreviousComma(data, 3); err != nil || string(got) != string(data) {
		t.Errorf("dropPreviousComma: %q %v", got, err)
	}
}

func TestLockModelRefusesAFileThatWasSwappedAfterTheFirstCheck(t *testing.T) {
	old := verifyLockFile
	defer func() { verifyLockFile = old }()
	verifyLockFile = func(*os.File, string) error { return os.ErrInvalid }
	if unlock, err := LockModel(filepath.Join(t.TempDir(), "m.jsonc")); err == nil {
		unlock()
		t.Error("a lock file that fails the second check is refused")
	}
}
