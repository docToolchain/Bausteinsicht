// Package sync handles bidirectional synchronization between the model and draw.io files.
package sync

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/docToolchain/Bausteinsicht/internal/drawio"
	"github.com/docToolchain/Bausteinsicht/internal/model"
)

// SyncState stores the state after each successful sync.
type SyncState struct {
	Checksum         string                  `json:"checksum,omitempty"`
	Timestamp        string                  `json:"timestamp"`
	ModelFile        string                  `json:"model_file,omitempty"` // file name of the model this state belongs to (#650)
	ModelHash        string                  `json:"model_hash"`
	DrawioHash       string                  `json:"drawio_hash"`
	Elements         map[string]ElementState `json:"elements"`
	Relationships    []RelationshipState     `json:"relationships"`
	RenderedElements map[string]bool         `json:"rendered_elements,omitempty"`
}

// ElementState captures an element's synced values.
type ElementState struct {
	Title       string `json:"title"`
	Description string `json:"description,omitempty"`
	Technology  string `json:"technology,omitempty"`
	Kind        string `json:"kind"`
	Link        string `json:"link,omitempty"`
}

// RelationshipState captures a relationship's synced values.
// Note: PageIDs is not persisted to JSON as page names can change (e.g., view renamed).
type RelationshipState struct {
	From    string   `json:"from"`
	To      string   `json:"to"`
	Index   int      `json:"index"`
	Label   string   `json:"label,omitempty"`
	Kind    string   `json:"kind,omitempty"`
	PageIDs []string `json:"-"` // transient: only used during change detection
}

// CheckStateOwner refuses a sync state that was written for another model: two
// models in one directory that use the same state would each see the changes of
// the other. A state without a model file name (written by an earlier version)
// is accepted and gets the name at its next save (#650).
func CheckStateOwner(state *SyncState, statePath, modelPath string) error {
	if state == nil || state.ModelFile == "" || state.ModelFile == filepath.Base(modelPath) {
		return nil
	}
	return fmt.Errorf("the sync state %s belongs to the model %s, not to %s; give each model its own diagram and state with --drawio and --sync-state (the intended unit is one model per directory), or delete the state file to start over",
		statePath, state.ModelFile, filepath.Base(modelPath))
}

// LoadState reads a SyncState from the given path.
// If the file does not exist, an empty SyncState is returned (first-sync scenario).
func LoadState(path string) (*SyncState, error) {
	data, err := os.ReadFile(path) // #nosec G304 -- path derived from model location
	if err != nil {
		if os.IsNotExist(err) {
			return &SyncState{
				Elements:      make(map[string]ElementState),
				Relationships: []RelationshipState{},
			}, nil
		}
		return nil, fmt.Errorf("LoadState %q: %w", path, err)
	}

	// Treat a zero-byte file as empty/missing state (e.g. truncated write).
	if len(data) == 0 {
		return &SyncState{
			Elements:      make(map[string]ElementState),
			Relationships: []RelationshipState{},
		}, nil
	}

	var state SyncState
	if err := json.Unmarshal(data, &state); err != nil {
		return nil, fmt.Errorf("LoadState %q: %w", path, err)
	}

	// Verify integrity checksum if present (backward compat: old files without checksum skip validation).
	if state.Checksum != "" {
		savedChecksum := state.Checksum
		if stateChecksum(&state) != savedChecksum {
			return nil, fmt.Errorf("LoadState %q: sync state corrupted (checksum mismatch); delete .bausteinsicht-sync and re-run sync", path)
		}
	}

	if state.Elements == nil {
		state.Elements = make(map[string]ElementState)
	}
	if state.Relationships == nil {
		state.Relationships = []RelationshipState{}
	}
	return &state, nil
}

// stateChecksum is the integrity checksum of a state: the hash of its JSON without
// the checksum field itself. The checksum field of state is cleared.
func stateChecksum(state *SyncState) string {
	state.Checksum = ""
	// Cannot fail: a SyncState holds only strings, numbers, lists and maps with string keys.
	canonical, _ := json.Marshal(state)
	return fmt.Sprintf("sha256:%x", sha256.Sum256(canonical))
}

// SaveState atomically writes state to path using a temp file + rename.
func SaveState(path string, state *SyncState) error {
	path, err := model.ResolveWriteTarget(path)
	if err != nil {
		return err
	}
	state.Checksum = stateChecksum(state)

	// Cannot fail: a SyncState holds only strings, numbers, lists and maps with string keys.
	data, _ := json.MarshalIndent(state, "", "  ")

	dir := filepath.Dir(path)
	tmp, err := createTemp(dir, ".bausteinsicht-sync-tmp-*")
	if err != nil {
		return fmt.Errorf("SaveState create temp: %w", err)
	}
	tmpName := tmp.Name()

	if err := writeThenClose(tmp, data); err != nil {
		return err
	}
	if err := os.Rename(tmpName, path); err != nil {
		_ = os.Remove(tmpName)
		return fmt.Errorf("SaveState rename: %w", err)
	}
	return nil
}

// createTemp creates the temporary file SaveState writes; tests replace it.
var createTemp = func(dir, pattern string) (tempFile, error) { return os.CreateTemp(dir, pattern) }

// tempFile is the temporary file of SaveState (an *os.File).
type tempFile interface {
	io.WriteCloser
	Name() string
}

// writeThenClose writes data to the temporary file and closes it; the file is
// closed even if the write fails, and it is removed if anything fails.
func writeThenClose(f tempFile, data []byte) error {
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		_ = os.Remove(f.Name())
		return fmt.Errorf("SaveState write: %w", err)
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(f.Name())
		return fmt.Errorf("SaveState close: %w", err)
	}
	return nil
}

// ComputeHash reads the file at path and returns a "sha256:<hex>" fingerprint.
func ComputeHash(path string) (string, error) {
	data, err := os.ReadFile(path) // #nosec G304 -- path derived from model location
	if err != nil {
		return "", fmt.Errorf("ComputeHash %q: %w", path, err)
	}
	sum := sha256.Sum256(data)
	return fmt.Sprintf("sha256:%x", sum), nil
}

// BuildState creates a SyncState snapshot from the current model and draw.io document.
func BuildState(m *model.BausteinsichtModel, doc *drawio.Document, modelPath, drawioPath string) (*SyncState, error) {
	modelHash, err := ComputeHash(modelPath)
	if err != nil {
		return nil, fmt.Errorf("BuildState model hash: %w", err)
	}

	drawioHash, err := ComputeHash(drawioPath)
	if err != nil {
		return nil, fmt.Errorf("BuildState drawio hash: %w", err)
	}

	flat, err := model.FlattenElements(m)
	if err != nil {
		return nil, fmt.Errorf("BuildState flatten: %w", err)
	}
	elements := make(map[string]ElementState, len(flat))
	for id, elem := range flat {
		elements[id] = ElementState{
			Title:       elem.Title,
			Description: elem.Description,
			Technology:  elem.Technology,
			Kind:        elem.Kind,
			Link:        elem.Link,
		}
	}

	rels := make([]RelationshipState, 0, len(m.Relationships))
	for i, r := range m.Relationships {
		rels = append(rels, RelationshipState{
			From:  r.From,
			To:    r.To,
			Index: i,
			Label: r.Label,
			Kind:  r.Kind,
		})
	}

	// Record which elements are actually present on draw.io pages.
	// This allows deletion detection to distinguish "user deleted from draw.io"
	// from "element was never rendered because views didn't include it" (#240).
	rendered := make(map[string]bool)
	if doc != nil {
		for _, page := range doc.Pages() {
			for _, obj := range page.FindAllElements() {
				id := obj.SelectAttrValue("bausteinsicht_id", "")
				if id != "" {
					rendered[id] = true
				}
			}
		}
	}

	return &SyncState{
		Timestamp:        time.Now().UTC().Format(time.RFC3339),
		ModelFile:        filepath.Base(modelPath),
		ModelHash:        modelHash,
		DrawioHash:       drawioHash,
		Elements:         elements,
		Relationships:    rels,
		RenderedElements: rendered,
	}, nil
}

// RenameElement moves the entries of the element oldID and of every element
// below it to newID, in the element states, the relationships and the record of
// rendered elements, so that a rename is not seen as a deletion and an addition
// by the next sync (#686).
func (s *SyncState) RenameElement(oldID, newID string) {
	rename := func(id string) string {
		if id == oldID || strings.HasPrefix(id, oldID+".") {
			return newID + id[len(oldID):]
		}
		return id
	}
	elements := make(map[string]ElementState, len(s.Elements))
	for id, e := range s.Elements {
		elements[rename(id)] = e
	}
	s.Elements = elements
	for i := range s.Relationships {
		s.Relationships[i].From = rename(s.Relationships[i].From)
		s.Relationships[i].To = rename(s.Relationships[i].To)
	}
	if s.RenderedElements != nil {
		rendered := make(map[string]bool, len(s.RenderedElements))
		for id, v := range s.RenderedElements {
			rendered[rename(id)] = v
		}
		s.RenderedElements = rendered
	}
}
