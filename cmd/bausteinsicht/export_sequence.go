package main

import (
	"fmt"
	"strings"

	"github.com/docToolchain/Bausteinsicht/internal/diagram"
	"github.com/docToolchain/Bausteinsicht/internal/export"
	"github.com/docToolchain/Bausteinsicht/internal/model"
	"github.com/spf13/cobra"
)

func newExportSequenceCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "export-sequence",
		Short: "Export dynamic views as PlantUML or Mermaid sequence diagrams",
		Long:  "Exports dynamic views (sequence diagrams) as PlantUML (.puml) or Mermaid (.md) text files.",
		RunE:  runExportSequence,
	}
	cmd.Flags().String("view", "", "Export only this dynamic view (by key)")
	cmd.Flags().String("diagram-format", "plantuml", "Diagram format: plantuml or mermaid")
	cmd.Flags().String("output", "", "Output directory (default: stdout)")
	addNoValidateFlag(cmd)
	return cmd
}

func runExportSequence(cmd *cobra.Command, _ []string) error {
	modelPath, _ := cmd.Flags().GetString("model")
	viewKey, _ := cmd.Flags().GetString("view")
	diagramFormat, _ := cmd.Flags().GetString("diagram-format")
	outputDir, _ := cmd.Flags().GetString("output")
	format, _ := cmd.Flags().GetString("format")

	if outputDir != "" {
		if err := validatePathContainment(outputDir); err != nil {
			return exitWithCode(fmt.Errorf("--output: %w", err), 2)
		}
	}

	modelPath, err := resolveModelPath(modelPath)
	if err != nil {
		return err
	}

	m, err := model.Load(modelPath)
	if err != nil {
		return exitWithCode(fmt.Errorf("loading model: %w", err), 2)
	}

	var ext string
	switch diagramFormat {
	case "plantuml":
		ext = "puml"
	case "mermaid":
		ext = "md"
	default:
		return exitWithCode(fmt.Errorf("unknown diagram format %q: valid values are \"plantuml\" and \"mermaid\"", diagramFormat), 2)
	}

	views, err := selectDynamicViews(m, viewKey)
	if err != nil {
		return err
	}
	if len(views) == 0 {
		_, _ = fmt.Fprintln(cmd.ErrOrStderr(), "No dynamic views defined in model.")
		return nil
	}

	flat, err := model.FlattenElements(m)
	if err != nil {
		return exitWithCode(fmt.Errorf("flattening elements: %w", err), 2)
	}

	render := func(v model.DynamicView) string {
		src := renderSequence(diagramFormat, v, flat, m)
		if src == "" {
			_, _ = fmt.Fprintf(cmd.ErrOrStderr(), "warning: view %q resolved to empty diagram\n", v.Key)
		}
		return src
	}

	// JSON output. (#631) With --output: write files and report "path"; without: report "source".
	if format == "json" {
		items := make([]exportItem, 0, len(views))
		for _, v := range views {
			content := render(v)
			if outputDir != "" {
				content = fenceForFile(ext, content)
			}
			items = append(items, exportItem{viewKey: v.Key, filename: sequenceFileName(v.Key, ext), content: content})
		}
		return emitExportItems(cmd, diagramFormat, outputDir, items)
	}

	// Text / file output.
	for _, v := range views {
		source := render(v)
		if outputDir != "" {
			source = fenceForFile(ext, source)
		}
		if err := printOrWriteExport(cmd, outputDir, sequenceFileName(v.Key, ext), source); err != nil {
			return err
		}
	}
	return nil
}

// selectDynamicViews is all dynamic views, or the one with the given key.
func selectDynamicViews(m *model.BausteinsichtModel, viewKey string) ([]model.DynamicView, error) {
	if viewKey == "" {
		return m.DynamicViews, nil
	}
	for i := range m.DynamicViews {
		if m.DynamicViews[i].Key == viewKey {
			return []model.DynamicView{m.DynamicViews[i]}, nil
		}
	}
	return nil, exitWithCode(fmt.Errorf("dynamic view %q not found", viewKey), 1)
}

func renderSequence(diagramFormat string, v model.DynamicView, flat map[string]*model.Element, m *model.BausteinsichtModel) string {
	if diagramFormat == "mermaid" {
		return diagram.RenderSequenceMermaid(v, flat, &m.Specification)
	}
	return diagram.RenderSequencePlantUML(v, flat, &m.Specification)
}

func sequenceFileName(viewKey, ext string) string {
	return "sequence-" + export.SafeViewKey(viewKey) + "." + ext
}

// fenceForFile prepares a rendered diagram for a file of the given extension: a
// Mermaid diagram in a .md file is a fenced code block, otherwise Markdown viewers
// show it as plain text and mmdc finds no diagram (#715). Other files and stdout
// get the diagram as it is.
func fenceForFile(ext, source string) string {
	if ext != "md" {
		return source
	}
	return "```mermaid\n" + strings.TrimRight(source, "\n") + "\n```\n"
}
