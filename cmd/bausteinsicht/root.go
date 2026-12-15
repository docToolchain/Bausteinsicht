package main

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"runtime/debug"
	"strings"

	"github.com/docToolchain/Bausteinsicht/internal/model"
	"github.com/spf13/cobra"
)

// NewRootCmd creates and returns the root cobra command with global flags.
func NewRootCmd() *cobra.Command {
	info, _ := debug.ReadBuildInfo()
	rootCmd := &cobra.Command{
		Use:     "bausteinsicht",
		Short:   "Architecture-as-code with draw.io synchronization",
		Version: buildVersion(version, info),
		PersistentPreRunE: func(cmd *cobra.Command, args []string) error {
			format, _ := cmd.Flags().GetString("format")
			format = strings.ToLower(format)
			if format != "" && format != "text" && format != "json" {
				return fmt.Errorf("unknown format %q: valid values are \"text\" and \"json\"", format)
			}
			// Normalize to lowercase for all subcommands.
			_ = cmd.Flags().Set("format", format)

			// Validate --template extension when provided.
			templatePath, _ := cmd.Flags().GetString("template")
			if templatePath != "" && filepath.Ext(templatePath) != ".drawio" {
				return fmt.Errorf("template file %q must have a .drawio extension", templatePath)
			}

			// --model and --template are typed by the user, so a relative path
			// with ".." (a model in the parent directory) is allowed (#700).
			// Output paths are still checked by validatePathContainment.

			return nil
		},
	}

	rootCmd.PersistentFlags().String("format", "text", "Output format: text or json")
	rootCmd.PersistentFlags().String("model", "", "Path to model file (.jsonc)")
	rootCmd.PersistentFlags().String("template", "", "Path to draw.io template file")
	rootCmd.PersistentFlags().Bool("verbose", false, "Enable verbose output")

	rootCmd.AddCommand(newInitCmd())
	rootCmd.AddCommand(newSyncCmd())
	rootCmd.AddCommand(newValidateCmd())
	rootCmd.AddCommand(newAddCmd())
	rootCmd.AddCommand(newRenameCmd())
	rootCmd.AddCommand(newUpdateCmd())
	rootCmd.AddCommand(newRemoveCmd())
	rootCmd.AddCommand(newWatchCmd())
	rootCmd.AddCommand(newLayoutCmd())
	rootCmd.AddCommand(newReplCmd())
	rootCmd.AddCommand(newExportCmd())
	rootCmd.AddCommand(newExportTableCmd())
	rootCmd.AddCommand(newExportDiagramCmd())
	rootCmd.AddCommand(newSchemaCmd())
	rootCmd.AddCommand(newImportCmd())
	rootCmd.AddCommand(newExportSequenceCmd())
	rootCmd.AddCommand(newFindCmd())
	rootCmd.AddCommand(newShowCmd())
	rootCmd.AddCommand(newDiffCmd())
	rootCmd.AddCommand(newChangelogCmd())
	rootCmd.AddCommand(newLintCmd())
	rootCmd.AddCommand(newStatusCmd())
	rootCmd.AddCommand(newGenerateTemplateCmd())
	rootCmd.AddCommand(newSnapshotCmd())
	rootCmd.AddCommand(newADRCmd())
	rootCmd.AddCommand(newWorkspaceCmd())
	rootCmd.AddCommand(newHealthCmd())
	rootCmd.AddCommand(newGraphCmd())
	rootCmd.AddCommand(newOverlayCmd())
	rootCmd.AddCommand(newStaleCmd())

	return rootCmd
}

type exitError struct {
	err  error
	code int
}

func (e *exitError) Error() string { return e.err.Error() }

func exitWithCode(err error, code int) *exitError {
	return &exitError{err: err, code: code}
}

// validatePathContainment normalizes a path and rejects directory traversal
// sequences that could be used to write files at unexpected locations
// (SEC-001, SEC-016).
func validatePathContainment(path string) error {
	cleaned := filepath.Clean(path)
	for _, component := range strings.Split(cleaned, string(filepath.Separator)) {
		if component == ".." {
			return fmt.Errorf("path %q contains directory traversal", path)
		}
	}
	return nil
}

// resolveModelPath returns modelPath, the value of --model, or, when it is
// empty, the single *.jsonc file of the current directory. Every command that
// needs a model uses it, so they all find the file the same way (#692).
func resolveModelPath(modelPath string) (string, error) {
	if modelPath != "" {
		return modelPath, nil
	}
	detected, err := model.AutoDetect(".")
	if err != nil {
		return "", exitWithCode(err, 2)
	}
	return detected, nil
}

// addSyncPathFlags adds --drawio, and with withState --sync-state, to a command
// that works on the diagram (and the sync state) of a model. Both default to the
// files next to the model (#650).
func addSyncPathFlags(cmd *cobra.Command, withState bool) {
	cmd.Flags().String("drawio", "", "Diagram file (default: "+defaultDrawioFile+" next to the model)")
	if withState {
		cmd.Flags().String("sync-state", "", "Sync state file (default: "+defaultSyncState+" next to the model)")
	}
}

// resolveSyncPaths returns the diagram and the sync state of a model: the value
// of --drawio and --sync-state, or the default file next to the model. A path
// given by flag is a written file and must not contain "..". One model per
// directory is the unit of work; the flags are for a directory with more models
// or for another layout (#650).
func resolveSyncPaths(cmd *cobra.Command, modelPath string) (drawioPath, statePath string, err error) {
	dir := filepath.Dir(modelPath)
	drawioPath, _ = cmd.Flags().GetString("drawio")
	statePath, _ = cmd.Flags().GetString("sync-state")
	for _, p := range []string{drawioPath, statePath} {
		if p != "" {
			if err := validatePathContainment(p); err != nil {
				return "", "", exitWithCode(err, 2)
			}
		}
	}
	if drawioPath == "" {
		drawioPath = filepath.Join(dir, defaultDrawioFile)
	}
	if statePath == "" {
		statePath = filepath.Join(dir, defaultSyncState)
	}
	return drawioPath, statePath, nil
}

// ExecuteRoot runs the root command and writes errors in the appropriate format
// (JSON or plain text) to the command's error writer.
func ExecuteRoot(cmd *cobra.Command) error {
	cmd.SilenceErrors = true
	cmd.SilenceUsage = true
	err := cmd.Execute()
	if err == nil {
		return nil
	}
	format, _ := cmd.PersistentFlags().GetString("format")
	code := 1
	if e, ok := err.(*exitError); ok {
		code = e.code
	}
	if format == "json" {
		out, _ := json.Marshal(map[string]interface{}{
			"error": err.Error(),
			"code":  code,
		})
		_, _ = fmt.Fprintln(cmd.ErrOrStderr(), string(out))
	} else {
		_, _ = fmt.Fprintln(cmd.ErrOrStderr(), err.Error())
	}
	return err
}
