package main

import (
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"github.com/docToolchain/Bausteinsicht/internal/drawio"
	"github.com/docToolchain/Bausteinsicht/internal/model"
	bsync "github.com/docToolchain/Bausteinsicht/internal/sync"
	"github.com/docToolchain/Bausteinsicht/internal/watcher"
	"github.com/spf13/cobra"
)

func newWatchCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "watch",
		Short: "Watch model and diagram for changes and auto-sync",
		Long:  "Watches the model and draw.io files for changes and automatically runs a sync cycle on each change.",
		RunE:  runWatch,
	}
	cmd.Flags().Bool("mermaid", false, "Export Mermaid diagrams to Markdown file")
	cmd.Flags().String("mermaid-output", "architecture.md", "Output file for Mermaid diagrams")
	addSyncPathFlags(cmd, true)
	return cmd
}

func runWatch(cmd *cobra.Command, _ []string) error {
	modelPath, _ := cmd.Flags().GetString("model")
	templatePath, _ := cmd.Flags().GetString("template")
	enableMermaid, _ := cmd.Flags().GetBool("mermaid")
	mermaidOutput, _ := cmd.Flags().GetString("mermaid-output")

	// Auto-detect model file.
	modelPath, err := resolveModelPath(modelPath)
	if err != nil {
		return err
	}

	// The diagram and the sync state: --drawio / --sync-state, else next to the model.
	drawioPath, statePath, err := resolveSyncPaths(cmd, modelPath)
	if err != nil {
		return err
	}

	// Verify both files exist before starting the watcher.
	if _, err := os.Stat(modelPath); err != nil {
		return exitWithCode(fmt.Errorf("model file not found: %w", err), 2)
	}
	if _, err := os.Stat(drawioPath); err != nil {
		return exitWithCode(fmt.Errorf("draw.io file not found: %w", err), 2)
	}

	absModel, _ := filepath.Abs(modelPath)
	absDrawio, _ := filepath.Abs(drawioPath)

	fmt.Printf("Watching %s and %s...\n", modelPath, drawioPath)

	// Create the file watcher. Use a variable so the callback can access the watcher.
	var w *watcher.Watcher
	w, err = watcher.New(
		[]string{absModel, absDrawio},
		watcher.DefaultDebounce,
		func(changedFile string) {
			w.SetSyncing(true)
			defer w.SetSyncing(false)
			doSync(changedFile, modelPath, drawioPath, statePath, templatePath, enableMermaid, mermaidOutput)
		},
	)
	if err != nil {
		return exitWithCode(fmt.Errorf("creating watcher: %w", err), 2)
	}

	if err := w.Start(); err != nil {
		return exitWithCode(fmt.Errorf("starting watcher: %w", err), 2)
	}

	// Block until SIGINT/SIGTERM.
	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
	<-sigCh

	w.Stop()
	fmt.Println("Stopped watching.")
	return nil
}

func doSync(changedFile, modelPath, drawioPath, statePath, templatePath string, enableMermaid bool, mermaidOutput string) {
	fmt.Printf("[%s] Sync triggered by %s\n", time.Now().Format("15:04:05"), changedFile)

	dir := filepath.Dir(modelPath)

	// Hold the model lock from before the first read until the model, the diagram
	// and the state are saved, like "sync" does (#712). A lock that cannot be taken
	// skips this cycle; the next change triggers another one.
	unlock, err := lockModel(modelPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "ERROR locking model: %v\n", err)
		return
	}
	defer unlock()

	m, err := model.Load(modelPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "ERROR loading model: %v\n", err)
		return
	}

	doc, recreated, ok := loadWatchDocument(drawioPath)
	if !ok {
		return
	}
	state, ok := loadWatchState(statePath, modelPath, recreated)
	if !ok {
		return
	}

	// Load template: explicit --template flag > local template.drawio next to the
	// model > embedded default (#418).
	tmpl, err := resolveTemplate(templatePath, dir)
	if err != nil {
		fmt.Fprintf(os.Stderr, "ERROR loading template: %v\n", err)
		return
	}

	newPageIDs := ensureViewPages(doc, m)
	// Pass the model path and sync time so the forward pass keeps the view
	// metadata box populated ("Source: …<br>Last synced: …"); without them a
	// watch-triggered sync blanks it, unlike a plain `sync`.
	fwdOpts := bsync.ForwardOptions{
		ModelPath: modelPath,
		SyncTime:  time.Now().Format("2006-01-02 15:04"),
	}
	result := bsync.Run(m, doc, state, tmpl, newPageIDs, fwdOpts)

	if err := saveModel(modelPath, m, result); err != nil {
		fmt.Fprintf(os.Stderr, "ERROR saving model: %v\n", err)
		return
	}
	if err := drawio.SaveDocument(drawioPath, doc); err != nil {
		fmt.Fprintf(os.Stderr, "ERROR saving draw.io file: %v\n", err)
		return
	}
	if err := saveSyncState(m, doc, modelPath, drawioPath, statePath); err != nil {
		fmt.Fprintf(os.Stderr, "ERROR %v\n", err)
		return
	}

	// Export Mermaid diagrams if requested and sync succeeded
	if enableMermaid {
		exportWatchMermaid(m, mermaidOutput)
	}

	for _, w := range result.Warnings {
		fmt.Fprintln(os.Stderr, "WARNING:", w)
	}

	printSyncSummary(buildSyncSummary(result))
}

// loadWatchDocument loads the draw.io document. A file that is an empty mxfile
// (no diagram pages — e.g., after all views were removed) is recreated, and the
// sync state is reset with it (#175). ok is false if the cycle has to stop.
func loadWatchDocument(drawioPath string) (doc *drawio.Document, recreated, ok bool) {
	doc, err := drawio.LoadDocument(drawioPath)
	if err == nil {
		return doc, false, true
	}
	if !isEmptyMxfileError(err) {
		fmt.Fprintf(os.Stderr, "ERROR loading draw.io file: %v\n", err)
		return nil, false, false
	}
	fmt.Fprintln(os.Stderr, "WARNING: Draw.io file has no diagram pages, recreating structure")
	return drawio.NewDocument(), true, true
}

// loadWatchState loads the sync state, or an empty one if the diagram was
// recreated; ok is false if the cycle has to stop (state unreadable, or the
// state belongs to another model).
func loadWatchState(statePath, modelPath string, recreated bool) (*bsync.SyncState, bool) {
	if recreated {
		state, _ := loadSyncState(statePath, modelPath, true)
		return state, true
	}
	state, err := bsync.LoadState(statePath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "ERROR loading sync state: %v\n", err)
		return nil, false
	}
	if err := bsync.CheckStateOwner(state, statePath, modelPath); err != nil {
		fmt.Fprintf(os.Stderr, "ERROR: %v\n", err)
		return nil, false
	}
	return state, true
}

// exportWatchMermaid writes the Mermaid diagrams of the views to a Markdown file;
// a failure is a warning.
func exportWatchMermaid(m *model.BausteinsichtModel, mermaidOutput string) {
	markdown, views, err := buildMermaidMarkdown(m)
	if err != nil {
		fmt.Fprintf(os.Stderr, "WARNING: Mermaid export failed: %v\n", err)
		return
	}
	if err := os.WriteFile(mermaidOutput, []byte(markdown), 0o600); err != nil {
		fmt.Fprintf(os.Stderr, "WARNING: Failed to write Mermaid file: %v\n", err)
		return
	}
	fmt.Printf("[%s] Exporting Mermaid...     ✅ %s (%d views)\n", time.Now().Format("15:04:05"), mermaidOutput, views)
}
