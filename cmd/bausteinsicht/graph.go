package main

import (
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"strings"

	"github.com/docToolchain/Bausteinsicht/internal/graph"
	"github.com/docToolchain/Bausteinsicht/internal/model"
	"github.com/spf13/cobra"
)

func newGraphCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "graph",
		Short: "Analyze relationship graph for cycles and dependencies",
		Long:  "Analyzes the relationship graph to detect cycles, calculate centrality metrics, and identify dependency patterns.",
		RunE:  runGraph,
	}

	cmd.Flags().String("output", "", "Output file for analysis report (default: stdout)")
	cmd.Flags().Bool("cycles-only", false, "Show only detected cycles")
	cmd.Flags().Bool("centrality", false, "Show centrality metrics for each element")

	return cmd
}

func runGraph(cmd *cobra.Command, _ []string) error {
	modelPath, _ := cmd.Flags().GetString("model")
	format, _ := cmd.Flags().GetString("format")
	outputPath, _ := cmd.Flags().GetString("output")
	cyclesOnly, _ := cmd.Flags().GetBool("cycles-only")
	showCentrality, _ := cmd.Flags().GetBool("centrality")

	modelPath, err := resolveModelPath(modelPath)
	if err != nil {
		return err
	}

	m, err := model.Load(modelPath)
	if err != nil {
		return exitWithCode(fmt.Errorf("loading model: %w", err), 2)
	}

	// Analyze graph
	analyzer := graph.NewAnalyzer(m)
	result := analyzer.Analyze()

	// Format output
	var output string

	if format == "json" {
		data, _ := json.MarshalIndent(result, "", "  ")
		output = string(data)
	} else {
		output = formatGraphReport(result, cyclesOnly, showCentrality)
	}

	// Write output
	if outputPath != "" {
		if err := os.WriteFile(outputPath, []byte(output), 0644); err != nil {
			return exitWithCode(fmt.Errorf("writing output: %w", err), 2)
		}
		_, _ = fmt.Fprintf(cmd.OutOrStdout(), "Graph analysis written to %s\n", outputPath)
	} else {
		_, _ = fmt.Fprint(cmd.OutOrStdout(), output)
	}

	return nil
}

func formatGraphReport(result *graph.GraphAnalysis, cyclesOnly, showCentrality bool) string {
	var sb strings.Builder

	sb.WriteString("Relationship Graph Analysis\n")
	sb.WriteString("===========================\n\n")

	// Summary
	sb.WriteString("Summary\n")
	sb.WriteString("-------\n")
	fmt.Fprintf(&sb, "Elements: %d\n", result.ElementCount)
	fmt.Fprintf(&sb, "Relationships: %d\n", result.RelationshipCount)
	fmt.Fprintf(&sb, "Max Dependency Depth: %d\n", result.MaxDepth)
	sb.WriteString("Graph Type: ")
	if result.IDAGValid {
		sb.WriteString("DAG (acyclic)")
	} else {
		sb.WriteString("Cyclic (contains cycles)")
	}
	sb.WriteString("\n\n")

	writeGraphCycles(&sb, result)
	if cyclesOnly {
		return sb.String()
	}
	writeGraphComponents(&sb, result)
	if showCentrality {
		writeGraphCentrality(&sb, result)
	}
	return sb.String()
}

// writeGraphCycles lists the cycles, or says that there are none.
func writeGraphCycles(sb *strings.Builder, result *graph.GraphAnalysis) {
	if len(result.Cycles) == 0 {
		sb.WriteString("No cycles detected (valid DAG)\n\n")
		return
	}
	fmt.Fprintf(sb, "Cycles Found: %d\n", len(result.Cycles))
	sb.WriteString("--------\n")
	for idx, cycle := range result.Cycles {
		fmt.Fprintf(sb, "Cycle %d (length %d): %s\n", idx+1, cycle.Length, strings.Join(cycle.Elements, " → "))
	}
	sb.WriteString("\n")
}

// writeGraphComponents lists the strongly connected components that are cycles.
func writeGraphComponents(sb *strings.Builder, result *graph.GraphAnalysis) {
	if len(result.Components) == 0 {
		return
	}
	cycleCount := 0
	for _, comp := range result.Components {
		if comp.IsCycle {
			cycleCount++
		}
	}
	fmt.Fprintf(sb, "Strongly Connected Components: %d\n", len(result.Components))
	if cycleCount > 0 {
		fmt.Fprintf(sb, "  (includes %d cycle(s))\n", cycleCount)
	}
	sb.WriteString("--------\n")
	for _, comp := range result.Components {
		if comp.IsCycle {
			fmt.Fprintf(sb, "Component %d (CYCLE): %v\n", comp.ID+1, comp.Elements)
		}
	}
	sb.WriteString("\n")
}

// writeGraphCentrality writes the centrality table, the elements with the most
// outgoing relationships first.
func writeGraphCentrality(sb *strings.Builder, result *graph.GraphAnalysis) {
	if len(result.Centrality) == 0 {
		return
	}
	sb.WriteString("Centrality Metrics\n")
	sb.WriteString("------------------\n")
	sb.WriteString("Element                | In-Degree | Out-Degree | Betweenness | Closeness\n")
	sb.WriteString("---------------------- | --------- | ---------- | ----------- | ---------\n")

	sorted := make([]graph.Centrality, len(result.Centrality))
	copy(sorted, result.Centrality)
	sort.Slice(sorted, func(i, j int) bool {
		if sorted[i].OutDegree != sorted[j].OutDegree {
			return sorted[i].OutDegree > sorted[j].OutDegree
		}
		return sorted[i].ID < sorted[j].ID
	})

	for _, c := range sorted {
		elemName := c.ID
		if len(elemName) > 22 {
			elemName = elemName[:19] + "..."
		}
		fmt.Fprintf(sb, "%-22s | %9d | %10d | %11.2f | %9.2f\n",
			elemName, c.InDegree, c.OutDegree, c.Betweenness, c.Closeness)
	}
	sb.WriteString("\n")
}
