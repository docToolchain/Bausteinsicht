package changelog

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/docToolchain/Bausteinsicht/internal/model"
)

const (
	dateLayout = "2006-01-02"
)

// RenderMarkdown renders the changelog as Markdown
func RenderMarkdown(cl *Changelog) string {
	return renderChangelog(cl, changelogSyntax{
		title: "# Architecture Changelog\n\n",
		h2:    "## ",
		h3:    "### ",
		addedElement: func(id, kind, title, desc string) string {
			if desc != "" {
				desc = fmt.Sprintf(" _{%s}_", desc)
			}
			return fmt.Sprintf("- **%s** `[%s]` — %s%s\n", id, kind, title, desc)
		},
		removedElement: func(id, kind, title, desc string) string {
			if desc != "" {
				desc = fmt.Sprintf(" _{%s}_", desc)
			}
			return fmt.Sprintf("- ~~**%s**~~ `[%s]` — %s%s\n", id, kind, title, desc)
		},
		changedElement: func(id, changes string) string { return fmt.Sprintf("- **%s** — %s\n", id, changes) },
		addedRelationship: func(from, to, label string) string {
			return fmt.Sprintf("- %s → %s%s\n", from, to, label)
		},
		removedRelationship: func(from, to, label string) string {
			return fmt.Sprintf("- ~~%s → %s~~%s\n", from, to, label)
		},
	})
}

// changelogSyntax holds what differs between the Markdown and the AsciiDoc
// changelog: the heading markers and how one entry of each kind is written
// (every function returns the line with its line break).
type changelogSyntax struct {
	title, h2, h3                          string
	addedElement, removedElement           func(id, kind, title, desc string) string
	changedElement                         func(id, changes string) string
	addedRelationship, removedRelationship func(from, to, label string) string
}

// renderChangelog writes the changelog in the given syntax.
func renderChangelog(cl *Changelog, syn changelogSyntax) string {
	var sb strings.Builder
	sb.WriteString(syn.title)
	fmt.Fprintf(&sb, "%s%s\n\n", syn.h2, changelogDateRange(cl))

	writeChangelogSection(&sb, syn.h3, "Added (%d elements)", cl.Elements.CountAdded(), func() {
		for _, change := range cl.Elements.Added {
			if change.ToBe != nil {
				sb.WriteString(syn.addedElement(change.ID, change.ToBe.Kind, change.ToBe.Title, change.ToBe.Description))
			}
		}
	})
	writeChangelogSection(&sb, syn.h3, "Removed (%d elements)", cl.Elements.CountRemoved(), func() {
		for _, change := range cl.Elements.Removed {
			if change.AsIs != nil {
				sb.WriteString(syn.removedElement(change.ID, change.AsIs.Kind, change.AsIs.Title, change.AsIs.Description))
			}
		}
	})
	writeChangelogSection(&sb, syn.h3, "Changed (%d elements)", cl.Elements.CountChanged(), func() {
		for _, change := range cl.Elements.Changed {
			if change.AsIs != nil && change.ToBe != nil {
				sb.WriteString(syn.changedElement(change.ID, renderElementChanges(*change.AsIs, *change.ToBe)))
			}
		}
	})
	writeChangelogSection(&sb, syn.h3, "New Relationships (%d)", cl.Relationships.CountAddedRelationships(), func() {
		for _, change := range cl.Relationships.Added {
			sb.WriteString(syn.addedRelationship(change.From, change.To, relationshipLabelSuffix(change.ToBe)))
		}
	})
	writeChangelogSection(&sb, syn.h3, "Removed Relationships (%d)", cl.Relationships.CountRemovedRelationships(), func() {
		for _, change := range cl.Relationships.Removed {
			sb.WriteString(syn.removedRelationship(change.From, change.To, relationshipLabelSuffix(change.AsIs)))
		}
	})

	if cl.Elements.CountAdded() == 0 && cl.Elements.CountRemoved() == 0 &&
		cl.Elements.CountChanged() == 0 && cl.Relationships.CountAddedRelationships() == 0 &&
		cl.Relationships.CountRemovedRelationships() == 0 {
		sb.WriteString("No architectural changes detected.\n")
	}
	return sb.String()
}

// writeChangelogSection writes the heading of a section and, through entries,
// its lines, if the section has any entries (n > 0).
func writeChangelogSection(sb *strings.Builder, h3, title string, n int, entries func()) {
	if n == 0 {
		return
	}
	fmt.Fprintf(sb, "%s"+title+"\n", h3, n)
	entries()
	sb.WriteString("\n")
}

// relationshipLabelSuffix is the label of a relationship in parentheses, with a
// leading space, or "" if there is none.
func relationshipLabelSuffix(rel *model.Relationship) string {
	if rel == nil || rel.Label == "" {
		return ""
	}
	return fmt.Sprintf(" (%s)", rel.Label)
}

// changelogDateRange is the title of the changelog: the two refs, with their
// dates if both are known.
func changelogDateRange(cl *Changelog) string {
	if !cl.From.Date.IsZero() && !cl.To.Date.IsZero() {
		return fmt.Sprintf("%s → %s (%s → %s)",
			cl.From.Ref, cl.To.Ref,
			cl.From.Date.Format(dateLayout),
			cl.To.Date.Format(dateLayout))
	}
	return fmt.Sprintf("%s → %s", cl.From.Ref, cl.To.Ref)
}

// RenderAsciiDoc renders the changelog as AsciiDoc
func RenderAsciiDoc(cl *Changelog) string {
	return renderChangelog(cl, changelogSyntax{
		title: "= Architecture Changelog\n\n",
		h2:    "== ",
		h3:    "=== ",
		addedElement: func(id, kind, title, desc string) string {
			if desc != "" {
				desc = fmt.Sprintf(": %s", desc)
			}
			return fmt.Sprintf("* *%s* `[%s]` – %s%s\n", id, kind, title, desc)
		},
		removedElement: func(id, kind, title, desc string) string {
			if desc != "" {
				desc = fmt.Sprintf(": %s", desc)
			}
			return fmt.Sprintf("* [line-through]#*%s* `[%s]` – %s#%s\n", id, kind, title, desc)
		},
		changedElement: func(id, changes string) string { return fmt.Sprintf("* *%s* – %s\n", id, changes) },
		addedRelationship: func(from, to, label string) string {
			return fmt.Sprintf("* %s → %s%s\n", from, to, label)
		},
		removedRelationship: func(from, to, label string) string {
			return fmt.Sprintf("* [line-through]#%s → %s#%s\n", from, to, label)
		},
	})
}

// RenderJSON renders the changelog as JSON
func RenderJSON(cl *Changelog) (string, error) {
	data, err := json.MarshalIndent(cl, "", "  ")
	if err != nil {
		return "", err
	}
	return string(data), nil
}

// renderElementChanges formats what changed in an element
func renderElementChanges(asIs, toBe model.Element) string {
	var sb strings.Builder

	if asIs.Title != toBe.Title {
		fmt.Fprintf(&sb, "title: \"%s\" → \"%s\"; ", asIs.Title, toBe.Title)
	}
	if asIs.Kind != toBe.Kind {
		fmt.Fprintf(&sb, "kind: \"%s\" → \"%s\"; ", asIs.Kind, toBe.Kind)
	}
	if asIs.Technology != toBe.Technology {
		fmt.Fprintf(&sb, "technology: \"%s\" → \"%s\"; ", asIs.Technology, toBe.Technology)
	}
	if asIs.Description != toBe.Description {
		sb.WriteString("description: changed; ")
	}
	if asIs.Status != toBe.Status {
		fmt.Fprintf(&sb, "status: \"%s\" → \"%s\"; ", asIs.Status, toBe.Status)
	}

	result := sb.String()
	return strings.TrimSuffix(result, "; ")
}
