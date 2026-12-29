package main

import (
	"encoding/json"
	"fmt"
	"text/tabwriter"

	"github.com/docToolchain/Bausteinsicht/internal/snapshot"
	"github.com/spf13/cobra"
)

const (
	flagOutputFormat = "output-format"
)

func newSnapshotListCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "list",
		Short: "List all saved snapshots",
		Long:  "Display all snapshots with timestamps, messages, and element/relationship counts.",
		RunE:  runSnapshotList,
	}

	// The global --format (text|json) selects the output; --output-format is the
	// older spelling with the table default (#425) and wins when it is given.
	cmd.Flags().String(flagOutputFormat, "table", "Output format: table or json (the global --format json also selects json)")

	return cmd
}

func runSnapshotList(cmd *cobra.Command, _ []string) error {
	format, _ := cmd.Flags().GetString(flagOutputFormat)
	if global, _ := cmd.Flags().GetString("format"); !cmd.Flags().Changed(flagOutputFormat) && global == "json" {
		format = "json"
	}

	manager := snapshot.NewManager(".")
	snapshots, err := manager.List()
	if err != nil {
		return exitWithCode(fmt.Errorf("listing snapshots: %w", err), 2)
	}

	if len(snapshots) == 0 && format != "json" {
		_, _ = fmt.Fprint(cmd.OutOrStdout(), "No snapshots found.\n")
		return nil
	}

	switch format {
	case "json":
		data, err := json.MarshalIndent(snapshots, "", "  ") // fails for a timestamp outside the years 0..9999
		if err != nil {
			return exitWithCode(fmt.Errorf("marshaling snapshots: %w", err), 2)
		}
		_, _ = fmt.Fprintln(cmd.OutOrStdout(), string(data))
	case "table":
		w := tabwriter.NewWriter(cmd.OutOrStdout(), 0, 0, 2, ' ', 0)
		_, _ = fmt.Fprintln(w, "ID\tTIMESTAMP\tELEMENTS\tRELATIONSHIPS\tMESSAGE")
		for _, s := range snapshots {
			message := s.Message
			if len(message) > 30 {
				message = message[:27] + "..."
			}
			_, _ = fmt.Fprintf(w, "%s\t%s\t%d\t%d\t%s\n",
				s.ID,
				s.Timestamp.Format("2006-01-02 15:04:05"),
				s.ElementCount,
				s.RelCount,
				message,
			)
		}
		_ = w.Flush()
	default:
		return exitWithCode(fmt.Errorf("unknown format: %s", format), 2)
	}

	return nil
}
