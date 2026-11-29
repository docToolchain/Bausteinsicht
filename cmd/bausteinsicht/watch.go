package main

import (
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"github.com/docToolchain/Bausteinsicht/internal/diagram"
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

	// Load draw.io document. If the file is an empty mxfile (no diagram
	// pages — e.g., after all views were removed), recreate it and reset
	// sync state (#175).
	var watchRecreated bool
	doc, err := drawio.LoadDocument(drawioPath)
	if err != nil {
		if isEmptyMxfileError(err) {
			fmt.Fprintln(os.Stderr, "WARNING: Draw.io file has no diagram pages, recreating structure")
			doc = drawio.NewDocument()
			watchRecreated = true
		} else {
			fmt.Fprintf(os.Stderr, "ERROR loading draw.io file: %v\n", err)
			return
		}
	}

	var state *bsync.SyncState
	if watchRecreated {
		_ = os.Remove(statePath)
		state = &bsync.SyncState{
			Elements:      make(map[string]bsync.ElementState),
			Relationships: []bsync.RelationshipState{},
		}
	} else {
		state, err = bsync.LoadState(statePath)
		if err != nil {
			fmt.Fprintf(os.Stderr, "ERROR loading sync state: %v\n", err)
			return
		}
		if err := bsync.CheckStateOwner(state, statePath, modelPath); err != nil {
			fmt.Fprintf(os.Stderr, "ERROR: %v\n", err)
			return
		}
	}

	// Load template: explicit --template flag > local template.drawio next to the
	// model > embedded default (#418).
	tmpl, err := resolveTemplate(templatePath, dir)
	if err != nil {
		fmt.Fprintf(os.Stderr, "ERROR loading template: %v\n", err)
		return
	}

	// Ensure pages exist for all views; track new pages (#184, #188, #189).
	newPageIDs := make(map[string]bool)
	for _, viewID := range model.OrderedViewKeys(m) {
		view := m.Views[viewID]
		pageID := "view-" + viewID
		if doc.GetPage(pageID) == nil {
			doc.AddPage(pageID, view.Title)
			newPageIDs[pageID] = true
		}
	}

	// Remove orphaned view pages (views deleted or renamed in model). (#143)
	bsync.RemoveOrphanedViewPages(doc, m)

	result := bsync.Run(m, doc, state, tmpl, newPageIDs)

	if err := saveModel(modelPath, m, result); err != nil {
		fmt.Fprintf(os.Stderr, "ERROR saving model: %v\n", err)
		return
	}
	if err := drawio.SaveDocument(drawioPath, doc); err != nil {
		fmt.Fprintf(os.Stderr, "ERROR saving draw.io file: %v\n", err)
		return
	}

	absModel, _ := filepath.Abs(modelPath)
	absDrawio, _ := filepath.Abs(drawioPath)
	newState, err := bsync.BuildState(m, doc, absModel, absDrawio)
	if err != nil {
		fmt.Fprintf(os.Stderr, "ERROR building sync state: %v\n", err)
		return
	}
	if err := bsync.SaveState(statePath, newState); err != nil {
		fmt.Fprintf(os.Stderr, "ERROR saving sync state: %v\n", err)
		return
	}

	// Export Mermaid diagrams if requested and sync succeeded
	if enableMermaid {
		viewKeys, diagrams, err := diagram.ExportAllViewsToMermaid(m)
		if err != nil {
			fmt.Fprintf(os.Stderr, "WARNING: Mermaid export failed: %v\n", err)
		} else {
			viewTitles := make(map[string]string)
			for _, viewKey := range viewKeys {
				if view, ok := m.Views[viewKey]; ok {
					viewTitles[viewKey] = view.Title
				}
			}
			markdownContent := diagram.WrapDiagramsInMarkdown(viewKeys, diagrams, viewTitles)
			if err := os.WriteFile(mermaidOutput, []byte(markdownContent), 0o600); err != nil {
				fmt.Fprintf(os.Stderr, "WARNING: Failed to write Mermaid file: %v\n", err)
			} else {
				fmt.Printf("[%s] Exporting Mermaid...     ✅ %s (%d views)\n", time.Now().Format("15:04:05"), mermaidOutput, len(viewKeys))
			}
		}
	}

	for _, w := range result.Warnings {
		fmt.Fprintln(os.Stderr, "WARNING:", w)
	}

	printSyncSummary(buildSyncSummary(result))
}
