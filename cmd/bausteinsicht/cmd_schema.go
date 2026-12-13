package main

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/docToolchain/Bausteinsicht/internal/codegraph"
	"github.com/docToolchain/Bausteinsicht/internal/model"
	"github.com/docToolchain/Bausteinsicht/internal/schema"
	"github.com/spf13/cobra"
)

func newSchemaCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "schema",
		Short: "Manage JSON Schema for architecture models",
		Long:  "Generate and manage JSON Schema definitions for Bausteinsicht models.",
	}

	cmd.AddCommand(newSchemaGenerateCmd())

	return cmd
}

func newSchemaGenerateCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "generate",
		Short: "Generate JSON Schema from Go types",
		Long: `Generate the JSON Schema from Go type definitions.

--type model (default) generates the architecture model schema, saved to
schemas/bausteinsicht.schema.json. With --workspace the schema of the
workspace configuration is generated instead
(schemas/bausteinsicht-workspace.schema.json).

--type codegraph generates the reverse code-governance-bridge contract
schema (#562, ADR-013), saved to schemas/codegraph.schema.json.

Missing parent directories of the output file are created.`,
		RunE: runSchemaGenerate,
	}

	cmd.Flags().String("type", "model", "Schema to generate: model or codegraph")
	cmd.Flags().String("output", "", "Output file for the schema (parent directories are created; default depends on --type and --workspace)")
	cmd.Flags().Bool("workspace", false, "With --type model, generate the schema of the workspace configuration instead of the model")

	return cmd
}

func runSchemaGenerate(cmd *cobra.Command, _ []string) error {
	schemaType, _ := cmd.Flags().GetString("type")
	outputFile, _ := cmd.Flags().GetString("output")
	forWorkspace, _ := cmd.Flags().GetBool("workspace")

	gen := schema.NewGenerator()

	var (
		schemaObj  *schema.JSONSchema
		defaultOut string
	)
	switch schemaType {
	case "model":
		// Generate the model schema first, then — for --workspace — the
		// workspace schema on the SAME generator. GenerateWorkspace reuses the
		// definitions accumulated here (shared generator state), so the
		// committed workspace schema carries the full model definition set.
		schemaObj = gen.Generate(model.BausteinsichtModel{})
		defaultOut = "schemas/bausteinsicht.schema.json"
		if forWorkspace {
			schemaObj = gen.GenerateWorkspace()
			defaultOut = "schemas/bausteinsicht-workspace.schema.json"
		}
	case "codegraph":
		if forWorkspace {
			return exitWithCode(fmt.Errorf("--workspace is only valid with --type model"), 2)
		}
		schemaObj = gen.GenerateWithInfo(codegraph.CodeGraph{}, codegraph.SchemaTitle, codegraph.SchemaDescription)
		defaultOut = "schemas/codegraph.schema.json"
	default:
		return exitWithCode(fmt.Errorf("invalid --type %q: expected \"model\" or \"codegraph\"", schemaType), 2)
	}

	if outputFile == "" {
		outputFile = defaultOut
	}

	// Validate output path to prevent directory traversal (SEC-001)
	if err := validatePathContainment(outputFile); err != nil {
		return exitWithCode(fmt.Errorf("--output: %w", err), 1)
	}

	// Convert to JSON
	jsonBytes, err := schemaObj.ToJSON()
	if err != nil {
		return fmt.Errorf("failed to convert schema to JSON: %w", err)
	}

	// The default "schemas/" directory does not exist outside this repository,
	// and neither does the parent of a custom --output path (#639).
	if err := os.MkdirAll(filepath.Dir(outputFile), 0750); err != nil {
		return fmt.Errorf("failed to create output directory: %w", err)
	}

	// Write to file
	if err := os.WriteFile(outputFile, jsonBytes, 0600); err != nil {
		return fmt.Errorf("failed to write schema file: %w", err)
	}

	// Print success message
	fmt.Printf("✅ Schema generated: %s\n", outputFile)
	fmt.Printf("📊 Properties: %d\n", len(schemaObj.Properties))
	fmt.Printf("📌 Required fields: %d\n", len(schemaObj.Required))

	return nil
}
