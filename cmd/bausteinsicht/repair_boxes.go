package main

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"strconv"

	"github.com/docToolchain/Bausteinsicht/internal/drawio"
	"github.com/spf13/cobra"
)

func newRepairBoxesCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "repair-boxes",
		Short: "Refit element text fields to their (resized) shapes",
		Long: `Finds elements whose title, technology and description text fields no longer fit their shape
— typically after the shape was widened by hand in draw.io, which leaves the text clipped — and makes the
text fields span the available width, growing a shape vertically only when the text still needs more room.

The model, the element positions and all unrelated diagram content are left untouched, and the command is
idempotent. With --dry-run it only reports what it would change. After applying it, regenerate any exports
(e.g. 'bausteinsicht export').`,
		RunE: runRepairBoxes,
	}

	cmd.Flags().Bool("dry-run", false, "Report the elements that would be refitted without writing the diagram")
	cmd.Flags().String("view", "", "Repair only the page of this view (its key); default: every page")
	addSyncPathFlags(cmd, false)

	return cmd
}

func runRepairBoxes(cmd *cobra.Command, _ []string) error {
	modelPath, _ := cmd.Flags().GetString("model")
	modelPath, err := resolveModelPath(modelPath)
	if err != nil {
		return err
	}
	drawioPath, _, err := resolveSyncPaths(cmd, modelPath)
	if err != nil {
		return err
	}
	if _, statErr := os.Stat(drawioPath); errors.Is(statErr, fs.ErrNotExist) {
		return exitWithCode(errNoDiagram(drawioPath), 2)
	}
	doc, err := drawio.LoadDocument(drawioPath)
	if isEmptyMxfileError(err) {
		return exitWithCode(errNoDiagram(drawioPath), 2)
	}
	if err != nil {
		return exitWithCode(fmt.Errorf("loading diagram: %w", err), 2)
	}

	dryRun, _ := cmd.Flags().GetBool("dry-run")
	view, _ := cmd.Flags().GetString("view")

	var repairs []drawio.BoxRepair
	found := false
	for _, page := range doc.Pages() {
		if view != "" && !(page.ID() == "view-"+view || page.ID() == view) {
			continue
		}
		found = true
		if dryRun {
			repairs = append(repairs, page.DetectBrokenBoxes()...)
		} else {
			repairs = append(repairs, page.RepairElementBoxes()...)
		}
	}
	if view != "" && !found {
		return exitWithCode(fmt.Errorf("view %q has no page in the diagram", view), 2)
	}

	return reportRepairBoxes(cmd, drawioPath, doc, repairs, dryRun)
}

// reportRepairBoxes writes the result to stdout and, unless this is a dry run,
// saves the diagram when something changed.
func reportRepairBoxes(cmd *cobra.Command, drawioPath string, doc *drawio.Document, repairs []drawio.BoxRepair, dryRun bool) error {
	out := cmd.OutOrStdout()
	if len(repairs) == 0 {
		_, _ = fmt.Fprintf(out, "All element text fields already fit their shapes: %s\n", drawioPath)
		return nil
	}

	verb := "Refitted"
	if dryRun {
		verb = "Would refit"
	}
	_, _ = fmt.Fprintf(out, "%s %d element text box(es):\n", verb, len(repairs))
	grown := 0
	for _, r := range repairs {
		_, _ = fmt.Fprintf(out, "  - %s (page %q): width %s -> %s", r.ElementID, r.Page, formatPx(r.OldWidth), formatPx(r.NewWidth))
		if r.ShapeGrewBy > 0 {
			grown++
			_, _ = fmt.Fprintf(out, "; shape grew by %s to fit the text", formatPx(r.ShapeGrewBy))
		}
		_, _ = fmt.Fprintln(out)
	}
	if grown > 0 {
		_, _ = fmt.Fprintf(out, "%d shape(s) had to grow vertically; check they do not overlap neighbouring elements.\n", grown)
	}

	if dryRun {
		_, _ = fmt.Fprintf(out, "Dry run: nothing written. Re-run without --dry-run to apply.\n")
		return nil
	}
	if err := drawio.SaveDocument(drawioPath, doc); err != nil {
		return exitWithCode(fmt.Errorf("saving diagram: %w", err), 2)
	}
	_, _ = fmt.Fprintf(out, "Wrote %s. Regenerate exports (e.g. 'bausteinsicht export') to pick up the change.\n", drawioPath)
	return nil
}

// formatPx renders a geometry value for the report as a compact pixel count
// (no trailing zeros), e.g. "160" or "162.5".
func formatPx(v float64) string {
	return strconv.FormatFloat(v, 'f', -1, 64) + "px"
}
