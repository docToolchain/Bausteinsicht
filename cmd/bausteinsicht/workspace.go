package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/docToolchain/Bausteinsicht/internal/model"
	"github.com/docToolchain/Bausteinsicht/internal/workspace"
	"github.com/spf13/cobra"
)

const (
	flagFormat = "format"
	formatJSON = "json"
)

func newWorkspaceCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "workspace",
		Short: "Manage multi-model workspaces",
		Long:  "Work with multi-model workspaces combining multiple architecture models.",
	}

	cmd.AddCommand(newWorkspaceMergeCmd())
	cmd.AddCommand(newWorkspaceValidateCmd())
	cmd.AddCommand(newWorkspaceListCmd())
	cmd.AddCommand(newWorkspaceFetchCmd())

	return cmd
}

func newWorkspaceFetchCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "fetch <config-file>",
		Short: "Download the remote models of a workspace into the local cache",
		Long: `Downloads every model reference that has a "source" (https URL on a host listed in
workspace.allowedHosts) into .bausteinsicht-cache next to the configuration and records its
SHA-256 in bausteinsicht.lock. This is the only command that uses the network; merge, validate
and list read the cache and verify the hash. A model whose content differs from the lock file
is an error; --update accepts the new content and rewrites the lock file.

A token for a host is read from the environment variable BAUSTEINSICHT_FETCH_TOKEN_<HOST>
(host upper-cased, other characters replaced by "_") and sent as a bearer token.`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			update, _ := cmd.Flags().GetBool("update")
			return runWorkspaceFetch(cmd, args[0], update, workspace.NewFetcher())
		},
	}
	cmd.Flags().Bool("update", false, "Accept changed content of remote models and rewrite the lock file")
	return cmd
}

func runWorkspaceFetch(cmd *cobra.Command, configPath string, update bool, f *workspace.Fetcher) error {
	cfg, err := workspace.LoadConfig(configPath)
	if err != nil {
		return exitWithCode(fmt.Errorf("loading workspace config: %w", err), 2)
	}
	warnAboutConfig(cmd, cfg, true)
	results, err := workspace.Sync(cmd.Context(), cfg, configPath, f, update)
	if err != nil {
		return exitWithCode(fmt.Errorf("fetching remote models: %w", err), 2)
	}

	format, _ := cmd.Flags().GetString(flagFormat)
	if format == formatJSON {
		out, _ := json.Marshal(map[string]interface{}{"results": results})
		_, _ = fmt.Fprintln(cmd.OutOrStdout(), string(out))
		return nil
	}
	if len(results) == 0 {
		_, _ = fmt.Fprintln(cmd.OutOrStdout(), "No remote models in the workspace configuration.")
		return nil
	}
	for _, r := range results {
		_, _ = fmt.Fprintf(cmd.OutOrStdout(), "%s: %s (sha256 %.12s)\n", r.ID, r.Status, r.SHA256)
	}
	return nil
}

func newWorkspaceMergeCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "merge <config-file> <output-file>",
		Short: "Merge multiple models into a single unified model",
		Long: `Reads a workspace configuration file and merges all referenced models into a single output file. Element IDs are prefixed to avoid collisions.

An existing output file is only replaced with --force. The workspace configuration, its lock file and the local input models are never overwritten, not even with --force.`,
		Args: cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			force, _ := cmd.Flags().GetBool("force")
			return runWorkspaceMerge(cmd, args[0], args[1], force)
		},
	}
	cmd.Flags().Bool("force", false, "Overwrite the output file if it already exists")
	return cmd
}

// checkMergeOutput refuses an output that would destroy the workspace: the
// configuration, its lock file or a local input model (also reached through
// another path or a symbolic link), and, without force, any existing file (#708).
func checkMergeOutput(cfg *workspace.Config, configPath, outputPath string, force bool) error {
	baseDir := filepath.Dir(configPath)
	protected := []string{configPath, filepath.Join(baseDir, workspace.LockFileName)}
	for _, ref := range cfg.Models {
		if ref.Path != "" {
			protected = append(protected, filepath.Join(baseDir, ref.Path))
		}
	}
	outInfo, err := os.Stat(outputPath)
	if err != nil {
		return nil // nothing exists at the output path
	}
	for _, p := range protected {
		if info, err := os.Stat(p); err == nil && os.SameFile(info, outInfo) {
			return fmt.Errorf("output file %q would overwrite %q, which the workspace needs", outputPath, p)
		}
	}
	if !force {
		return fmt.Errorf("output file %q already exists — use --force to overwrite", outputPath)
	}
	return nil
}

func runWorkspaceMerge(cmd *cobra.Command, configPath, outputPath string, force bool) error {
	cfg, err := workspace.LoadConfig(configPath)
	if err != nil {
		return exitWithCode(fmt.Errorf("loading workspace config: %w", err), 2)
	}
	warnAboutConfig(cmd, cfg, true)

	if err := checkMergeOutput(cfg, configPath, outputPath, force); err != nil {
		return exitWithCode(err, 2)
	}

	baseDir := filepath.Dir(configPath)
	loaded, err := workspace.LoadModels(cfg, baseDir)
	if err != nil {
		return exitWithCode(fmt.Errorf("loading models: %w", err), 2)
	}

	merged, err := workspace.MergeWorkspace(cfg, loaded)
	if err != nil {
		return exitWithCode(fmt.Errorf("merging models: %w", err), 2)
	}

	// Validate merged model
	if errs := model.Validate(merged); len(errs) > 0 {
		return exitWithCode(fmt.Errorf("validation failed: %v", errs), 2)
	}

	// Save merged model
	data, err := json.MarshalIndent(merged, "", "  ")
	if err != nil {
		return exitWithCode(fmt.Errorf("marshaling merged model: %w", err), 2)
	}

	if err := os.WriteFile(outputPath, data, 0644); err != nil {
		return exitWithCode(fmt.Errorf("writing output file: %w", err), 2)
	}

	format, _ := cmd.Flags().GetString(flagFormat)
	if format == formatJSON {
		out, _ := json.Marshal(map[string]interface{}{
			"message": "Models merged successfully",
			"output":  outputPath,
			"models":  len(loaded),
		})
		_, _ = fmt.Fprintln(cmd.OutOrStdout(), string(out))
	} else {
		_, _ = fmt.Fprintf(cmd.OutOrStdout(), "Merged %d models into %s\n", len(loaded), outputPath)
	}

	return nil
}

func newWorkspaceValidateCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "validate <config-file>",
		Short: "Validate a workspace configuration",
		Long:  "Validates that a workspace configuration is well-formed and all referenced models are valid.",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runWorkspaceValidate(cmd, args[0])
		},
	}
}

func runWorkspaceValidate(cmd *cobra.Command, configPath string) error {
	cfg, err := workspace.LoadConfig(configPath)
	if err != nil {
		return exitWithCode(fmt.Errorf("loading workspace config: %w", err), 2)
	}

	// Unknown keys are errors here: a typo such as "depthh" would import more
	// than the user asked for (#805).
	warnAboutConfig(cmd, cfg, false)
	var validationErrs []error
	for _, k := range cfg.UnknownKeys {
		validationErrs = append(validationErrs, fmt.Errorf("workspace configuration: unknown key %s", k))
	}

	baseDir := filepath.Dir(configPath)
	loaded, err := workspace.LoadModels(cfg, baseDir)
	if err != nil {
		for _, e := range validationErrs {
			_, _ = fmt.Fprintln(cmd.ErrOrStderr(), e.Error())
		}
		return exitWithCode(fmt.Errorf("loading models: %w", err), 2)
	}

	// Validate each model individually
	for _, lm := range loaded {
		for _, e := range model.Validate(lm.Model) {
			validationErrs = append(validationErrs, fmt.Errorf("%s: %v", lm.Ref.ID, e))
		}
	}

	// What the individual models cannot see: IDs, prefixes, cross-model
	// relationships and workspace views (#227).
	validationErrs = append(validationErrs, workspace.ValidateWorkspace(cfg, loaded)...)

	format, _ := cmd.Flags().GetString(flagFormat)
	if len(validationErrs) > 0 {
		printWorkspaceErrors(cmd, format, validationErrs)
		return exitWithCode(fmt.Errorf("validation failed"), 2)
	}

	if format == formatJSON {
		out, _ := json.Marshal(map[string]interface{}{
			"valid":  true,
			"models": len(loaded),
		})
		_, _ = fmt.Fprintln(cmd.OutOrStdout(), string(out))
	} else {
		_, _ = fmt.Fprintf(cmd.OutOrStdout(), "✓ Workspace configuration is valid (%d models)\n", len(loaded))
	}
	return nil
}

// printWorkspaceErrors reports the validation errors, as JSON on stdout or as
// lines on stderr.
func printWorkspaceErrors(cmd *cobra.Command, format string, validationErrs []error) {
	if format == formatJSON {
		var errMsgs []string
		for _, e := range validationErrs {
			errMsgs = append(errMsgs, e.Error())
		}
		out, _ := json.Marshal(map[string]interface{}{
			"valid":  false,
			"errors": errMsgs,
		})
		_, _ = fmt.Fprintln(cmd.OutOrStdout(), string(out))
		return
	}
	for _, e := range validationErrs {
		_, _ = fmt.Fprintln(cmd.ErrOrStderr(), e.Error())
	}
}

func newWorkspaceListCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "list <config-file>",
		Short: "List models in a workspace configuration",
		Long:  "Shows all models referenced in a workspace configuration with their IDs, paths, and prefixes.",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runWorkspaceList(cmd, args[0])
		},
	}
}

func runWorkspaceList(cmd *cobra.Command, configPath string) error {
	cfg, err := workspace.LoadConfig(configPath)
	if err != nil {
		return exitWithCode(fmt.Errorf("loading workspace config: %w", err), 2)
	}
	warnAboutConfig(cmd, cfg, true)

	out := cmd.OutOrStdout()
	format, _ := cmd.Flags().GetString(flagFormat)
	if format == formatJSON {
		data, _ := json.MarshalIndent(cfg, "", "  ")
		_, _ = fmt.Fprintln(out, string(data))
		return nil
	}

	_, _ = fmt.Fprintf(out, "Workspace: %s\n", cfg.Workspace.Name)
	if cfg.Workspace.Description != "" {
		_, _ = fmt.Fprintf(out, "Description: %s\n\n", cfg.Workspace.Description)
	} else {
		_, _ = fmt.Fprint(out, "\n")
	}

	_, _ = fmt.Fprint(out, "Models:\n")
	for i, ref := range cfg.Models {
		_, _ = fmt.Fprintf(out, "  %d. %s\n", i+1, describeModelRef(ref))
	}

	if len(cfg.CrossRels) > 0 {
		_, _ = fmt.Fprintf(out, "\nCross-Model Relationships: %d\n", len(cfg.CrossRels))
	}
	if len(cfg.Views) > 0 {
		_, _ = fmt.Fprintf(out, "Workspace Views: %d\n", len(cfg.Views))
	}
	return nil
}

// describeModelRef is the line of a model of the workspace: ID, source or path,
// and the prefix, elements and depth if set.
func describeModelRef(ref workspace.ModelRef) string {
	var b strings.Builder
	if ref.Source != "" {
		fmt.Fprintf(&b, "ID: %s, Source: %s", ref.ID, ref.Source)
	} else {
		fmt.Fprintf(&b, "ID: %s, Path: %s", ref.ID, ref.Path)
	}
	if ref.Prefix != "" {
		fmt.Fprintf(&b, ", Prefix: %s", ref.Prefix)
	}
	if len(ref.Elements) > 0 {
		fmt.Fprintf(&b, ", Elements: %s", strings.Join(ref.Elements, " "))
	}
	if ref.Depth > 0 {
		fmt.Fprintf(&b, ", Depth: %d", ref.Depth)
	}
	return b.String()
}

// warnAboutConfig prints what is doubtful in the configuration and does not stop
// the command: keys that no field has (only with unknownKeysToo; "validate"
// reports them as errors itself) and remote sources that look like a branch (#805).
func warnAboutConfig(cmd *cobra.Command, cfg *workspace.Config, unknownKeysToo bool) {
	if unknownKeysToo {
		for _, k := range cfg.UnknownKeys {
			_, _ = fmt.Fprintf(cmd.ErrOrStderr(), "warning: workspace configuration: unknown key %s\n", k)
		}
	}
	for _, w := range workspace.SourceWarnings(cfg) {
		_, _ = fmt.Fprintf(cmd.ErrOrStderr(), "warning: %s\n", w)
	}
}
