package main

import (
	"encoding/json"
	"fmt"
	"slices"
	"sort"
	"strings"

	"github.com/docToolchain/Bausteinsicht/internal/model"
	"github.com/spf13/cobra"
)

func newADRCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "adr",
		Short: "Manage Architecture Decision Records (ADRs)",
		Long:  "List, show, and manage architecture decision records linked to model elements.",
		RunE: func(cmd *cobra.Command, args []string) error {
			return cmd.Help()
		},
	}

	cmd.AddCommand(newADRListCmd())
	cmd.AddCommand(newADRShowCmd())

	return cmd
}

func newADRListCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "list",
		Short: "List all ADRs or ADRs linked to an element",
		Long:  "List architecture decision records, optionally filtered by element.",
		RunE:  runADRList,
	}

	cmd.Flags().StringP("model", "m", "", "Path to architecture model (default: auto-detect)")
	cmd.Flags().String("element", "", "Filter decisions linked to this element")
	cmd.Flags().String("format", "text", "Output format: text or json")

	return cmd
}

func runADRList(cmd *cobra.Command, _ []string) error {
	modelPath := cmd.Flag("model").Value.String()
	elementID := cmd.Flag("element").Value.String()
	format := cmd.Flag("format").Value.String()

	modelPath, err := resolveModelPath(modelPath)
	if err != nil {
		return err
	}

	m, err := model.Load(modelPath)
	if err != nil {
		return fmt.Errorf("loading model: %w", err)
	}

	decisions := m.Specification.Decisions
	if elementID != "" {
		decisions, err = decisionsOfElement(m, elementID)
		if err != nil {
			return err
		}
	}

	sort.Slice(decisions, func(i, j int) bool {
		return decisions[i].ID < decisions[j].ID
	})

	if format == "json" {
		b, err := json.MarshalIndent(decisions, "", "  ")
		if err != nil {
			return fmt.Errorf("marshaling JSON: %w", err)
		}
		fmt.Println(string(b))
		return nil
	}
	printDecisionList(decisions, elementID)
	return nil
}

// decisionsOfElement is the decisions that the element is linked to.
func decisionsOfElement(m *model.BausteinsichtModel, elementID string) ([]model.DecisionRecord, error) {
	elem, ok := findElementByID(m, elementID)
	if !ok || elem == nil {
		return nil, fmt.Errorf("element not found: %s", elementID)
	}
	var decisions []model.DecisionRecord
	for _, decisionID := range elem.Decisions {
		for _, d := range m.Specification.Decisions {
			if d.ID == decisionID {
				decisions = append(decisions, d)
				break
			}
		}
	}
	return decisions, nil
}

func printDecisionList(decisions []model.DecisionRecord, elementID string) {
	if len(decisions) == 0 {
		if elementID != "" {
			fmt.Printf("No decisions linked to element %q\n", elementID)
		} else {
			fmt.Println("No decisions defined")
		}
		return
	}

	fmt.Printf("Decisions (%d):\n", len(decisions))
	fmt.Println("──────────────────────────────────────────")
	for _, d := range decisions {
		fmt.Printf("%-20s %s %s\n", d.ID, getStatusIcon(d.Status), d.Title)
		if d.Date != "" {
			fmt.Printf("  Date: %s\n", d.Date)
		}
		if d.FilePath != "" {
			fmt.Printf("  File: %s\n", d.FilePath)
		}
	}
}

func newADRShowCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "show <adr-id>",
		Short: "Show details of a specific ADR",
		Long:  "Display detailed information about an architecture decision record.",
		Args:  cobra.ExactArgs(1),
		RunE:  runADRShow,
	}

	cmd.Flags().StringP("model", "m", "", "Path to architecture model (default: auto-detect)")

	return cmd
}

func runADRShow(cmd *cobra.Command, args []string) error {
	modelPath := cmd.Flag("model").Value.String()
	decisionID := args[0]

	modelPath, err := resolveModelPath(modelPath)
	if err != nil {
		return err
	}

	m, err := model.Load(modelPath)
	if err != nil {
		return fmt.Errorf("loading model: %w", err)
	}

	var decision *model.DecisionRecord
	for i, d := range m.Specification.Decisions {
		if d.ID == decisionID {
			decision = &m.Specification.Decisions[i]
			break
		}
	}
	if decision == nil {
		return fmt.Errorf("decision not found: %s", decisionID)
	}

	fmt.Printf("ADR: %s %s\n", decision.ID, getStatusIcon(decision.Status))
	fmt.Println("──────────────────────────────────────────")
	fmt.Printf("Title:  %s\n", decision.Title)
	fmt.Printf("Status: %s\n", decision.Status)
	if decision.Date != "" {
		fmt.Printf("Date:   %s\n", decision.Date)
	}
	if decision.FilePath != "" {
		fmt.Printf("File:   %s%s\n", decision.FilePath, decisionFileNote(m.BaseDir, decision.FilePath))
	}

	if references := decisionReferences(m, decisionID); len(references) > 0 {
		fmt.Println("\nReferenced by:")
		for _, ref := range references {
			fmt.Printf("  - %s\n", ref)
		}
	}
	return nil
}

// decisionReferences lists, sorted, the elements and relationships that
// reference the decision.
func decisionReferences(m *model.BausteinsichtModel, decisionID string) []string {
	var references []string
	flat, _ := model.FlattenElements(m)
	for elemID, elem := range flat {
		if slices.Contains(elem.Decisions, decisionID) {
			references = append(references, "element: "+elemID)
		}
	}
	for _, rel := range m.Relationships {
		if slices.Contains(rel.Decisions, decisionID) {
			references = append(references, fmt.Sprintf("relationship: %s → %s", rel.From, rel.To))
		}
	}
	sort.Strings(references)
	return references
}

func getStatusIcon(status model.ADRStatus) string {
	switch status {
	case model.ADRActive, model.ADRAccepted:
		return "✓"
	case model.ADRProposed:
		return "◯"
	case model.ADRDeprecated:
		return "⚠"
	case model.ADRSuperseded:
		return "✗"
	default:
		return "?"
	}
}

func findElementByID(m *model.BausteinsichtModel, id string) (*model.Element, bool) {
	parts := strings.Split(id, ".")
	if len(parts) == 0 {
		return nil, false
	}

	elem, ok := m.Model[parts[0]]
	if !ok {
		return nil, false
	}

	// Navigate through child elements
	current := &elem
	for _, part := range parts[1:] {
		child, ok := current.Children[part]
		if !ok {
			return nil, false
		}
		current = &child
	}

	return current, true
}

// decisionFileNote says that the file of a decision was not found (#707).
func decisionFileNote(baseDir, file string) string {
	if exists, checked := model.DecisionFileExists(baseDir, file); checked && !exists {
		return " (not found)"
	}
	return ""
}
