package main

import (
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"slices"
	"sort"
	"strings"

	"github.com/docToolchain/Bausteinsicht/internal/model"
	"github.com/spf13/cobra"
)

func newShowCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "show <element-id>",
		Short: "Show full details of a model element",
		Long: `Display all fields, relationships, and views for a single element.

The element ID uses dot-notation for nested elements (e.g. "system.backend.api").
Use 'bausteinsicht find <query>' to discover element IDs.`,
		Args:          cobra.ExactArgs(1),
		SilenceUsage:  true,
		SilenceErrors: true,
		RunE:          runShow,
	}
}

type showRelEntry struct {
	Direction string
	Other     string
	Label     string
	Kind      string
}

type showRelJSON struct {
	Direction string `json:"direction"`
	Other     string `json:"other"`
	Label     string `json:"label,omitempty"`
	Kind      string `json:"kind,omitempty"`
}

type showJSONOutput struct {
	ID          string            `json:"id"`
	Kind        string            `json:"kind"`
	Title       string            `json:"title,omitempty"`
	Description string            `json:"description,omitempty"`
	Technology  string            `json:"technology,omitempty"`
	Tags        []string          `json:"tags,omitempty"`
	Metadata    map[string]string `json:"metadata,omitempty"`
	Rels        []showRelJSON     `json:"relationships"`
	Views       []string          `json:"views"`
}

func runShow(cmd *cobra.Command, args []string) error {
	elementID := args[0]
	format, _ := cmd.Flags().GetString("format")
	modelPath, _ := cmd.Flags().GetString("model")

	modelPath, err := resolveModelPath(modelPath)
	if err != nil {
		return err
	}

	m, err := model.Load(modelPath)
	if err != nil {
		return exitWithCode(err, 2)
	}

	flat, err := model.FlattenElements(m)
	if err != nil {
		return exitWithCode(err, 2)
	}

	elem, ok := flat[elementID]
	if !ok {
		return exitWithCode(fmt.Errorf("element %q not found", elementID), 1)
	}

	var rels []showRelEntry
	for _, rel := range m.Relationships {
		if rel.From == elementID {
			rels = append(rels, showRelEntry{"→", rel.To, rel.Label, rel.Kind})
		} else if rel.To == elementID {
			rels = append(rels, showRelEntry{"←", rel.From, rel.Label, rel.Kind})
		}
	}
	sort.Slice(rels, func(i, j int) bool {
		return rels[i].Direction+rels[i].Other < rels[j].Direction+rels[j].Other
	})

	var viewKeys []string
	for key, view := range m.Views {
		for _, inc := range view.Include {
			prefix := strings.TrimSuffix(inc, ".*")
			if inc == elementID || (strings.HasSuffix(inc, ".*") && strings.HasPrefix(elementID, prefix+".")) {
				viewKeys = append(viewKeys, key)
				break
			}
		}
	}
	sort.Strings(viewKeys)

	if format == "json" {
		return printShowJSON(cmd, elementID, elem, rels, viewKeys)
	}
	return printShowText(cmd, elementID, elem, rels, viewKeys)
}

func printShowJSON(cmd *cobra.Command, id string, elem *model.Element, rels []showRelEntry, viewKeys []string) error {
	out := showJSONOutput{
		ID:          id,
		Kind:        elem.Kind,
		Title:       elem.Title,
		Description: elem.Description,
		Technology:  elem.Technology,
		Tags:        elem.Tags,
		Metadata:    elem.Metadata,
		Views:       viewKeys,
		Rels:        []showRelJSON{},
	}
	if out.Views == nil {
		out.Views = []string{}
	}
	for _, r := range rels {
		out.Rels = append(out.Rels, showRelJSON(r))
	}
	data, _ := json.MarshalIndent(out, "", "  ") // strings, slices and a string map: cannot fail
	_, err := fmt.Fprintln(cmd.OutOrStdout(), string(data))
	return err
}

// printShowText writes the text form of an element. It is built in memory and
// written once, so a failing output is reported once, at the end.
func printShowText(cmd *cobra.Command, id string, elem *model.Element, rels []showRelEntry, viewKeys []string) error {
	var b strings.Builder
	header := "Element: " + id
	fmt.Fprintln(&b, header)
	fmt.Fprintln(&b, strings.Repeat("=", len(header)))

	printField := func(label, value string) {
		if value != "" {
			fmt.Fprintf(&b, "%-14s %s\n", label+":", value)
		}
	}
	printField("Kind", elem.Kind)
	printField("Title", elem.Title)
	printField("Description", elem.Description)
	printField("Technology", elem.Technology)
	if len(elem.Tags) > 0 {
		printField("Tags", "["+strings.Join(elem.Tags, ", ")+"]")
	}
	for _, k := range slices.Sorted(maps.Keys(elem.Metadata)) {
		printField(k, elem.Metadata[k])
	}

	if len(rels) > 0 {
		fmt.Fprintln(&b, "\nRelationships:")
		for _, r := range rels {
			label := ""
			if r.Label != "" {
				label = fmt.Sprintf("  %q", r.Label)
			}
			kind := ""
			if r.Kind != "" {
				kind = "  [" + r.Kind + "]"
			}
			fmt.Fprintf(&b, "  %s %-30s%s%s\n", r.Direction, r.Other, label, kind)
		}
	}

	if len(viewKeys) > 0 {
		fmt.Fprintf(&b, "\nViews: %s\n", strings.Join(viewKeys, ", "))
	}

	_, err := io.WriteString(cmd.OutOrStdout(), b.String())
	return err
}
