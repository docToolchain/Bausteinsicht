package main

import (
	"encoding/json"
	"fmt"
	"slices"
	"sort"

	"github.com/docToolchain/Bausteinsicht/internal/model"
	"github.com/spf13/cobra"
)

type statusResult struct {
	Summary  map[string]int  `json:"summary"`
	Elements []statusElement `json:"elements"`
}

type statusElement struct {
	ID     string `json:"id"`
	Kind   string `json:"kind"`
	Title  string `json:"title"`
	Status string `json:"status"`
}

func newStatusCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "status",
		Short: "Show element lifecycle status",
		Long:  "Lists all elements and their lifecycle status (proposed, design, implementation, deployed, deprecated, archived).",
		RunE:  runStatus,
	}

	cmd.Flags().StringP("filter", "f", "", "Filter elements by status (proposed, design, implementation, deployed, deprecated, archived)")
	// Note: --model is registered as PersistentFlag on root command, not locally

	return cmd
}

func runStatus(cmd *cobra.Command, _ []string) error {
	modelPath, _ := cmd.Flags().GetString("model")
	filter, _ := cmd.Flags().GetString("filter")
	format, _ := cmd.Flags().GetString("format")

	modelPath, err := resolveModelPath(modelPath)
	if err != nil {
		return err
	}
	m, err := model.Load(modelPath)
	if err != nil {
		return exitWithCode(fmt.Errorf("loading model: %w", err), 1)
	}

	if filter != "" && !slices.Contains(model.ValidStatuses, filter) {
		return exitWithCode(
			fmt.Errorf("invalid status filter %q; valid values: %v", filter, model.ValidStatuses), 1)
	}

	flatElements, err := model.FlattenElements(m)
	if err != nil {
		return exitWithCode(fmt.Errorf("flattening model: %w", err), 1)
	}
	result := collectStatus(flatElements, filter)

	if format == "json" {
		return outputStatusJSON(cmd, result)
	}
	return outputStatusText(cmd, result)
}

// collectStatus counts the elements per status (an element without one is
// "unset") and lists them, by status, then by ID; with a filter, only the
// elements of that status.
func collectStatus(flatElements map[string]*model.Element, filter string) statusResult {
	result := statusResult{
		Summary:  make(map[string]int),
		Elements: []statusElement{},
	}
	for _, status := range model.ValidStatuses {
		result.Summary[status] = 0
	}
	result.Summary["unset"] = 0

	for id, elem := range flatElements {
		status := elem.Status
		if status == "" {
			status = "unset"
		}
		if filter != "" && status != filter {
			continue
		}
		result.Summary[status]++
		result.Elements = append(result.Elements, statusElement{
			ID:     id,
			Kind:   elem.Kind,
			Title:  elem.Title,
			Status: status,
		})
	}

	sort.Slice(result.Elements, func(i, j int) bool {
		if result.Elements[i].Status != result.Elements[j].Status {
			return result.Elements[i].Status < result.Elements[j].Status
		}
		return result.Elements[i].ID < result.Elements[j].ID
	})
	return result
}

func outputStatusJSON(cmd *cobra.Command, result statusResult) error {
	data, err := json.MarshalIndent(result, "", "  ")
	if err != nil {
		return err
	}
	_, err = fmt.Fprintln(cmd.OutOrStdout(), string(data))
	return err
}

func outputStatusText(cmd *cobra.Command, result statusResult) error {
	if _, err := fmt.Fprintf(cmd.OutOrStdout(), "Element Lifecycle Status\n"); err != nil {
		return err
	}
	if _, err := fmt.Fprintf(cmd.OutOrStdout(), "==================================================\n\n"); err != nil {
		return err
	}

	// Print summary
	for _, status := range append(model.ValidStatuses, "unset") {
		count := result.Summary[status]
		if _, err := fmt.Fprintf(cmd.OutOrStdout(), "%s (%d):\n", status, count); err != nil {
			return err
		}

		// Print elements for this status
		for _, elem := range result.Elements {
			if elem.Status == status {
				if _, err := fmt.Fprintf(cmd.OutOrStdout(), "  %-20s [%-12s] %q\n", elem.ID, elem.Kind, elem.Title); err != nil {
					return err
				}
			}
		}
		if _, err := fmt.Fprintf(cmd.OutOrStdout(), "\n"); err != nil {
			return err
		}
	}

	return outputUnknownStatuses(cmd, result)
}

// outputUnknownStatuses lists the elements whose status is not a lifecycle status
// in a section of their own, so that the sections add up to all elements (#710).
func outputUnknownStatuses(cmd *cobra.Command, result statusResult) error {
	known := map[string]bool{"unset": true}
	for _, status := range model.ValidStatuses {
		known[status] = true
	}
	var unknown []statusElement
	for _, elem := range result.Elements {
		if !known[elem.Status] {
			unknown = append(unknown, elem)
		}
	}
	if len(unknown) == 0 {
		return nil
	}
	if _, err := fmt.Fprintf(cmd.OutOrStdout(), "unknown status (%d):\n", len(unknown)); err != nil {
		return err
	}
	for _, elem := range unknown {
		if _, err := fmt.Fprintf(cmd.OutOrStdout(), "  %-20s [%-12s] %q (status %q)\n", elem.ID, elem.Kind, elem.Title, elem.Status); err != nil {
			return err
		}
	}
	_, err := fmt.Fprintf(cmd.OutOrStdout(), "\n")
	return err
}
