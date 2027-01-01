package model

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestResolveAndFlattenErrors(t *testing.T) {
	m := &BausteinsichtModel{Model: map[string]Element{
		"a":    {Kind: "container", Children: map[string]Element{"b": {Kind: "container"}}},
		"leaf": {Kind: "container"},
	}}
	if _, err := Resolve(m, "a.b"); err != nil {
		t.Errorf("a.b: %v", err)
	}
	if _, err := Resolve(m, "leaf.x"); err == nil || !strings.Contains(err.Error(), "no children") {
		t.Errorf("below a leaf: %v", err)
	}
	if _, err := Resolve(m, "a.nope"); err == nil || !strings.Contains(err.Error(), "not found") {
		t.Errorf("a missing child: %v", err)
	}

	deep := Element{Kind: "container"}
	for i := 0; i <= MaxElementDepth; i++ {
		deep = Element{Kind: "container", Children: map[string]Element{"c": deep}}
	}
	tooDeep := &BausteinsichtModel{Model: map[string]Element{"root": deep}, Views: map[string]View{"v": {Include: []string{"**"}}}}
	if _, err := FlattenElements(tooDeep); err == nil || !strings.Contains(err.Error(), "exceeds maximum depth") {
		t.Errorf("a model that is too deep: %v", err)
	}
	v := tooDeep.Views["v"]
	if _, err := ResolveView(tooDeep, &v); err == nil {
		t.Error("a view of a model that is too deep cannot be resolved")
	}
	if got := MatchPattern(map[string]*Element{"a": {}}, "missing"); got != nil {
		t.Errorf("an exact pattern that matches nothing: %v", got)
	}
}

func TestAddViewUpdatesAndSpecificationErrors(t *testing.T) {
	m := &BausteinsichtModel{Model: map[string]Element{"a": {Kind: "container"}, "b": {Kind: "container"}, "s": {Kind: "container"}}}
	if err := m.AddView("v", View{Title: "V", Include: []string{"a"}}); err != nil {
		t.Fatal(err)
	}
	// An existing view takes the new scope, description and layout, and the includes are merged.
	if err := m.AddView("v", View{Scope: "s", Description: "d", Layout: "grid", Include: []string{"a", "b"}}); err != nil {
		t.Fatal(err)
	}
	got := m.Views["v"]
	if got.Title != "V" || got.Scope != "s" || got.Description != "d" || got.Layout != "grid" || strings.Join(got.Include, ",") != "a,b" {
		t.Errorf("merged view: %+v", got)
	}
	if err := (&BausteinsichtModel{}).AddView("", View{}); err == nil {
		t.Error("an empty key is an error")
	}

	for name, err := range map[string]error{
		"empty element key":         m.AddSpecificationElement("", ElementKind{Notation: "x"}),
		"empty element notation":    m.AddSpecificationElement("k", ElementKind{}),
		"empty relationship key":    m.AddSpecificationRelationship("", RelationshipKind{Notation: "x"}),
		"empty relationship notion": m.AddSpecificationRelationship("k", RelationshipKind{}),
	} {
		if err == nil {
			t.Errorf("%s must be an error", name)
		}
	}
	if err := m.AddSpecificationElement("k", ElementKind{Notation: "K"}); err != nil || m.Specification.Elements["k"].Notation != "K" {
		t.Errorf("a first kind creates the map: %v", err)
	}
}

func TestParseModelAndLoaderEdges(t *testing.T) {
	for _, text := range []string{"", "null", "  null  ", "// only a comment\n"} {
		if _, err := ParseModel([]byte(text)); err == nil || !strings.Contains(err.Error(), "empty or contains a null") {
			t.Errorf("ParseModel(%q): %v", text, err)
		}
	}
	if _, err := ParseModel([]byte(`{"model": 5}`)); err == nil {
		t.Error("a wrong type must be an error")
	}

	// The order of the kinds: what is not a specification with elements has none.
	for _, text := range []string{`[1]`, `{"specification": 5}`, `{"specification": {}}`, `{"specification": {"elements": []}}`, `{"specification": {"elements": {"b": {}, "a": {"x": }`} {
		got := extractElementOrder([]byte(text))
		if len(got) != 0 {
			t.Errorf("extractElementOrder(%q) = %v", text, got)
		}
	}
	if got := extractElementOrder([]byte(`{"specification": {"elements": {"b": {}, "a": {}}}}`)); strings.Join(got, ",") != "b,a" {
		t.Errorf("the order of the kinds: %v", got)
	}

	// Save: a model that cannot be marshalled; a directory with a bracket (a bad glob pattern).
	m := &BausteinsichtModel{Meta: map[string]interface{}{"bad": make(chan int)}}
	if err := Save(filepath.Join(t.TempDir(), "m.jsonc"), m); err == nil || !strings.Contains(err.Error(), "marshaling model") {
		t.Errorf("Save of a model that cannot be marshalled: %v", err)
	}
	if _, err := AutoDetect("[bad"); err == nil || !strings.Contains(err.Error(), "scanning") {
		t.Errorf("AutoDetect with a bad pattern: %v", err)
	}

	// Comments: an unterminated string and block comment, and a comment at the end.
	for _, text := range []string{`{"a": "unterminated`, "{\"a\": 1} /* open", "{\"a\": 1} // end"} {
		_ = StripJSONC([]byte(text)) // must not panic or loop
	}
	if got := string(StripJSONC([]byte("{\"a\": 1} // end"))); strings.Contains(got, "end") {
		t.Errorf("a line comment at the end is dropped: %q", got)
	}
	if extractPreamble([]byte("no brace here")) != nil {
		t.Error("no brace, no preamble")
	}
}

func TestPatchSaveAndInsertErrors(t *testing.T) {
	dir := t.TempDir()
	missing := filepath.Join(dir, "missing.jsonc")
	if err := PatchSave(missing, []PatchOp{{Path: []string{"a"}, Value: "1"}}); err == nil || !strings.Contains(err.Error(), "reading") {
		t.Errorf("PatchSave of a missing file: %v", err)
	}
	if err := PatchInsert(missing, func(b []byte) ([]byte, error) { return b, nil }); err == nil || !strings.Contains(err.Error(), "reading") {
		t.Errorf("PatchInsert of a missing file: %v", err)
	}
	loop := filepath.Join(dir, "loop")
	if err := os.Symlink(loop, loop); err == nil {
		if err := PatchSave(loop, nil); err == nil {
			t.Error("a link loop must be an error (PatchSave)")
		}
		if err := PatchInsert(loop, func(b []byte) ([]byte, error) { return b, nil }); err == nil {
			t.Error("a link loop must be an error (PatchInsert)")
		}
	}
	file := filepath.Join(dir, "m.jsonc")
	if err := os.WriteFile(file, []byte(`{"a": 1}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := PatchSave(file, []PatchOp{{Path: []string{"nope"}, Value: "1"}}); err == nil || !strings.Contains(err.Error(), "patching") {
		t.Errorf("PatchSave of a path that is not there: %v", err)
	}
	if err := PatchInsert(file, func([]byte) ([]byte, error) { return nil, os.ErrInvalid }); err == nil {
		t.Error("an error of the transformation is returned")
	}
}

func TestPatchValueAndFriendsOnOddText(t *testing.T) {
	if _, err := PatchValue([]byte(`{}`), nil, "1"); err == nil || !strings.Contains(err.Error(), "empty path") {
		t.Errorf("an empty path: %v", err)
	}
	for name, text := range map[string]string{
		"no object":          `   `,
		"key without quote":  `{ a: 1 }`,
		"key without colon":  `{ "a" 1 }`,
		"colon at the end":   `{ "a"`,
		"array as the root":  `[1, 2]`,
		"string with escape": `{"a\"b": "x\"y", "c": 1}`,
		"comment in front":   "{ // c\n \"c\": 1 }",
	} {
		_, err := PatchValue([]byte(text), []string{"c"}, "2")
		if name == "string with escape" || name == "comment in front" {
			if err != nil {
				t.Errorf("%s: %v", name, err)
			}
			continue
		}
		if err == nil {
			t.Errorf("%s must be an error", name)
		}
	}

	// A value that is not an object or an array where one is needed.
	data := []byte(`{"o": 5, "a": 6, "obj": {}, "arr": []}`)
	if _, err := InsertObjectEntry(data, []string{"o"}, "k", `1`); err == nil || !strings.Contains(err.Error(), "not an object") {
		t.Errorf("an entry into a number: %v", err)
	}
	if _, err := AppendArrayEntry(data, []string{"a"}, `1`); err == nil || !strings.Contains(err.Error(), "not an array") {
		t.Errorf("an element into a number: %v", err)
	}
	if _, err := AppendArrayEntry(data, []string{"missing"}, `1`); err == nil {
		t.Errorf("an element into a path that is not there")
	}
	if _, err := InsertObjectEntry(data, []string{"missing"}, "k", `1`); err == nil {
		t.Errorf("an entry into a path that is not there")
	}
	// An empty object and an empty array get their first entry, with indentation.
	if got, err := InsertObjectEntry(data, []string{"obj"}, "k", `1`); err != nil || !strings.Contains(string(got), `"k": 1`) {
		t.Errorf("first entry of an object: %q %v", got, err)
	}
	if got, err := AppendArrayEntry(data, []string{"arr"}, `1`); err != nil || !strings.Contains(string(got), `[`) {
		t.Errorf("first element of an array: %q %v", got, err)
	}
	// Values of every kind are skipped over: nested braces, a string with a brace, a comment.
	rich := []byte(`{"x": {"y": [1, {"z": "}"}]}, // note
  "w": /* c */ "v", "t": 7}`)
	if got, err := PatchValue(rich, []string{"t"}, "8"); err != nil || !strings.Contains(string(got), `"t": 8`) {
		t.Errorf("patch after nested values: %q %v", got, err)
	}
}

func TestDocLinkAndMiscSmallPaths(t *testing.T) {
	if DecisionBadgeColor(ADRActive) != "#0066cc" || DecisionBadgeColor(ADRAccepted) != "#0066cc" || DecisionBadgeColor(ADRSuperseded) != "#999999" || DecisionBadgeColor(ADRDeprecated) != "#999999" || DecisionBadgeColor(ADRProposed) != "#ffcc00" || DecisionBadgeColor("") != "#ffffff" {
		t.Error("colours of the statuses")
	}
	if toTitleCase("") != "" || toTitleCase("order") != "Order" {
		t.Error("toTitleCase")
	}
}
