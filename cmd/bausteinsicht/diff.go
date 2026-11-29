package main

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"github.com/docToolchain/Bausteinsicht/internal/diff"
	"github.com/docToolchain/Bausteinsicht/internal/model"
	"github.com/spf13/cobra"
)

func newDiffCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "diff",
		Short: "Show differences between as-is and to-be architecture",
		Long:  "Compare as-is and to-be sections of the model and report changes.",
		RunE:  runDiff,
	}

	cmd.Flags().String("model", "", "Model file path (default: auto-detect)")
	cmd.Flags().String("view", "", "Show diff for one view only (optional)")
	cmd.Flags().String("format", "text", "Output format: text or json")

	return cmd
}

func runDiff(cmd *cobra.Command, _ []string) error {
	modelPath, _ := cmd.Flags().GetString("model")
	format, _ := cmd.Flags().GetString("format")

	modelPath, err := resolveModelPath(modelPath)
	if err != nil {
		return err
	}
	m, err := model.Load(modelPath)
	if err != nil {
		return exitWithCode(fmt.Errorf("loading model: %w", err), 2)
	}

	if m.AsIs == nil || m.ToBe == nil {
		return exitWithCode(fmt.Errorf("model does not contain asIs and toBe sections"), 1)
	}

	result := diff.Compare(m.AsIs, m.ToBe)

	if viewKey, _ := cmd.Flags().GetString("view"); viewKey != "" {
		ids, err := viewElementIDs(m, viewKey)
		if err != nil {
			return exitWithCode(err, 1)
		}
		result.FilterTo(ids)
	}

	switch format {
	case "json":
		data, err := json.MarshalIndent(result, "", "  ")
		if err != nil {
			return exitWithCode(fmt.Errorf("marshaling JSON: %w", err), 2)
		}
		if _, err := fmt.Fprint(cmd.OutOrStdout(), string(data)); err != nil {
			return exitWithCode(fmt.Errorf("writing output: %w", err), 2)
		}
	case "text":
		output := formatDiffAsText(result)
		if _, err := fmt.Fprint(cmd.OutOrStdout(), output); err != nil {
			return exitWithCode(fmt.Errorf("writing output: %w", err), 2)
		}
	default:
		return exitWithCode(fmt.Errorf("invalid format: %s (expected text or json)", format), 2)
	}

	return nil
}

// viewElementIDs returns the IDs of the elements that the view shows; an unknown
// view is an error that lists the known ones (#709).
func viewElementIDs(m *model.BausteinsichtModel, key string) (map[string]bool, error) {
	view, ok := m.Views[key]
	if !ok {
		known := make([]string, 0, len(m.Views))
		for k := range m.Views {
			known = append(known, k)
		}
		sort.Strings(known)
		return nil, fmt.Errorf("unknown view %q (known views: %s)", key, strings.Join(known, ", "))
	}
	// An element that exists only in the as-is or to-be state is not in the model,
	// but a view may still name it: resolve against the elements of all three.
	merged := *m
	merged.Model = make(map[string]model.Element, len(m.Model))
	for _, snap := range []*model.ModelSnapshot{m.AsIs, m.ToBe} {
		if snap != nil {
			for id, el := range snap.Elements {
				merged.Model[id] = el
			}
		}
	}
	for id, el := range m.Model {
		merged.Model[id] = el
	}
	resolved, err := model.ResolveView(&merged, &view)
	if err != nil {
		return nil, fmt.Errorf("resolving view %q: %w", key, err)
	}
	ids := make(map[string]bool, len(resolved))
	for _, id := range resolved {
		ids[id] = true
	}
	return ids, nil
}

// labelSuffix is the label of a relationship in parentheses, or nothing if it has none.
func labelSuffix(label string) string {
	if label == "" {
		return ""
	}
	return " (" + label + ")"
}

func formatDiffAsText(result *diff.DiffResult) string {
	var b strings.Builder
	b.WriteString("Architecture Diff\n")
	b.WriteString("=================\n\n")

	writeAddedElements(&b, result)
	writeRemovedElements(&b, result)
	writeChangedElements(&b, result)
	writeAddedRelationships(&b, result)
	writeRemovedRelationships(&b, result)

	sum := result.Summary
	if sum.AddedElements == 0 && sum.RemovedElements == 0 && sum.ChangedElements == 0 &&
		sum.AddedRelationships == 0 && sum.RemovedRelationships == 0 {
		b.WriteString("No changes found between as-is and to-be architecture.\n")
	}
	return b.String()
}

func writeAddedElements(b *strings.Builder, result *diff.DiffResult) {
	if result.Summary.AddedElements == 0 {
		return
	}
	fmt.Fprintf(b, "Added (%d):\n", result.Summary.AddedElements)
	for _, change := range result.Elements {
		if change.Type == diff.ChangeAdded && change.ToBe != nil {
			fmt.Fprintf(b, "  + %-20s [%s] \"%s\"\n", change.ID, change.ToBe.Kind, change.ToBe.Title)
		}
	}
	b.WriteString("\n")
}

func writeRemovedElements(b *strings.Builder, result *diff.DiffResult) {
	if result.Summary.RemovedElements == 0 {
		return
	}
	fmt.Fprintf(b, "Removed (%d):\n", result.Summary.RemovedElements)
	for _, change := range result.Elements {
		if change.Type == diff.ChangeRemoved && change.AsIs != nil {
			fmt.Fprintf(b, "  - %-20s [%s] \"%s\"\n", change.ID, change.AsIs.Kind, change.AsIs.Title)
		}
	}
	b.WriteString("\n")
}

func writeChangedElements(b *strings.Builder, result *diff.DiffResult) {
	if result.Summary.ChangedElements == 0 {
		return
	}
	fmt.Fprintf(b, "Changed (%d):\n", result.Summary.ChangedElements)
	for _, change := range result.Elements {
		if change.Type == diff.ChangeChanged && change.AsIs != nil && change.ToBe != nil {
			fmt.Fprintf(b, "  ~ %-20s [%s]\n", change.ID, change.AsIs.Kind)
			writeChangedFields(b, *change.AsIs, *change.ToBe)
		}
	}
	b.WriteString("\n")
}

func writeAddedRelationships(b *strings.Builder, result *diff.DiffResult) {
	if result.Summary.AddedRelationships == 0 {
		return
	}
	fmt.Fprintf(b, "Added Relationships (%d):\n", result.Summary.AddedRelationships)
	for _, change := range result.Relationships {
		if change.Type == diff.ChangeAdded && change.ToBe != nil {
			fmt.Fprintf(b, "  + %s → %s%s\n", change.From, change.To, labelSuffix(change.ToBe.Label))
		}
	}
	b.WriteString("\n")
}

func writeRemovedRelationships(b *strings.Builder, result *diff.DiffResult) {
	if result.Summary.RemovedRelationships == 0 {
		return
	}
	fmt.Fprintf(b, "Removed Relationships (%d):\n", result.Summary.RemovedRelationships)
	for _, change := range result.Relationships {
		if change.Type == diff.ChangeRemoved && change.AsIs != nil {
			fmt.Fprintf(b, "  - %s → %s%s\n", change.From, change.To, labelSuffix(change.AsIs.Label))
		}
	}
	b.WriteString("\n")
}

// writeChangedFields shows what changed in an element: title, technology,
// description (only that it changed) and status.
func writeChangedFields(b *strings.Builder, asIs, toBe model.Element) {
	if asIs.Title != toBe.Title {
		fmt.Fprintf(b, "      title: \"%s\" → \"%s\"\n", asIs.Title, toBe.Title)
	}
	if asIs.Technology != toBe.Technology {
		fmt.Fprintf(b, "      technology: \"%s\" → \"%s\"\n", asIs.Technology, toBe.Technology)
	}
	if asIs.Description != toBe.Description {
		b.WriteString("      description: changed\n")
	}
	if asIs.Status != toBe.Status {
		fmt.Fprintf(b, "      status: \"%s\" → \"%s\"\n", asIs.Status, toBe.Status)
	}
}
