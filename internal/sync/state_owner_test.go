package sync

import (
	"strings"
	"testing"

	"github.com/docToolchain/Bausteinsicht/internal/drawio"
	"github.com/docToolchain/Bausteinsicht/internal/model"
)

// TestCheckStateOwner (#650): a state written for another model is refused, a
// state of the same model, and one without a model name (written before), are
// accepted.
func TestCheckStateOwner(t *testing.T) {
	st := func(file string) *SyncState { return &SyncState{ModelFile: file} }
	cases := []struct {
		name    string
		state   *SyncState
		model   string
		wantErr bool
	}{
		{"same model", st("a.jsonc"), "dir/a.jsonc", false},
		{"no model name yet", st(""), "b.jsonc", false},
		{"nil state", nil, "b.jsonc", false},
		{"another model", st("a.jsonc"), "dir/b.jsonc", true},
	}
	for _, c := range cases {
		err := CheckStateOwner(c.state, ".bausteinsicht-sync", c.model)
		if (err != nil) != c.wantErr {
			t.Errorf("%s: err = %v, want error: %v", c.name, err, c.wantErr)
		}
		if err != nil {
			for _, want := range []string{"a.jsonc", "b.jsonc", "--sync-state", ".bausteinsicht-sync"} {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("%s: error %q lacks %q", c.name, err, want)
				}
			}
		}
	}
}

func TestBuildStateRemembersTheModel(t *testing.T) {
	m := &model.BausteinsichtModel{Model: map[string]model.Element{"a": {Kind: "container", Title: "A"}}}
	doc := drawio.NewDocument()
	state := savedState(t, m, doc)
	if state.ModelFile != "m.jsonc" {
		t.Errorf("ModelFile = %q, want m.jsonc", state.ModelFile)
	}
}
