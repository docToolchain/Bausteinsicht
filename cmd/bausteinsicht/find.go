package main

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"

	"github.com/docToolchain/Bausteinsicht/internal/model"
	"github.com/docToolchain/Bausteinsicht/internal/search"
	"github.com/spf13/cobra"
)

func newFindCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "find <query>",
		Short: "Search elements, relationships, and views by free-text query",
		Long: `Search all model objects (elements, relationships, views) for the given query.

All words in a multi-word query must match (AND semantics). Matching is
case-insensitive and partial (e.g. "pay" matches "payment-service").

Results are ranked by relevance score. Use --format json for LLM workflows.`,
		Args:          cobra.MinimumNArgs(1),
		SilenceUsage:  true,
		SilenceErrors: true,
		RunE:          runFind,
	}
	cmd.Flags().String("type", "all", "Limit results to: element, relationship, view, all")
	return cmd
}

func runFind(cmd *cobra.Command, args []string) error {
	query := strings.Join(args, " ")
	format, _ := cmd.Flags().GetString("format")
	modelPath, _ := cmd.Flags().GetString("model")
	typeFlag, _ := cmd.Flags().GetString("type")

	modelPath, err := resolveModelPath(modelPath)
	if err != nil {
		return err
	}

	m, err := model.Load(modelPath)
	if err != nil {
		return exitWithCode(err, 2)
	}

	opts := search.Options{}
	switch typeFlag {
	case "element":
		opts.Type = search.ResultElement
	case "relationship":
		opts.Type = search.ResultRelationship
	case "view":
		opts.Type = search.ResultView
	case "all", "":
		// no filter
	default:
		return exitWithCode(fmt.Errorf("unknown --type %q: use element, relationship, view, or all", typeFlag), 2)
	}

	resp := search.Run(query, m, opts)

	if format == "json" {
		data, err := json.MarshalIndent(resp, "", "  ")
		if err != nil {
			return err
		}
		_, err = fmt.Fprintln(cmd.OutOrStdout(), string(data))
		return err
	}

	return printFindText(cmd, resp)
}

func printFindText(cmd *cobra.Command, resp search.Response) error {
	_, err := io.WriteString(cmd.OutOrStdout(), formatFindText(resp))
	return err
}

// formatFindText is the text of the search results, grouped by type.
func formatFindText(resp search.Response) string {
	if resp.Total == 0 {
		return fmt.Sprintf("No results for %q.\n", resp.Query)
	}

	header := fmt.Sprintf("Search results for %q (%d match", resp.Query, resp.Total)
	if resp.Total != 1 {
		header += "es"
	}
	header += ")"
	var sb strings.Builder
	sb.WriteString(header + "\n")
	sb.WriteString(strings.Repeat("=", len(header)) + "\n\n")

	var elements, relationships, views []search.Result
	for _, r := range resp.Results {
		switch r.Type {
		case search.ResultElement:
			elements = append(elements, r)
		case search.ResultRelationship:
			relationships = append(relationships, r)
		case search.ResultView:
			views = append(views, r)
		}
	}
	writeFindGroup(&sb, "Elements", elements, func(r search.Result) string {
		extra := ""
		if r.Technology != "" {
			extra = "  technology: " + r.Technology
		}
		return fmt.Sprintf("  %-28s [%-10s]  %-35s%s  score: %d\n", r.ID, r.Kind, fmt.Sprintf("%q", r.Title), extra, r.Score)
	})
	writeFindGroup(&sb, "Relationships", relationships, func(r search.Result) string {
		label := ""
		if r.Title != "" {
			label = fmt.Sprintf("%q", r.Title)
		}
		return fmt.Sprintf("  %-28s  %s → %s  %s  score: %d\n", r.ID, r.From, r.To, label, r.Score)
	})
	writeFindGroup(&sb, "Views", views, func(r search.Result) string {
		return fmt.Sprintf("  %-28s  %-35s  score: %d\n", r.ID, fmt.Sprintf("%q", r.Title), r.Score)
	})
	return sb.String()
}

// writeFindGroup writes the results of one type under a title, if there are any.
func writeFindGroup(sb *strings.Builder, title string, results []search.Result, line func(search.Result) string) {
	if len(results) == 0 {
		return
	}
	fmt.Fprintf(sb, "%s (%d):\n", title, len(results))
	for _, r := range results {
		sb.WriteString(line(r))
	}
	sb.WriteString("\n")
}
