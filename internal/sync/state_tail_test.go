package sync

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/docToolchain/Bausteinsicht/internal/drawio"
	"github.com/docToolchain/Bausteinsicht/internal/model"
)

func TestLoadState_Errors(t *testing.T) {
	dir := t.TempDir()

	// A directory cannot be read as a file.
	if _, err := LoadState(dir); err == nil || !strings.Contains(err.Error(), "LoadState") {
		t.Errorf("a directory: %v", err)
	}
	// Invalid JSON.
	bad := filepath.Join(dir, "bad")
	if err := os.WriteFile(bad, []byte("{not json"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadState(bad); err == nil || !strings.Contains(err.Error(), "LoadState") {
		t.Errorf("invalid JSON: %v", err)
	}
	// A state without maps and lists gets empty ones.
	bare := filepath.Join(dir, "bare")
	if err := os.WriteFile(bare, []byte(`{"model_hash":"x"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	st, err := LoadState(bare)
	if err != nil || st.Elements == nil || st.Relationships == nil {
		t.Errorf("defaults: %+v %v", st, err)
	}
}

func TestSaveState_Errors(t *testing.T) {
	dir := t.TempDir()
	st := &SyncState{Elements: map[string]ElementState{}, Relationships: []RelationshipState{}}

	// The directory of the state does not exist: no temp file can be made.
	if err := SaveState(filepath.Join(dir, "missing", "state"), st); err == nil || !strings.Contains(err.Error(), "SaveState create temp") {
		t.Errorf("a missing directory: %v", err)
	}
	// The target is a directory: the rename fails and the temp file is removed.
	target := filepath.Join(dir, "target")
	if err := os.Mkdir(target, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(target, "keep"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := SaveState(target, st); err == nil || !strings.Contains(err.Error(), "SaveState rename") {
		t.Errorf("a directory as the target: %v", err)
	}
	if left, _ := filepath.Glob(filepath.Join(dir, ".bausteinsicht-sync-tmp-*")); len(left) != 0 {
		t.Errorf("the temp file is removed: %v", left)
	}
	// A symbolic link loop cannot be resolved.
	loop := filepath.Join(dir, "loop")
	if err := os.Symlink(loop, loop); err == nil {
		if err := SaveState(loop, st); err == nil {
			t.Error("a link loop must be an error")
		}
	}
}

func TestJSONEscapeString(t *testing.T) {
	if got := jsonEscapeString("a\"b\\c\nd\re\tf"); got != `a\"b\\c\nd\re\tf` {
		t.Errorf("escaped: %q", got)
	}
}

func TestModifyElement_ErrorsAndNestedPaths(t *testing.T) {
	m := &model.BausteinsichtModel{Model: map[string]model.Element{
		"a":    {Kind: "container", Title: "A", Children: map[string]model.Element{"b": {Kind: "container", Title: "B"}}},
		"leaf": {Kind: "container", Title: "Leaf"},
	}}
	if err := modifyElement(m, "a.b", func(e *model.Element) { e.Title = "B2" }); err != nil || m.Model["a"].Children["b"].Title != "B2" {
		t.Errorf("nested: %v", err)
	}
	if err := modifyElement(m, "leaf.x", func(*model.Element) {}); err == nil || !strings.Contains(err.Error(), "no children") {
		t.Errorf("below a leaf: %v", err)
	}
	if err := modifyElement(m, "a.nope", func(*model.Element) {}); err == nil || !strings.Contains(err.Error(), "not found") {
		t.Errorf("a missing child: %v", err)
	}
	if err := modifyInMap(m.Model, nil, "", func(*model.Element) {}); err == nil || !strings.Contains(err.Error(), "empty path") {
		t.Errorf("an empty path: %v", err)
	}
	deep := strings.Repeat("a.", maxReverseDepth) + "a"
	if err := modifyElement(m, deep, func(*model.Element) {}); err == nil || !strings.Contains(err.Error(), "exceeds maximum depth") {
		t.Errorf("a path that is too deep: %v", err)
	}
}

func TestApplyRelSwap_OriginalGone(t *testing.T) {
	m := &model.BausteinsichtModel{}
	result := &ReverseResult{}
	applyRelSwap("a", "b", m, result)
	if len(m.Relationships) != 1 || result.RelationshipsCreated != 1 {
		t.Errorf("a swap without the original creates the relationship: %+v %+v", m.Relationships, result)
	}
}

func TestDocLinkEdges(t *testing.T) {
	doc := drawio.NewDocument()
	broken := pageWithoutRoot(t, doc, "view-broken")
	synchronizeDocLinkIcons(broken, &model.BausteinsichtModel{})
	synchronizeDocLinkIcons(doc.AddPage("view-v", "V"), nil)
	synchronizeViewDocLinkIcons(broken, "broken", model.View{DocLinks: []model.DocLink{{Type: "adr", Href: "x"}}})
	placeElementIconRow(doc.AddPage("view-w", "W").Root(), "w--a", nil, 100)

	// The metadata box is not on the page: the icon row sits where it would be.
	page := doc.AddPage("view-x", "X")
	synchronizeViewDocLinkIcons(page, "x", model.View{DocLinks: []model.DocLink{{Type: "adr", Href: "https://example.com/adr", Title: "ADR"}}})
	found := false
	for _, obj := range page.Root().SelectElements("object") {
		found = found || strings.HasPrefix(obj.SelectAttrValue("id", ""), docLinkPrefix+"view-x-")
	}
	if !found {
		t.Error("the view's doc-link icon is created without a metadata box")
	}

	// An element cell without an ID, and one without a cell or a geometry.
	noID := page.Root().CreateElement("object")
	noID.CreateAttr("bausteinsicht_id", "a")
	m := &model.BausteinsichtModel{Model: map[string]model.Element{"a": {Kind: "container", Link: "https://example.com"}}}
	synchronizeDocLinkIcons(page, m)
	if elementWidth(noID) != 100 {
		t.Error("no cell, default width")
	}
	noID.CreateElement("mxCell")
	if elementWidth(noID) != 100 {
		t.Error("no geometry, default width")
	}
}

type failingWriteCloser struct {
	writeErr, closeErr error
	closed             bool
	name               string
}

func (f *failingWriteCloser) Name() string { return f.name }

func (f *failingWriteCloser) Write(p []byte) (int, error) { return 0, f.writeErr }
func (f *failingWriteCloser) Close() error                { f.closed = true; return f.closeErr }

func TestWriteThenClose(t *testing.T) {
	dir := t.TempDir()
	leftover := func(name string) string {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, nil, 0o644); err != nil {
			t.Fatal(err)
		}
		return path
	}
	path := leftover("write")
	w := &failingWriteCloser{writeErr: os.ErrInvalid, name: path}
	if err := writeThenClose(w, []byte("x")); err == nil || !strings.Contains(err.Error(), "SaveState write") || !w.closed {
		t.Errorf("a failing write is reported and the file is closed: %v closed=%v", err, w.closed)
	}
	if _, err := os.Stat(path); err == nil {
		t.Error("the temporary file is removed after a failed write")
	}
	path = leftover("close")
	if err := writeThenClose(&failingWriteCloser{closeErr: os.ErrInvalid, name: path}, nil); err == nil || !strings.Contains(err.Error(), "SaveState close") {
		t.Errorf("a failing close is reported: %v", err)
	}
	if _, err := os.Stat(path); err == nil {
		t.Error("the temporary file is removed after a failed close")
	}
	if err := writeThenClose(&failingWriteCloser{}, nil); err != nil {
		t.Errorf("success: %v", err)
	}
}

func TestBuildState_Errors(t *testing.T) {
	dir := t.TempDir()
	modelFile := filepath.Join(dir, "m.jsonc")
	drawioFile := filepath.Join(dir, "d.drawio")
	if err := os.WriteFile(modelFile, []byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}
	m := &model.BausteinsichtModel{}
	doc := drawio.NewDocument()
	if _, err := BuildState(m, doc, filepath.Join(dir, "missing"), drawioFile); err == nil || !strings.Contains(err.Error(), "model hash") {
		t.Errorf("model: %v", err)
	}
	if _, err := BuildState(m, doc, modelFile, drawioFile); err == nil || !strings.Contains(err.Error(), "drawio hash") {
		t.Errorf("diagram: %v", err)
	}
	if err := os.WriteFile(drawioFile, []byte("<mxfile/>"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := BuildState(tooDeepModel(), doc, modelFile, drawioFile); err == nil || !strings.Contains(err.Error(), "flatten") {
		t.Errorf("a model that is too deep: %v", err)
	}
}

func TestRefreshSyncTimeWithoutAMetadataBox(t *testing.T) {
	doc := drawio.NewDocument()
	page := doc.AddPage("view-v", "V")
	other := page.Root().CreateElement("object")
	other.CreateAttr("id", "something-else")
	if refreshSyncTime(page, "v", "now") {
		t.Error("no metadata box, nothing refreshed")
	}
}

func TestSaveStateReportsATemporaryFileThatCannotBeWritten(t *testing.T) {
	path := filepath.Join(t.TempDir(), ".bausteinsicht-sync")
	old := createTemp
	createTemp = func(dir, pattern string) (tempFile, error) {
		return &failingWriteCloser{writeErr: os.ErrInvalid, name: filepath.Join(dir, "tmp")}, nil
	}
	t.Cleanup(func() { createTemp = old })
	if err := SaveState(path, &SyncState{Elements: map[string]ElementState{}}); err == nil || !strings.Contains(err.Error(), "SaveState write") {
		t.Errorf("%v", err)
	}
	if _, err := os.Stat(path); err == nil {
		t.Error("nothing is written")
	}
}
