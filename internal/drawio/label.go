package drawio

import (
	"html"
	"strings"
	"unicode/utf8"

	"github.com/beevik/etree"
)

const (
	fontClose = "</font>"
)

// Label color constants for technology and description lines.
// These are light enough to be readable on dark C4 backgrounds (#08427B,
// #1168BD, #438DD5) while still providing contrast on the lighter
// component background (#85BBF0).
const (
	techColor = "#CCCCCC"
	descColor = "#BBBBBB"
)

// maxLabelDescLen is the maximum rune length of the description portion of an
// HTML label. HTML labels are rendered inside a fixed-size element box
// (typically 120×60 px) that has no sub-cell clipping, so descriptions must
// be kept short. The full text is always preserved in the tooltip attribute.
const maxLabelDescLen = 60

// LooksLikeLabelPreview checks only the shape of a legacy preview. The
// original text may already have been lost on a previous sync (#874).
func LooksLikeLabelPreview(s string) bool {
	return strings.HasSuffix(s, "…") && utf8.RuneCountInString(s) == maxLabelDescLen
}

// GenerateLabel creates an HTML label for draw.io elements.
// Format: <b>Title</b><br><font color="..."><i>[Technology]</i></font><br><font color="..." style="font-size:11px">Description</font>
// Technology is wrapped in square brackets per C4 convention and rendered in italic.
// Empty technology or description lines are omitted.
// The returned string is unescaped HTML; etree handles XML attribute escaping.
func GenerateLabel(title, technology, description string) string {
	var b strings.Builder
	b.WriteString("<b>" + escapeHTML(title) + "</b>")
	if technology != "" {
		b.WriteString("<br><font color=\"" + techColor + "\"><i>[" + escapeHTML(technology) + "]</i></font>")
	}
	if description != "" {
		b.WriteString("<br><font color=\"" + descColor + "\" style=\"font-size:11px\">" + escapeHTML(truncateText(description, maxLabelDescLen)) + fontClose)
	}
	return b.String()
}

// GenerateActorLabel creates a label for actor elements (just the title, no technology line).
func GenerateActorLabel(title string) string {
	return "<b>" + escapeHTML(title) + "</b>"
}

// ParseLabel extracts title, technology and description from an HTML label.
// Expected format: <b>Title</b><br><font color="#666666">[Technology]</font><br><font color="#999999">Description</font>
// Also handles legacy format without brackets around technology.
// If the label doesn't match, return the full text as title.
func ParseLabel(html string) (title, technology, description string) {
	if !strings.HasPrefix(html, "<b>") {
		return stripTags(html), "", ""
	}

	rest := html[len("<b>"):]
	closeB := strings.Index(rest, "</b>")
	if closeB < 0 {
		return stripTags(html), "", ""
	}

	titlePart := rest[:closeB]
	after := rest[closeB+len("</b>"):]

	cleanTitle := stripTags(titlePart)

	if after == "" {
		return cleanTitle, "", ""
	}

	// Parse remaining <br><font ...>...</font> segments
	segments := parseFontSegments(after)

	switch len(segments) {
	case 1:
		seg := segments[0]
		if seg.color == descColor || seg.color == "#999999" {
			// Description only (no technology)
			return cleanTitle, "", stripTags(seg.text)
		}
		// Technology (with or without brackets)
		return cleanTitle, trimBrackets(stripTags(seg.text)), ""
	case 2:
		tech := trimBrackets(stripTags(segments[0].text))
		desc := stripTags(segments[1].text)
		return cleanTitle, tech, desc
	default:
		return cleanTitle, "", ""
	}
}

type fontSegment struct {
	color string
	text  string
}

// parseFontSegments extracts consecutive <br><font color="...">...</font> segments.
func parseFontSegments(s string) []fontSegment {
	var segments []fontSegment
	for strings.HasPrefix(s, "<br>") {
		s = s[len("<br>"):]
		if !strings.HasPrefix(s, "<font") {
			break
		}
		// Extract color attribute
		colorStart := strings.Index(s, `color="`)
		if colorStart < 0 {
			break
		}
		colorStart += len(`color="`)
		colorEnd := strings.Index(s[colorStart:], `"`)
		if colorEnd < 0 {
			break
		}
		color := s[colorStart : colorStart+colorEnd]

		// Extract text content
		tagClose := strings.Index(s, ">")
		if tagClose < 0 {
			break
		}
		textStart := tagClose + 1
		endFont := strings.Index(s[textStart:], fontClose)
		if endFont < 0 {
			break
		}
		text := s[textStart : textStart+endFont]
		segments = append(segments, fontSegment{color: color, text: text})
		s = s[textStart+endFont+len(fontClose):]
	}
	return segments
}

// trimBrackets removes surrounding square brackets if present.
func trimBrackets(s string) string {
	if strings.HasPrefix(s, "[") && strings.HasSuffix(s, "]") {
		return s[1 : len(s)-1]
	}
	return s
}

// escapeHTML escapes special HTML characters in text content.
func escapeHTML(s string) string {
	s = strings.ReplaceAll(s, "&", "&amp;")
	s = strings.ReplaceAll(s, "<", "&lt;")
	s = strings.ReplaceAll(s, ">", "&gt;")
	s = strings.ReplaceAll(s, "\"", "&quot;")
	return s
}

// unescapeHTML reverses HTML entity escaping.
func unescapeHTML(s string) string {
	s = strings.ReplaceAll(s, "&quot;", "\"")
	s = strings.ReplaceAll(s, "&gt;", ">")
	s = strings.ReplaceAll(s, "&lt;", "<")
	s = strings.ReplaceAll(s, "&amp;", "&")
	return s
}

// stripTags removes HTML tags and decodes one layer of HTML entities.
// Handles '>' inside quoted attribute values correctly (SEC-008).
func stripTags(s string) string {
	var b strings.Builder
	inTag := false
	var quote rune
	for _, r := range s {
		switch {
		case inTag && quote != 0:
			if r == quote {
				quote = 0
			}
		case inTag && (r == '"' || r == '\''):
			quote = r
		case r == '<':
			inTag = true
		case r == '>' && inTag:
			inTag = false
		case !inTag:
			b.WriteRune(r)
		}
	}
	return unescapeHTML(b.String())
}

// EscapeCellText turns model text into the value of an html=1 text cell: the
// cell holds HTML, so "<", ">" and "&" must not reach draw.io as markup (#699).
func EscapeCellText(s string) string { return escapeHTML(s) }

// UnescapeCellText is the inverse of EscapeCellText: the plain text of the value
// of an html=1 text cell. It also decodes the other entities draw.io writes
// (&#39;, &nbsp;, ...).
func UnescapeCellText(s string) string { return html.UnescapeString(s) }

// CellText returns the text of a cell's value attribute as it is shown: HTML
// cells (html=1) hold escaped text, other cells show the value literally.
func CellText(cell *etree.Element) string {
	value := cell.SelectAttrValue("value", "")
	if !strings.Contains(cell.SelectAttrValue("style", ""), "html=1") {
		return value
	}
	return UnescapeCellText(value)
}
