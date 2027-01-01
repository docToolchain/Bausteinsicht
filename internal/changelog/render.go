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
		title:               "# Architecture Changelog\n\n",
		h2:                  "## ",
		h3:                  "### ",
		descriptionFmt:      " _{%s}_",
		addedElement:        "- **%s** `[%s]` — %s%s\n",
		removedElement:      "- ~~**%s**~~ `[%s]` — %s%s\n",
		changedElement:      "- **%s** — %s\n",
		addedRelationship:   "- %s → %s%s\n",
		removedRelationship: "- ~~%s → %s~~%s\n",
	})
}

// changelogSyntax holds what differs between the Markdown and the AsciiDoc
// changelog: the heading markers and the format of one entry of each kind
// (with its line break). descriptionFmt decorates a description that is not
// empty; an element is written with its ID, kind, title and description, a
// changed element with its ID and changes, a relationship with its ends and
// label.
type changelogSyntax struct {
	title, h2, h3                          string
	descriptionFmt                         string
	addedElement, removedElement           string
	changedElement                         string
	addedRelationship, removedRelationship string
}

// decorateDescription is the description in the syntax's form, or "" if empty.
func (syn changelogSyntax) decorateDescription(desc string) string {
	if desc == "" {
		return ""
	}
	return fmt.Sprintf(syn.descriptionFmt, desc)
}

// renderChangelog writes the changelog in the given syntax.
func renderChangelog(cl *Changelog, syn changelogSyntax) string {
	var sb strings.Builder
	sb.WriteString(syn.title)
	fmt.Fprintf(&sb, "%s%s\n\n", syn.h2, changelogDateRange(cl))

	sb.WriteString(syn.section("Added (%d elements)", cl.Elements.CountAdded(), syn.addedElementLines(cl)))
	sb.WriteString(syn.section("Removed (%d elements)", cl.Elements.CountRemoved(), syn.removedElementLines(cl)))
	sb.WriteString(syn.section("Changed (%d elements)", cl.Elements.CountChanged(), syn.changedElementLines(cl)))
	sb.WriteString(syn.section("New Relationships (%d)", cl.Relationships.CountAddedRelationships(), syn.addedRelationshipLines(cl)))
	sb.WriteString(syn.section("Removed Relationships (%d)", cl.Relationships.CountRemovedRelationships(), syn.removedRelationshipLines(cl)))

	if cl.Elements.CountAdded() == 0 && cl.Elements.CountRemoved() == 0 &&
		cl.Elements.CountChanged() == 0 && cl.Relationships.CountAddedRelationships() == 0 &&
		cl.Relationships.CountRemovedRelationships() == 0 {
		sb.WriteString("No architectural changes detected.\n")
	}
	return sb.String()
}

// section is the heading of a section with its lines and a blank line, or ""
// if the section has no entries (n == 0).
func (syn changelogSyntax) section(title string, n int, lines string) string {
	if n == 0 {
		return ""
	}
	return fmt.Sprintf("%s"+title+"\n", syn.h3, n) + lines + "\n"
}

func (syn changelogSyntax) addedElementLines(cl *Changelog) string {
	var sb strings.Builder
	for _, change := range cl.Elements.Added {
		if change.ToBe != nil {
			fmt.Fprintf(&sb, syn.addedElement, change.ID, change.ToBe.Kind, change.ToBe.Title, syn.decorateDescription(change.ToBe.Description))
		}
	}
	return sb.String()
}

func (syn changelogSyntax) removedElementLines(cl *Changelog) string {
	var sb strings.Builder
	for _, change := range cl.Elements.Removed {
		if change.AsIs != nil {
			fmt.Fprintf(&sb, syn.removedElement, change.ID, change.AsIs.Kind, change.AsIs.Title, syn.decorateDescription(change.AsIs.Description))
		}
	}
	return sb.String()
}

func (syn changelogSyntax) changedElementLines(cl *Changelog) string {
	var sb strings.Builder
	for _, change := range cl.Elements.Changed {
		if change.AsIs != nil && change.ToBe != nil {
			fmt.Fprintf(&sb, syn.changedElement, change.ID, renderElementChanges(*change.AsIs, *change.ToBe))
		}
	}
	return sb.String()
}

func (syn changelogSyntax) addedRelationshipLines(cl *Changelog) string {
	var sb strings.Builder
	for _, change := range cl.Relationships.Added {
		fmt.Fprintf(&sb, syn.addedRelationship, change.From, change.To, relationshipLabelSuffix(change.ToBe))
	}
	return sb.String()
}

func (syn changelogSyntax) removedRelationshipLines(cl *Changelog) string {
	var sb strings.Builder
	for _, change := range cl.Relationships.Removed {
		fmt.Fprintf(&sb, syn.removedRelationship, change.From, change.To, relationshipLabelSuffix(change.AsIs))
	}
	return sb.String()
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
		title:               "= Architecture Changelog\n\n",
		h2:                  "== ",
		h3:                  "=== ",
		descriptionFmt:      ": %s",
		addedElement:        "* *%s* `[%s]` – %s%s\n",
		removedElement:      "* [line-through]#*%s* `[%s]` – %s#%s\n",
		changedElement:      "* *%s* – %s\n",
		addedRelationship:   "* %s → %s%s\n",
		removedRelationship: "* [line-through]#%s → %s#%s\n",
	})
}

// RenderJSON renders the changelog as JSON
func RenderJSON(cl *Changelog) (string, error) {
	data, err := json.MarshalIndent(cl, "", "  ") // fails for a time outside the years 0..9999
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
