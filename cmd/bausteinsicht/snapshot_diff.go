package main

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/docToolchain/Bausteinsicht/internal/model"
	"github.com/docToolchain/Bausteinsicht/internal/snapshot"
	"github.com/spf13/cobra"
)

func newSnapshotDiffCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "diff <snapshot-id-1> [snapshot-id-2]",
		Short: "Diff two snapshots or a snapshot vs current state",
		Long:  "Compare two snapshots or compare a snapshot against the current model state.",
		Args:  cobra.RangeArgs(1, 2),
		RunE:  runSnapshotDiff,
	}

	cmd.Flags().String("format", "text", "Output format: text or json")

	return cmd
}

func runSnapshotDiff(cmd *cobra.Command, args []string) error {
	format, _ := cmd.Flags().GetString("format")
	modelPath, _ := cmd.Flags().GetString("model")

	manager := snapshot.NewManager(".")

	model1, err := loadSnapshotModel(manager, args[0])
	if err != nil {
		return err
	}

	model2, err := resolveSecondModel(manager, args, modelPath)
	if err != nil {
		return err
	}

	diffs := diffModels(model1, model2)
	return writeDiffOutput(cmd, diffs, format)
}

// loadSnapshotModel loads snapshot id and returns its model, failing if the
// snapshot doesn't exist or carries no model data.
func loadSnapshotModel(manager *snapshot.Manager, id string) (*model.BausteinsichtModel, error) {
	if !manager.Exists(id) {
		return nil, exitWithCode(fmt.Errorf("snapshot not found: %s", id), 2)
	}
	snap, err := manager.Load(id)
	if err != nil {
		return nil, exitWithCode(fmt.Errorf("loading snapshot %s: %w", id, err), 2)
	}
	if snap == nil || snap.Model == nil {
		return nil, exitWithCode(fmt.Errorf("snapshot %s contains no model data", id), 1)
	}
	return snap.Model, nil
}

// resolveSecondModel returns the second comparand: a second snapshot's
// model when args carries two IDs, otherwise the current on-disk model.
func resolveSecondModel(manager *snapshot.Manager, args []string, modelPath string) (*model.BausteinsichtModel, error) {
	if len(args) == 2 {
		return loadSnapshotModel(manager, args[1])
	}
	modelPath, err := resolveModelPath(modelPath)
	if err != nil {
		return nil, err
	}
	m, err := model.Load(modelPath)
	if err != nil {
		return nil, exitWithCode(fmt.Errorf("loading current model: %w", err), 2)
	}
	return m, nil
}

// writeDiffOutput renders diffs in the requested format to cmd's stdout.
func writeDiffOutput(cmd *cobra.Command, diffs *ModelDiff, format string) error {
	switch format {
	case "json":
		data, err := json.MarshalIndent(diffs, "", "  ")
		if err != nil {
			return exitWithCode(fmt.Errorf("marshaling diff: %w", err), 2)
		}
		_, _ = fmt.Fprintln(cmd.OutOrStdout(), string(data))
	case "text":
		_, _ = fmt.Fprint(cmd.OutOrStdout(), formatDiffText(diffs))
	default:
		return exitWithCode(fmt.Errorf("unknown format: %s", format), 2)
	}
	return nil
}

type ModelDiff struct {
	AddedElements        []string            `json:"addedElements,omitempty"`
	RemovedElements      []string            `json:"removedElements,omitempty"`
	ChangedElements      map[string][]string `json:"changedElements,omitempty"`
	AddedRelationships   []RelDiff           `json:"addedRelationships,omitempty"`
	RemovedRelationships []RelDiff           `json:"removedRelationships,omitempty"`
}

type RelDiff struct {
	From  string `json:"from"`
	To    string `json:"to"`
	Label string `json:"label,omitempty"`
}

func diffModels(m1, m2 *model.BausteinsichtModel) *ModelDiff {
	result := &ModelDiff{
		ChangedElements: make(map[string][]string),
	}
	diffElements(flattenAll(m1.Model), flattenAll(m2.Model), result)
	diffRelationships(m1, m2, result)
	return result
}

// diffElements finds the elements that were added, removed or changed between
// two flattened models.
func diffElements(flat1, flat2 map[string]model.Element, result *ModelDiff) {
	for id := range flat2 {
		if _, exists := flat1[id]; !exists {
			result.AddedElements = append(result.AddedElements, id)
		}
	}
	for id := range flat1 {
		if _, exists := flat2[id]; !exists {
			result.RemovedElements = append(result.RemovedElements, id)
		}
	}
	for id, elem1 := range flat1 {
		if elem2, exists := flat2[id]; exists {
			if changes := compareElements(elem1, elem2); len(changes) > 0 {
				result.ChangedElements[id] = changes
			}
		}
	}
}

// diffRelationships finds the relationships (by from and to) that were added or removed.
func diffRelationships(m1, m2 *model.BausteinsichtModel, result *ModelDiff) {
	relMap1 := relationshipMapString(m1.Relationships)
	relMap2 := relationshipMapString(m2.Relationships)
	for key, rel2 := range relMap2 {
		if _, exists := relMap1[key]; !exists {
			result.AddedRelationships = append(result.AddedRelationships, rel2)
		}
	}
	for key, rel1 := range relMap1 {
		if _, exists := relMap2[key]; !exists {
			result.RemovedRelationships = append(result.RemovedRelationships, rel1)
		}
	}
}

func flattenAll(elems map[string]model.Element) map[string]model.Element {
	result := make(map[string]model.Element)
	for key, elem := range elems {
		result[key] = elem
		if len(elem.Children) > 0 {
			children := flattenAll(elem.Children)
			for k, v := range children {
				result[key+"."+k] = v
			}
		}
	}
	return result
}

func compareElements(e1, e2 model.Element) []string {
	var changes []string
	if e1.Title != e2.Title {
		changes = append(changes, fmt.Sprintf("title: %q → %q", e1.Title, e2.Title))
	}
	if e1.Kind != e2.Kind {
		changes = append(changes, fmt.Sprintf("kind: %q → %q", e1.Kind, e2.Kind))
	}
	if e1.Description != e2.Description {
		changes = append(changes, fmt.Sprintf("description: %q → %q", e1.Description, e2.Description))
	}
	if e1.Technology != e2.Technology {
		changes = append(changes, fmt.Sprintf("technology: %q → %q", e1.Technology, e2.Technology))
	}
	if e1.Status != e2.Status {
		changes = append(changes, fmt.Sprintf("status: %q → %q", e1.Status, e2.Status))
	}
	return changes
}

func relationshipMapString(rels []model.Relationship) map[string]RelDiff {
	m := make(map[string]RelDiff)
	for _, rel := range rels {
		key := fmt.Sprintf("%s:%s", rel.From, rel.To)
		m[key] = RelDiff{From: rel.From, To: rel.To, Label: rel.Label}
	}
	return m
}

func formatDiffText(diffs *ModelDiff) string {
	var sb strings.Builder

	totalChanges := len(diffs.AddedElements) + len(diffs.RemovedElements) +
		len(diffs.ChangedElements) + len(diffs.AddedRelationships) +
		len(diffs.RemovedRelationships)

	if totalChanges == 0 {
		return "No differences found.\n"
	}

	fmt.Fprintf(&sb, "Architecture Differences (Total Changes: %d)\n", totalChanges)
	sb.WriteString(strings.Repeat("=", 50))
	sb.WriteString("\n\n")

	writeElementIDs(&sb, "Added Elements", "+", diffs.AddedElements)
	writeElementIDs(&sb, "Removed Elements", "-", diffs.RemovedElements)
	writeChangedElementsText(&sb, diffs.ChangedElements)
	writeRelationshipList(&sb, "Added Relationships", "+", diffs.AddedRelationships, true)
	writeRelationshipList(&sb, "Removed Relationships", "-", diffs.RemovedRelationships, false)

	return sb.String()
}

// writeElementIDs writes a titled list of element IDs, if there are any.
func writeElementIDs(sb *strings.Builder, title, sign string, ids []string) {
	if len(ids) == 0 {
		return
	}
	fmt.Fprintf(sb, "%s (%d):\n", title, len(ids))
	for _, id := range ids {
		fmt.Fprintf(sb, "  %s %s\n", sign, id)
	}
	sb.WriteString("\n")
}

// writeChangedElementsText writes the changed elements with what changed.
func writeChangedElementsText(sb *strings.Builder, changed map[string][]string) {
	if len(changed) == 0 {
		return
	}
	fmt.Fprintf(sb, "Changed Elements (%d):\n", len(changed))
	for id, changes := range changed {
		fmt.Fprintf(sb, "  ~ %s\n", id)
		for _, change := range changes {
			fmt.Fprintf(sb, "      %s\n", change)
		}
	}
	sb.WriteString("\n")
}

// writeRelationshipList writes a titled list of relationships, if there are
// any, followed by a blank line if blankAfter is set.
func writeRelationshipList(sb *strings.Builder, title, sign string, rels []RelDiff, blankAfter bool) {
	if len(rels) == 0 {
		return
	}
	fmt.Fprintf(sb, "%s (%d):\n", title, len(rels))
	for _, rel := range rels {
		fmt.Fprintf(sb, "  %s %s → %s", sign, rel.From, rel.To)
		if rel.Label != "" {
			fmt.Fprintf(sb, " (%s)", rel.Label)
		}
		sb.WriteString("\n")
	}
	if blankAfter {
		sb.WriteString("\n")
	}
}
