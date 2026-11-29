package e2e

import (
	"strings"
	"testing"
)

// TestSyncAfterRemovingANonLastRelationship (#760): removing a relationship that
// is not the last one shifts the index of the ones behind it. The sync that
// follows must renumber their connectors and leave the model as it is, not read
// a connector back as a new relationship.
func TestSyncAfterRemovingANonLastRelationship(t *testing.T) {
	bin := buildBinary(t)
	dir := t.TempDir()
	runCLI(t, bin, dir, "init")
	model := dir + "/architecture.jsonc"
	runCLI(t, bin, dir, "sync")
	before := relationshipCount(t, model)

	runCLI(t, bin, dir, "remove", "relationship", "--from", "backoffice-user", "--to", "onlineshop.api")
	if got := relationshipCount(t, model); got != before-1 {
		t.Fatalf("setup: remove left %d relationships, want %d", got, before-1)
	}
	for i := 1; i <= 2; i++ {
		runCLI(t, bin, dir, "sync")
		if got := relationshipCount(t, model); got != before-1 {
			t.Fatalf("sync %d after the removal: %d relationships, want %d", i, got, before-1)
		}
	}
	if out := runCLI(t, bin, dir, "sync"); !strings.Contains(out, "Already in sync") {
		t.Errorf("sync after the removal does not settle:\n%s", out)
	}
}
