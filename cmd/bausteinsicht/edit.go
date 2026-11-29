package main

import (
	"encoding/json"
	"fmt"
	"io"

	"github.com/docToolchain/Bausteinsicht/internal/model"
	"github.com/spf13/cobra"
)

// editResult is the --format json result of rename, update and remove.
type editResult struct {
	DryRun  bool           `json:"dry_run"`
	Changes []model.Change `json:"changes"`
}

func addDryRunFlag(cmd *cobra.Command) {
	cmd.Flags().Bool("dry-run", false, "Show what would change without saving")
}

// lockAndLoadModel resolves the model path (auto-detection), takes the lock of
// the model, loads it and returns it with the validation errors it has before
// the edit (key "path|message"), so that the edit can be judged by the errors
// it adds. The caller releases the lock with the returned function.
func lockAndLoadModel(modelPath string) (string, *model.BausteinsichtModel, map[string]bool, func(), error) {
	modelPath, err := resolveModelPath(modelPath)
	if err != nil {
		return "", nil, nil, nil, err
	}
	unlock, err := lockModel(modelPath)
	if err != nil {
		return "", nil, nil, nil, exitWithCode(err, 2)
	}
	m, err := model.Load(modelPath)
	if err != nil {
		unlock()
		return "", nil, nil, nil, exitWithCode(fmt.Errorf("loading model: %w", err), 2)
	}
	known := make(map[string]bool)
	for _, e := range model.Validate(m) {
		known[e.Path+"|"+e.Message] = true
	}
	return modelPath, m, known, unlock, nil
}

// runEdit loads the model, applies one edit, refuses it if it would introduce
// validation errors, and saves it (unless --dry-run). The change is written as a
// patch of the file text, so comments and formatting stay (#685); only if the
// patch cannot be applied is the file rewritten, which is announced on stderr.
func runEdit(cmd *cobra.Command, apply func(m *model.BausteinsichtModel) ([]model.Change, error), patch func([]byte, []model.Change) ([]byte, error), afterSave ...func(cmd *cobra.Command, modelPath string, changes []model.Change)) error {
	modelPath, _ := cmd.Flags().GetString("model")
	format, _ := cmd.Flags().GetString("format")
	dryRun, _ := cmd.Flags().GetBool("dry-run")

	modelPath, m, known, unlock, err := lockAndLoadModel(modelPath)
	if err != nil {
		return err
	}
	defer unlock()

	changes, err := apply(m)
	if err != nil {
		return exitWithCode(err, 1)
	}

	introduced := 0
	for _, e := range model.Validate(m) {
		if !known[e.Path+"|"+e.Message] {
			introduced++
			_, _ = fmt.Fprintf(cmd.ErrOrStderr(), "ERROR: [%s] %s\n", e.Path, e.Message)
		}
	}
	if introduced > 0 {
		return exitWithCode(fmt.Errorf("the change would make the model invalid (%d new error(s)); nothing was saved", introduced), 1)
	}

	if !dryRun {
		if err := savePatchedChanges(cmd.ErrOrStderr(), modelPath, m, changes, patch); err != nil {
			return exitWithCode(fmt.Errorf("saving model: %w", err), 2)
		}
		for _, f := range afterSave {
			f(cmd, modelPath, changes)
		}
	}
	return printEditResult(cmd.OutOrStdout(), format, dryRun, changes)
}

func printEditResult(w io.Writer, format string, dryRun bool, changes []model.Change) error {
	if changes == nil {
		changes = []model.Change{}
	}
	if format == "json" {
		data, err := json.MarshalIndent(editResult{DryRun: dryRun, Changes: changes}, "", "  ")
		if err != nil {
			return fmt.Errorf("encoding result: %w", err)
		}
		_, err = fmt.Fprintln(w, string(data))
		return err
	}
	if dryRun {
		_, _ = fmt.Fprintf(w, "Dry run: %d change(s), nothing saved\n", len(changes))
	} else {
		_, _ = fmt.Fprintf(w, "%d change(s) saved\n", len(changes))
	}
	for _, c := range changes {
		switch {
		case c.To != "":
			_, _ = fmt.Fprintf(w, "  %s: %s -> %s\n", c.Path, c.From, c.To)
		default:
			_, _ = fmt.Fprintf(w, "  removed %s: %s\n", c.Path, c.From)
		}
	}
	return nil
}
