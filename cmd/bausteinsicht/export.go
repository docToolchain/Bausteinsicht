package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"

	"github.com/docToolchain/Bausteinsicht/internal/drawio"
	"github.com/docToolchain/Bausteinsicht/internal/export"
	"github.com/docToolchain/Bausteinsicht/internal/model"
	"github.com/spf13/cobra"
)

func newExportCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "export",
		Short: "Export diagram views to PNG or SVG",
		Long:  "Exports draw.io diagram pages to image files using the draw.io CLI.",
		RunE:  runExport,
	}
	cmd.Flags().String("image-format", "png", "Image format: png or svg")
	cmd.Flags().String("view", "", "Export only this view (by key)")
	addSyncPathFlags(cmd, false)
	cmd.Flags().String("output", ".", "Output directory")
	cmd.Flags().Bool("embed-diagram", false, "Embed draw.io XML source in output")
	cmd.Flags().Float64("scale", 1.0, "Export scale factor (e.g. 2.0 for retina, 3.0 for print); scale > 1 requires hardware GPU")
	cmd.Flags().Duration("timeout", export.DefaultTimeout, "Time limit for the export of one view; draw.io is killed after it (0 = no limit)")
	cmd.Flags().String("drawio-path", "", "Path to the draw.io CLI binary (overrides "+export.DrawioPathEnvVar+" and auto-detection)")
	addNoValidateFlag(cmd)
	return cmd
}

type exportResultJSON struct {
	Files   []string `json:"files"`
	Errors  []string `json:"errors,omitempty"`
	Success bool     `json:"success"`
}

func runExport(cmd *cobra.Command, _ []string) error {
	format, _ := cmd.Flags().GetString("format")
	modelPath, _ := cmd.Flags().GetString("model")
	verbose, _ := cmd.Flags().GetBool("verbose")
	imageFormat, _ := cmd.Flags().GetString("image-format")
	viewFilter, _ := cmd.Flags().GetString("view")
	outputDir, _ := cmd.Flags().GetString("output")
	embedDiagram, _ := cmd.Flags().GetBool("embed-diagram")
	scale, _ := cmd.Flags().GetFloat64("scale")
	timeout, _ := cmd.Flags().GetDuration("timeout")
	drawioPathFlag, _ := cmd.Flags().GetString("drawio-path")

	if outputDir != "" {
		if err := validatePathContainment(outputDir); err != nil {
			return exitWithCode(fmt.Errorf("--output: %w", err), 2)
		}
	}

	// Validate image format.
	if imageFormat != "png" && imageFormat != "svg" {
		return exitWithCode(fmt.Errorf("unsupported image format %q; use png or svg", imageFormat), 2)
	}

	// Auto-detect model file.
	modelPath, err := resolveModelPath(modelPath)
	if err != nil {
		return err
	}

	drawioPath, _, err := resolveSyncPaths(cmd, modelPath)
	if err != nil {
		return err
	}

	doc, m, err := loadModelAndDiagramForExport(modelPath, drawioPath, viewFilter)
	if err != nil {
		return err
	}

	// Resolve draw.io CLI binary: --drawio-path flag, then
	// BAUSTEINSICHT_DRAWIO_PATH env var, then auto-detection.
	binary, err := export.ResolveDrawioBinary(drawioPathFlag)
	if err != nil {
		return exitWithCode(err, 2)
	}

	if verbose && format != "json" {
		_, _ = fmt.Fprintf(cmd.ErrOrStderr(), "Using draw.io CLI: %s\n", binary)
	}

	// Ensure output directory exists.
	if err := os.MkdirAll(outputDir, 0750); err != nil {
		return exitWithCode(fmt.Errorf("creating output directory: %w", err), 2)
	}

	exports := pagesToExport(doc, m, viewFilter)
	if len(exports) == 0 {
		return exitWithCode(fmt.Errorf("no matching pages found in draw.io file"), 2)
	}

	var files, exportErrors []string
	for _, ex := range exports {
		outFile := filepath.Join(outputDir, export.OutputFileName(ex.key, imageFormat))
		if verbose && format != "json" {
			_, _ = fmt.Fprintf(cmd.ErrOrStderr(), "Exporting view %q to %s\n", ex.key, outFile)
		}
		err := export.ExportPage(binary, export.ExportOptions{
			Format:       imageFormat,
			PageIndex:    ex.pageIndex,
			OutputPath:   outFile,
			EmbedDiagram: embedDiagram,
			InputFile:    drawioPath,
			Scale:        scale,
			Timeout:      timeout,
		})
		if err != nil {
			exportErrors = append(exportErrors, fmt.Sprintf("view %q: %v", ex.key, err))
			continue
		}
		files = append(files, outFile)
	}

	printExportResult(cmd, format, files, exportErrors)
	if len(exportErrors) > 0 {
		return exitWithCode(fmt.Errorf("%d export(s) failed", len(exportErrors)), 1)
	}
	return nil
}

// loadModelAndDiagramForExport loads the model (it must have views, and the
// requested view must exist) and the draw.io document, which gives the order of
// the pages.
func loadModelAndDiagramForExport(modelPath, drawioPath, viewFilter string) (*drawio.Document, *model.BausteinsichtModel, error) {
	m, err := model.Load(modelPath)
	if err != nil {
		return nil, nil, exitWithCode(fmt.Errorf("loading model: %w", err), 2)
	}
	if len(m.Views) == 0 {
		return nil, nil, exitWithCode(fmt.Errorf("no views to export"), 2)
	}
	if viewFilter != "" {
		if _, ok := m.Views[viewFilter]; !ok {
			return nil, nil, exitWithCode(fmt.Errorf("view %q not found in model", viewFilter), 2)
		}
	}
	doc, err := drawio.LoadDocument(drawioPath)
	if err != nil {
		return nil, nil, exitWithCode(fmt.Errorf("loading draw.io file: %w", err), 2)
	}
	return doc, m, nil
}

// viewExport is a view to export and the 1-based index of its page.
type viewExport struct {
	key       string
	pageIndex int
}

// pagesToExport finds the page of every view (or of the requested view only), in
// the order of the views.
func pagesToExport(doc *drawio.Document, m *model.BausteinsichtModel, viewFilter string) []viewExport {
	pages := doc.Pages()
	var exports []viewExport
	for _, viewKey := range model.OrderedViewKeys(m) {
		if viewFilter != "" && viewKey != viewFilter {
			continue
		}
		for i, p := range pages {
			if p.ID() == "view-"+viewKey {
				exports = append(exports, viewExport{key: viewKey, pageIndex: i + 1})
				break
			}
		}
	}
	return exports
}

// printExportResult prints the exported files and the errors, as JSON or text.
func printExportResult(cmd *cobra.Command, format string, files, exportErrors []string) {
	if format == "json" {
		result := exportResultJSON{
			Files:   files,
			Errors:  exportErrors,
			Success: len(exportErrors) == 0,
		}
		out, _ := json.MarshalIndent(result, "", "  ")
		_, _ = fmt.Fprintln(cmd.OutOrStdout(), string(out))
		return
	}
	for _, f := range files {
		_, _ = fmt.Fprintf(cmd.OutOrStdout(), "Exported: %s\n", f)
	}
	for _, e := range exportErrors {
		_, _ = fmt.Fprintf(cmd.ErrOrStderr(), "ERROR: %s\n", e)
	}
}
