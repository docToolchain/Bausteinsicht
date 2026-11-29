package main

import (
	"fmt"
	"os"
	"path/filepath"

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
		Long:  "Generate the JSON Schema from model type definitions and save to schemas/bausteinsicht.schema.json (relative to the current directory). With --workspace the schema of the workspace configuration is generated instead (schemas/bausteinsicht-workspace.schema.json). Missing parent directories of the output file are created.",
		RunE:  runSchemaGenerate,
	}

	cmd.Flags().String("output", "", "Output file for the schema (parent directories are created; default: schemas/bausteinsicht.schema.json, with --workspace schemas/bausteinsicht-workspace.schema.json)")
	cmd.Flags().Bool("workspace", false, "Generate the schema of the workspace configuration instead of the model")

	return cmd
}

func runSchemaGenerate(cmd *cobra.Command, _ []string) error {
	outputFile, _ := cmd.Flags().GetString("output")
	forWorkspace, _ := cmd.Flags().GetBool("workspace")
	if outputFile == "" {
		outputFile = "schemas/bausteinsicht.schema.json"
		if forWorkspace {
			outputFile = "schemas/bausteinsicht-workspace.schema.json"
		}
	}

	// Validate output path to prevent directory traversal (SEC-001)
	if err := validatePathContainment(outputFile); err != nil {
		return exitWithCode(fmt.Errorf("--output: %w", err), 1)
	}

	// Create schema generator
	gen := schema.NewGenerator()

	// Generate schema for BausteinsichtModel, or for the workspace configuration
	schemaObj := gen.Generate(model.BausteinsichtModel{})
	if forWorkspace {
		schemaObj = gen.GenerateWorkspace()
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
