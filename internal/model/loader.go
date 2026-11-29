package model

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// MaxModelFileSize is the maximum allowed model file size (10 MB — SEC-006).
// XMI import uses os.ReadFile directly and is not subject to this limit.
const MaxModelFileSize = 10 * 1024 * 1024

// Load reads a JSONC file, strips comments and trailing commas, and parses it.
func Load(path string) (*BausteinsichtModel, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, fmt.Errorf("reading %s: %w", path, err)
	}
	if info.Size() > MaxModelFileSize {
		return nil, fmt.Errorf("reading %s: file size %d exceeds limit of %d bytes", path, info.Size(), MaxModelFileSize)
	}
	data, err := os.ReadFile(path) // #nosec G304 -- path from CLI flag
	if err != nil {
		return nil, fmt.Errorf("reading %s: %w", path, err)
	}
	clean := StripJSONC(data)

	// Reject null JSON root — json.Unmarshal silently accepts "null"
	// and produces a zero-value struct, which passes validation vacuously.
	trimmed := strings.TrimSpace(string(clean))
	if trimmed == "null" || trimmed == "" {
		return nil, fmt.Errorf("parsing %s: model file is empty or contains a null JSON root", path)
	}

	var m BausteinsichtModel
	if err := json.Unmarshal(clean, &m); err != nil {
		return nil, fmt.Errorf("parsing %s: %w", path, err)
	}

	m.ElementOrder = extractElementOrder(clean)
	m.UnknownFields = unknownFieldWarnings(clean)
	m.BaseDir = filepath.Dir(path)

	return &m, nil
}

// ParseModel parses the text of a model file (JSONC) like Load does, without
// the size limit and the file system; it is used to check a patched text.
func ParseModel(data []byte) (*BausteinsichtModel, error) {
	clean := StripJSONC(data)
	trimmed := strings.TrimSpace(string(clean))
	if trimmed == "null" || trimmed == "" {
		return nil, fmt.Errorf("model text is empty or contains a null JSON root")
	}
	var m BausteinsichtModel
	if err := json.Unmarshal(clean, &m); err != nil {
		return nil, err
	}
	m.ElementOrder = extractElementOrder(clean)
	m.UnknownFields = unknownFieldWarnings(clean)
	return &m, nil
}

// extractElementOrder walks the JSON with a streaming decoder to capture the
// definition order of keys in specification.elements. Go maps don't preserve
// insertion order, so we need this to determine layer assignment for layout.
func extractElementOrder(data []byte) []string {
	// Parse into a raw structure to navigate to specification.elements,
	// then re-decode that object with a streaming decoder to get key order.
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil
	}
	specRaw, ok := raw["specification"]
	if !ok {
		return nil
	}
	var spec map[string]json.RawMessage
	if err := json.Unmarshal(specRaw, &spec); err != nil {
		return nil
	}
	elemsRaw, ok := spec["elements"]
	if !ok {
		return nil
	}

	// Stream-decode the elements object to capture key order.
	dec := json.NewDecoder(bytes.NewReader(elemsRaw))
	tok, err := dec.Token() // consume opening '{'
	if err != nil {
		return nil
	}
	if d, ok := tok.(json.Delim); !ok || d != '{' {
		return nil
	}

	var order []string
	for dec.More() {
		tok, err := dec.Token()
		if err != nil {
			break
		}
		key, ok := tok.(string)
		if !ok {
			continue
		}
		order = append(order, key)
		// Skip the value (the element kind object).
		var discard json.RawMessage
		if err := dec.Decode(&discard); err != nil {
			break
		}
	}
	return order
}

// Save marshals the model and atomically writes it to path.
// Preserves any preamble (comments/whitespace before the root `{`) from the
// existing file so that users' header comments are not lost (#242).
// Uses os.CreateTemp for a randomized temp file name to prevent TOCTOU attacks.
func Save(path string, model *BausteinsichtModel) error {
	path, err := ResolveWriteTarget(path)
	if err != nil {
		return err
	}
	data, err := json.MarshalIndent(model, "", "  ")
	if err != nil {
		return fmt.Errorf("marshaling model: %w", err)
	}

	// Preserve preamble from the existing file (comments before root `{`), and its
	// line endings: a file with CRLF line endings stays one (#729). The preamble is
	// copied, it is a slice of the file's bytes.
	if existing, readErr := os.ReadFile(path); readErr == nil { // #nosec G304
		eol := detectLineEnding(existing)
		if preamble := extractPreamble(existing); len(preamble) > 0 {
			data = append(append([]byte{}, preamble...), data...)
		}
		if eol != "\n" {
			data = []byte(withLineEnding(string(data), eol))
		}
	}

	return WriteFileAtomic(path, ".model-tmp-*", data)
}

// AutoDetect finds the first *.jsonc file in dir.
func AutoDetect(dir string) (string, error) {
	matches, err := filepath.Glob(filepath.Join(dir, "*.jsonc"))
	if err != nil {
		return "", fmt.Errorf("scanning %s: %w", dir, err)
	}
	if len(matches) == 0 {
		return "", fmt.Errorf("no model file found in %s (looked for *.jsonc) — use --model to select one", dir)
	}
	if len(matches) > 1 {
		return "", fmt.Errorf("multiple .jsonc files in %s — use --model to select one", dir)
	}
	return matches[0], nil
}

// StripJSONC removes single-line comments and trailing commas from JSONC data.
// Comments inside strings are preserved.
func StripJSONC(data []byte) []byte {
	// Strip UTF-8 BOM if present.
	data = bytes.TrimPrefix(data, []byte{0xEF, 0xBB, 0xBF})

	var sb strings.Builder
	src := string(data)
	for i := 0; i < len(src); {
		switch {
		case src[i] == '"':
			// String literals — copy their content intact.
			i = copyJSONString(&sb, src, i)
		case strings.HasPrefix(src[i:], "/*"):
			i = skipBlockComment(&sb, src, i)
		case strings.HasPrefix(src[i:], "//"):
			i = skipLineComment(&sb, src, i)
		default:
			sb.WriteByte(src[i])
			i++
		}
	}

	// Remove trailing commas before } or ]
	result := trailingCommaRe.ReplaceAllString(sb.String(), "$1")
	return []byte(result)
}

// copyJSONString writes the string literal that starts at src[i] (a '"') to sb
// and returns the offset after its closing quote.
func copyJSONString(sb *strings.Builder, src string, i int) int {
	sb.WriteByte(src[i])
	i++
	for i < len(src) {
		if src[i] == '\\' && i+1 < len(src) {
			sb.WriteByte(src[i])
			sb.WriteByte(src[i+1])
			i += 2
			continue
		}
		sb.WriteByte(src[i])
		if src[i] == '"' {
			return i + 1
		}
		i++
	}
	return i
}

// skipBlockComment skips the /* */ comment that starts at src[i] and returns
// the offset after it. A comment on its own line takes the whitespace before it
// along, so no blank line remains.
func skipBlockComment(sb *strings.Builder, src string, i int) int {
	s := sb.String()
	lastNL := strings.LastIndex(s, "\n")
	if strings.TrimRight(s[lastNL+1:], " \t") == "" {
		sb.Reset()
		sb.WriteString(s[:lastNL+1])
	}
	i += 2
	for i+1 < len(src) {
		if src[i] == '*' && src[i+1] == '/' {
			return i + 2
		}
		i++
	}
	return i
}

// skipLineComment skips the // comment that starts at src[i] up to the line
// break (which stays) and drops the whitespace written before it.
func skipLineComment(sb *strings.Builder, src string, i int) int {
	trimmed := strings.TrimRight(sb.String(), " \t")
	sb.Reset()
	sb.WriteString(trimmed)
	for i < len(src) && src[i] != '\n' {
		i++
	}
	return i
}

// trailingCommaRe matches a comma optionally followed by whitespace before } or ]
var trailingCommaRe = regexp.MustCompile(`,(\s*[}\]])`)

// extractPreamble returns everything before the first `{` in the file.
// This captures comment lines and blank lines that precede the root object.
// Returns nil if there is no preamble or the file starts with `{`.
func extractPreamble(data []byte) []byte {
	for i, b := range data {
		if b == '{' {
			if i == 0 {
				return nil
			}
			return data[:i]
		}
	}
	return nil
}
