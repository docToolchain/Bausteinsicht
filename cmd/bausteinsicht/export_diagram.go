package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"

	"github.com/docToolchain/Bausteinsicht/internal/diagram"
	"github.com/docToolchain/Bausteinsicht/internal/export"
	dslexport "github.com/docToolchain/Bausteinsicht/internal/exporter/structurizr"
	"github.com/docToolchain/Bausteinsicht/internal/model"
	"github.com/spf13/cobra"
)

// exportJSONEntry is the JSON shape for one exported view or sequence.
// Exactly one of Source or Path is set per entry:
//   - Source (*string, omitempty): pointer so the field is present even when the
//     diagram renders to an empty string (source-mode). nil in path-mode → omitted.
//   - Path (string, omitempty): absolute path to the written file, present in path-mode.
type exportJSONEntry struct {
	View   string  `json:"view"`
	Format string  `json:"format"`
	Source *string `json:"source,omitempty"`
	Path   string  `json:"path,omitempty"`
}

// emitExportJSON marshals entries and writes them to cmd's stdout.
// Returns a plain error; callers wrap with exitWithCode as needed.
func emitExportJSON(cmd *cobra.Command, entries []exportJSONEntry) error {
	data, err := json.MarshalIndent(entries, "", "  ")
	if err != nil {
		return fmt.Errorf("marshalling JSON output: %w", err)
	}
	data = append(data, '\n')
	if _, err := cmd.OutOrStdout().Write(data); err != nil {
		return fmt.Errorf("writing JSON output: %w", err)
	}
	return nil
}

// writeExportFile creates the parent directory if needed, writes content to
// outPath, and returns its absolute path. The absolute path is resolved before
// writing so that a failure to resolve (e.g. deleted working directory) does
// not orphan a file on disk.
func writeExportFile(outPath string, content []byte) (string, error) {
	absPath, err := filepath.Abs(outPath)
	if err != nil {
		return "", fmt.Errorf("resolving output path: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(absPath), 0750); err != nil {
		return "", fmt.Errorf("creating output directory: %w", err)
	}
	if err := os.WriteFile(absPath, content, 0600); err != nil { //nolint:gosec // output files are non-sensitive documentation
		return "", fmt.Errorf("writing output: %w", err)
	}
	return absPath, nil
}

// exportItem is one fully rendered view awaiting output.
type exportItem struct {
	viewKey  string
	filename string
	content  string
}

// emitExportItems is the shared JSON-mode tail: it rejects items whose file
// names collide, writes the files (when outputDir is set), logs "Exported:"
// lines and prints the JSON array. Callers render every view first, so a render
// error leaves no files behind; a write error part-way through can still leave
// the files written so far on disk.
func emitExportItems(cmd *cobra.Command, format, outputDir string, items []exportItem) error {
	if outputDir != "" {
		seen := make(map[string]string, len(items))
		for _, it := range items {
			if prev, dup := seen[it.filename]; dup {
				return exitWithCode(fmt.Errorf("views %q and %q both map to output file %q", prev, it.viewKey, it.filename), 1)
			}
			seen[it.filename] = it.viewKey
		}
	}
	entries := make([]exportJSONEntry, 0, len(items))
	for _, it := range items {
		entry, err := buildExportEntry(it.viewKey, format, it.content, outputDir, it.filename)
		if err != nil {
			return exitWithCode(err, 2)
		}
		if entry.Path != "" {
			_, _ = fmt.Fprintf(cmd.ErrOrStderr(), "Exported: %s\n", entry.Path)
		}
		entries = append(entries, entry)
	}
	if err := emitExportJSON(cmd, entries); err != nil {
		return exitWithCode(err, 2)
	}
	return nil
}

// buildExportEntry constructs one exportJSONEntry for a rendered view.
// In source-mode (outputDir == "") the diagram text is stored as Source.
// In path-mode the file is written and Source is cleared; Path holds the
// absolute path.
func buildExportEntry(viewKey, format, content, outputDir, filename string) (exportJSONEntry, error) {
	entry := exportJSONEntry{View: viewKey, Format: format}
	if outputDir == "" {
		entry.Source = &content
		return entry, nil
	}
	absPath, err := writeExportFile(filepath.Join(outputDir, filename), []byte(content))
	if err != nil {
		return exportJSONEntry{}, err
	}
	entry.Path = absPath
	return entry, nil
}

func newExportDiagramCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "export-diagram",
		Short: "Export views as C4 diagrams (PlantUML, Mermaid, DOT, D2, HTML5, Structurizr DSL)",
		Long:  "Exports architecture views as text-based C4 diagrams (PlantUML, Mermaid, DOT, D2), interactive HTML5 viewer, or Structurizr DSL workspace.",
		RunE:  runExportDiagram,
	}

	cmd.Flags().String("view", "", "Export only this view (by key)")
	cmd.Flags().String("diagram-format", "plantuml", "Diagram format: plantuml, mermaid, dot, d2, html, or structurizr")
	cmd.Flags().String("output", "", "Output directory (default: stdout)")
	addNoValidateFlag(cmd)

	return cmd
}

func runExportDiagram(cmd *cobra.Command, _ []string) error {
	modelPath, _ := cmd.Flags().GetString("model")
	viewKey, _ := cmd.Flags().GetString("view")
	diagramFormat, _ := cmd.Flags().GetString("diagram-format")
	outputDir, _ := cmd.Flags().GetString("output")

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

	// Read outputFormat early: needed by both the structurizr export and
	// the generic plantuml/mermaid/dot/d2/html paths further down.
	outputFormat, _ := cmd.Flags().GetString("format")

	// Structurizr DSL export: outputs the whole workspace in one file.
	if diagramFormat == "structurizr" {
		return exportStructurizrDSL(cmd, m, viewKey, outputFormat, outputDir)
	}

	if viewKey == "" {
		noteNoViews(cmd, m)
	}

	views := m.Views
	if viewKey != "" {
		v, ok := m.Views[viewKey]
		if !ok {
			return exitWithCode(fmt.Errorf("view %q not found", viewKey), 1)
		}
		views = map[string]model.View{viewKey: v}
	}

	// Warn once per view up front, regardless of which format/output branch
	// below ends up rendering it (#512).
	for key, view := range views {
		warnIfEmptyView(cmd, m, key, view)
	}

	// C4 macros are only used by the PlantUML and Mermaid renderers (#633).
	if diagramFormat == "plantuml" || diagramFormat == "mermaid" {
		warnUnmappedKinds(cmd, m, views)
	}

	// Handle new export formats (DOT, D2, HTML) — with JSON envelope support
	switch diagramFormat {
	case "dot", "d2", "html":
		return handleNewFormats(cmd, m, views, diagramFormat, outputFormat, outputDir)
	}

	return exportViewsAsText(cmd, m, views, diagramFormat, outputFormat, outputDir)
}

// exportViewsAsText exports the views as PlantUML or Mermaid text: to stdout or
// into files, or as JSON with --format json.
func exportViewsAsText(cmd *cobra.Command, m *model.BausteinsichtModel, views map[string]model.View, diagramFormat, outputFormat, outputDir string) error {
	var f diagram.Format
	var ext string
	switch diagramFormat {
	case "plantuml":
		f = diagram.PlantUML
		ext = "puml"
	case "mermaid":
		f = diagram.Mermaid
		ext = "mmd"
	default:
		return exitWithCode(fmt.Errorf("unknown diagram format %q: valid values are \"plantuml\", \"mermaid\", \"dot\", \"d2\", \"html\", or \"structurizr\"", diagramFormat), 2)
	}

	keys := sortedKeys(views)
	items := make([]exportItem, 0, len(keys))
	for _, key := range keys {
		result, fmtErr := diagram.FormatView(m, key, f)
		if fmtErr != nil {
			return exitWithCode(fmtErr, 1)
		}
		items = append(items, exportItem{viewKey: key, filename: export.SafeViewKey(key) + "." + ext, content: result})
	}

	// When --format json, output structured JSON. (#241, #631)
	// With --output: write files and report absolute "path"; without: report "source".
	if outputFormat == "json" {
		return emitExportItems(cmd, diagramFormat, outputDir, items)
	}
	for _, item := range items {
		if err := printOrWriteExport(cmd, outputDir, item.filename, item.content); err != nil {
			return err
		}
	}
	return nil
}

// exportStructurizrDSL exports the whole workspace as Structurizr DSL (not
// individual views).
func exportStructurizrDSL(cmd *cobra.Command, m *model.BausteinsichtModel, viewKey, outputFormat, outputDir string) error {
	if viewKey != "" {
		return exitWithCode(fmt.Errorf("--view is not supported with structurizr format (exports entire workspace)"), 1)
	}
	dsl := dslexport.Export(m)
	if outputFormat == "json" {
		return emitExportItems(cmd, "structurizr", outputDir, []exportItem{{viewKey: "workspace", filename: "workspace.dsl", content: dsl}})
	}
	return printOrWriteExport(cmd, outputDir, "workspace.dsl", dsl)
}

// printOrWriteExport prints the text to stdout, or, with an output directory,
// writes it to a file there and reports the absolute path on stderr.
func printOrWriteExport(cmd *cobra.Command, outputDir, filename, content string) error {
	if outputDir == "" {
		_, _ = fmt.Fprint(cmd.OutOrStdout(), content)
		return nil
	}
	absPath, writeErr := writeExportFile(filepath.Join(outputDir, filename), []byte(content))
	if writeErr != nil {
		return exitWithCode(writeErr, 2)
	}
	_, _ = fmt.Fprintf(cmd.ErrOrStderr(), "Exported: %s\n", absPath)
	return nil
}

func handleNewFormats(cmd *cobra.Command, m *model.BausteinsichtModel, views map[string]model.View, diagramFormat, outputFormat, outputDir string) error {
	var renderFunc func(*model.BausteinsichtModel, string) (string, error)
	var ext string

	switch diagramFormat {
	case "dot":
		renderFunc = diagram.RenderDOT
		ext = "dot"
	case "d2":
		renderFunc = diagram.RenderD2
		ext = "d2"
	case "html":
		renderFunc = diagram.RenderHTML
		ext = "html"
	default:
		return exitWithCode(fmt.Errorf("unsupported format: %s", diagramFormat), 2)
	}

	// fileNameFor returns the canonical output filename for a view key, shared by
	// both the JSON and non-JSON paths so both modes always write identical names.
	// DOT/D2 keep the "architecture-" prefix via OutputFileName; HTML uses no prefix.
	fileNameFor := func(key string) string {
		if diagramFormat == "html" {
			return export.SafeViewKey(key) + ".html"
		}
		return export.OutputFileName(key, ext)
	}

	// When --format json, output structured JSON. (#631)
	// With --output: write files and report absolute "path"; without: report "source".
	// Uses fileNameFor so JSON and non-JSON paths produce identical filenames per
	// format: DOT/D2 get "architecture-<key>.{dot,d2}", HTML/plantuml/mermaid get
	// "<key>.{html,puml,mmd}". This keeps the JSON "path" field consistent with the
	// file that non-JSON mode would have written to the same directory.
	// views is pre-filtered by the caller (runExportDiagram passes only the requested view(s)).
	if outputFormat == "json" {
		keys := sortedKeys(views)
		items := make([]exportItem, 0, len(keys))
		for _, key := range keys {
			result, fmtErr := renderFunc(m, key)
			if fmtErr != nil {
				return exitWithCode(fmtErr, 1)
			}
			items = append(items, exportItem{viewKey: key, filename: fileNameFor(key), content: result})
		}
		return emitExportItems(cmd, diagramFormat, outputDir, items)
	}

	// Non-JSON: export each view separately (views is pre-filtered by the caller).
	keys := sortedKeys(views)
	for _, key := range keys {
		result, err := renderFunc(m, key)
		if err != nil {
			return exitWithCode(err, 1)
		}

		if outputDir == "" {
			_, _ = fmt.Fprint(cmd.OutOrStdout(), result)
			continue
		}

		absPath, writeErr := writeExportFile(filepath.Join(outputDir, fileNameFor(key)), []byte(result))
		if writeErr != nil {
			return exitWithCode(writeErr, 2)
		}
		_, _ = fmt.Fprintf(cmd.ErrOrStderr(), "Exported: %s\n", absPath)
	}

	return nil
}

// warnIfEmptyView prints a stderr warning when a view resolves to zero
// elements, so an empty exported diagram doesn't silently look like success
// (#512: import produced views with a scope but no include list, and
// export-diagram wrote 0-node files without any indication anything was
// wrong).
func warnIfEmptyView(cmd *cobra.Command, m *model.BausteinsichtModel, key string, view model.View) {
	resolved, err := model.ResolveView(m, &view)
	if err != nil {
		return
	}
	if len(resolved) == 0 {
		_, _ = fmt.Fprintf(cmd.ErrOrStderr(),
			"WARNING: view %q resolves to 0 elements — check its scope/include/exclude; the exported diagram will be empty\n", key)
	}
}

// warnUnmappedKinds prints one stderr warning per element kind that has no C4
// macro mapping and would silently render as System(...) (#633).
func warnUnmappedKinds(cmd *cobra.Command, m *model.BausteinsichtModel, views map[string]model.View) {
	warned := map[string]bool{}
	for _, key := range sortedKeys(views) {
		kinds, err := diagram.UnmappedKinds(m, key)
		if err != nil {
			continue
		}
		for _, kind := range kinds {
			if warned[kind] {
				continue
			}
			warned[kind] = true
			if _, declared := m.Specification.Elements[kind]; declared {
				_, _ = fmt.Fprintf(cmd.ErrOrStderr(),
					"WARNING: element kind %q is not a recognised C4 kind and is rendered as System(...) — set specification.elements.%s.c4 to choose a macro\n", kind, kind)
			} else {
				_, _ = fmt.Fprintf(cmd.ErrOrStderr(),
					"WARNING: element kind %q is not declared in specification.elements and is rendered as System(...)\n", kind)
			}
		}
	}
}

func sortedKeys(views map[string]model.View) []string {
	keys := make([]string, 0, len(views))
	for k := range views {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// noteNoViews says on stderr that there is nothing to export because the model has
// no views, as export-sequence does for dynamic views; the exit code stays 0 (#737).
func noteNoViews(cmd *cobra.Command, m *model.BausteinsichtModel) {
	if len(m.Views) == 0 {
		_, _ = fmt.Fprintln(cmd.ErrOrStderr(), "No views defined in model; add one with 'bausteinsicht add view'.")
	}
}
