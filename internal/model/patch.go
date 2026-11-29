package model

import (
	"bytes"
	"fmt"
	"os"
	"strings"
)

// PatchOp describes a single value replacement in a JSONC file.
type PatchOp struct {
	Path  []string // JSON path segments, e.g., ["model", "api", "technology"]
	Value string   // New JSON-encoded value, e.g., `"Go 1.24"`
}

// PatchSave reads the JSONC file at path, applies each PatchOp, and writes
// the result back atomically. Comments, formatting, and key ordering are
// preserved because only the target values are replaced in the raw text.
func PatchSave(path string, ops []PatchOp) error {
	path, err := ResolveWriteTarget(path)
	if err != nil {
		return err
	}
	data, err := os.ReadFile(path) // #nosec G304 -- path from CLI flag
	if err != nil {
		return fmt.Errorf("reading %s: %w", path, err)
	}

	for _, op := range ops {
		data, err = PatchValue(data, op.Path, op.Value)
		if err != nil {
			return fmt.Errorf("patching %v: %w", op.Path, err)
		}
	}

	return WriteFileAtomic(path, ".model-tmp-*", data)
}

// PatchInsert reads the JSONC file at path, applies a raw data transformation,
// and writes the result back atomically. Used by InsertObjectEntry and
// AppendArrayEntry for comment-preserving insertions.
func PatchInsert(path string, transform func([]byte) ([]byte, error)) error {
	path, err := ResolveWriteTarget(path)
	if err != nil {
		return err
	}
	data, err := os.ReadFile(path) // #nosec G304 -- path from CLI flag
	if err != nil {
		return fmt.Errorf("reading %s: %w", path, err)
	}

	data, err = transform(data)
	if err != nil {
		return err
	}

	return WriteFileAtomic(path, ".model-tmp-*", data)
}

// PatchValue finds the JSON value at path in JSONC data and replaces it with
// newValue. The rest of the document (comments, whitespace, key ordering)
// is preserved. Returns the patched data or an error if the path is not found.
func PatchValue(data []byte, path []string, newValue string) ([]byte, error) {
	if len(path) == 0 {
		return nil, fmt.Errorf("empty path")
	}

	start, end, err := findValueRange(data, path)
	if err != nil {
		return nil, err
	}

	result := make([]byte, 0, len(data)+len(newValue))
	result = append(result, data[:start]...)
	result = append(result, []byte(newValue)...)
	result = append(result, data[end:]...)
	return result, nil
}

// HasPath reports whether the JSONC data contains a value at path.
func HasPath(data []byte, path []string) bool {
	_, _, err := findValueRange(data, path)
	return err == nil
}

// UpsertObjectField sets key in the object at objectPath to valueJSON: an
// existing value is replaced in place, a missing key is inserted as a new
// entry. Comments and formatting around it are preserved.
func UpsertObjectField(data []byte, objectPath []string, key, valueJSON string) ([]byte, error) {
	fieldPath := append(append([]string{}, objectPath...), key)
	if HasPath(data, fieldPath) {
		return PatchValue(data, fieldPath, valueJSON)
	}
	return InsertObjectEntry(data, objectPath, key, valueJSON)
}

// findValueRange locates the byte range [start, end) of the JSON value at
// the given path within JSONC data. It handles single-line comments and
// string escaping.
func findValueRange(data []byte, path []string) (int, int, error) {
	i := 0
	n := len(data)

	for depth := 0; depth < len(path); depth++ {
		// Find the opening { of the current object.
		i = skipToChar(data, i, n, '{')
		if i >= n {
			return 0, 0, fmt.Errorf("path %v: expected object, not found", path[:depth+1])
		}
		i++ // skip '{'

		valStart, found, err := seekKey(data, i, n, path[depth])
		if err != nil {
			return 0, 0, err
		}
		switch {
		case found && depth == len(path)-1:
			// This is the target value — find its extent.
			return valStart, skipValue(data, valStart, n), nil
		case found:
			i = valStart // descend into this value (next iteration)
		case depth < len(path)-1:
			return 0, 0, fmt.Errorf("key %q not found in path %v", path[depth], path[:depth+1])
		}
	}

	return 0, 0, fmt.Errorf("path %v not found", path)
}

// seekKey scans the members of an object (i is just after its '{') for key and
// returns the offset at which the value of the key starts.
func seekKey(data []byte, i, n int, key string) (valueStart int, found bool, err error) {
	for i < n {
		i = skipWhitespaceAndComments(data, i, n)
		if i >= n || data[i] == '}' {
			break
		}

		// Read the key.
		if data[i] != '"' {
			return 0, false, fmt.Errorf("expected '\"' at offset %d", i)
		}
		keyEnd := skipString(data, i, n)
		currentKey := string(data[i+1 : keyEnd-1]) // strip quotes
		i = keyEnd

		// Skip colon.
		i = skipWhitespaceAndComments(data, i, n)
		if i >= n || data[i] != ':' {
			return 0, false, fmt.Errorf("expected ':' after key %q at offset %d", currentKey, i)
		}
		i++ // skip ':'
		i = skipWhitespaceAndComments(data, i, n)

		if currentKey == key {
			return i, true, nil
		}

		// Skip the value to move to the next key, and an optional comma.
		i = skipValue(data, i, n)
		i = skipWhitespaceAndComments(data, i, n)
		if i < n && data[i] == ',' {
			i++
		}
	}
	return 0, false, nil
}

// skipWhitespaceAndComments advances past whitespace and // comments.
func skipWhitespaceAndComments(data []byte, i, n int) int {
	for i < n {
		if data[i] == ' ' || data[i] == '\t' || data[i] == '\n' || data[i] == '\r' {
			i++
			continue
		}
		next, isComment := skipComment(data, i, n)
		if !isComment {
			break
		}
		i = next
	}
	return i
}

// skipComment skips a // or /* */ comment that starts at data[i] and returns the
// offset after it; isComment is false if data[i] does not start a comment. A
// line comment ends before the line break, an unterminated block comment
// leaves the offset at the last byte.
func skipComment(data []byte, i, n int) (next int, isComment bool) {
	if i+1 >= n || data[i] != '/' {
		return i, false
	}
	switch data[i+1] {
	case '/':
		for i < n && data[i] != '\n' {
			i++
		}
		return i, true
	case '*':
		i += 2
		for i+1 < n {
			if data[i] == '*' && data[i+1] == '/' {
				return i + 2, true
			}
			i++
		}
		return i, true
	}
	return i, false
}

// skipString skips a JSON string starting at data[i] (which must be '"')
// and returns the index after the closing quote.
func skipString(data []byte, i, n int) int {
	i++ // skip opening '"'
	for i < n {
		if data[i] == '\\' && i+1 < n {
			i += 2
			continue
		}
		if data[i] == '"' {
			return i + 1
		}
		i++
	}
	return i
}

// skipValue skips a complete JSON value (string, number, object, array, bool, null).
func skipValue(data []byte, i, n int) int {
	if i >= n {
		return i
	}
	switch data[i] {
	case '"':
		return skipString(data, i, n)
	case '{':
		return skipBraced(data, i, n, '{', '}')
	case '[':
		return skipBraced(data, i, n, '[', ']')
	default:
		// Number, bool, null — skip until delimiter.
		for i < n {
			c := data[i]
			if c == ',' || c == '}' || c == ']' || c == ' ' || c == '\t' || c == '\n' || c == '\r' {
				break
			}
			// Also stop at // or /* comment.
			if c == '/' && i+1 < n && (data[i+1] == '/' || data[i+1] == '*') {
				break
			}
			i++
		}
		return i
	}
}

// skipBraced skips a matched pair of braces/brackets, handling strings and
// comments within.
func skipBraced(data []byte, i, n int, open, closing byte) int {
	depth := 0
	for i < n {
		c := data[i]
		if c == '"' {
			i = skipString(data, i, n)
			continue
		}
		if next, isComment := skipComment(data, i, n); isComment {
			i = next
			continue
		}
		switch c {
		case open:
			depth++
		case closing:
			depth--
			if depth == 0 {
				return i + 1
			}
		}
		i++
	}
	return i
}

// InsertObjectEntry inserts a new key-value pair into the object at the given
// path. The value is inserted before the closing '}' of the target object.
// Comments and formatting are preserved.
func InsertObjectEntry(data []byte, objectPath []string, key, valueJSON string) ([]byte, error) {
	// Find the object's value range.
	start, end, err := findValueRange(data, objectPath)
	if err != nil {
		return nil, err
	}
	if data[start] != '{' {
		return nil, fmt.Errorf("value at path %v is not an object", objectPath)
	}

	// Find the closing '}' of this object (end-1 since findValueRange returns after it).
	closeBrace := end - 1
	for closeBrace > start && data[closeBrace] != '}' {
		closeBrace--
	}

	// Detect indentation from the closing brace line.
	indent := detectIndent(data, closeBrace)
	eol := detectLineEnding(data)
	valueJSON = withLineEnding(valueJSON, eol)

	// Check if the object has existing entries by scanning for non-whitespace
	// between '{' and '}'.
	hasEntries := false
	scan := start + 1
	scan = skipWhitespaceAndComments(data, scan, len(data))
	if scan < closeBrace {
		hasEntries = true
	}

	// Build the insertion text.
	if hasEntries {
		// Find the last non-whitespace/comment byte before closeBrace to
		// append a comma after the previous entry (not before the new one).
		lastContent := closeBrace - 1
		for lastContent > start && (data[lastContent] == ' ' || data[lastContent] == '\t' || data[lastContent] == '\n' || data[lastContent] == '\r') {
			lastContent--
		}

		lineStart := lastContent
		for lineStart > start && data[lineStart-1] != '\n' {
			lineStart--
		}
		commaAfter := commaInsertPoint(data, lastContent, lineStart)

		comma := ""
		if commaAfter > start && data[commaAfter] != ',' {
			comma = ","
		}
		newEntry := fmt.Sprintf("%s%s  %q: %s%s%s", eol, indent, key, valueJSON, eol, indent)
		result := make([]byte, 0, len(data)+len(comma)+len(newEntry))
		result = append(result, data[:commaAfter+1]...)
		result = append(result, []byte(comma)...)
		result = append(result, data[commaAfter+1:lastContent+1]...)
		result = append(result, []byte(newEntry)...)
		result = append(result, data[closeBrace:]...)
		return result, nil
	}

	insertion := fmt.Sprintf("%s%s  %q: %s%s%s", eol, indent, key, valueJSON, eol, indent)
	result := make([]byte, 0, len(data)+len(insertion))
	result = append(result, data[:closeBrace]...)
	result = append(result, []byte(insertion)...)
	result = append(result, data[closeBrace:]...)
	return result, nil
}

// findLineComment returns the byte offset of the first // comment in data[from:to]
// that is not inside a JSON string. Returns -1 if none found.
func findLineComment(data []byte, from, to int) int {
	i := from
	for i < to {
		if data[i] == '"' {
			i = skipString(data, i, to)
			continue
		}
		if i+1 < to && data[i] == '/' && data[i+1] == '/' {
			return i
		}
		i++
	}
	return -1
}

// commaInsertPoint returns the position after which a trailing comma should be
// inserted for the last entry ending at lastContent. When the entry's line ends
// with a // comment, the returned position is the last non-whitespace byte
// before the comment so the comma lands before it; otherwise lastContent is
// returned unchanged.
func commaInsertPoint(data []byte, lastContent, lineStart int) int {
	cp := findLineComment(data, lineStart, lastContent+1)
	if cp < 0 {
		return lastContent
	}
	pos := cp - 1
	for pos > lineStart && (data[pos] == ' ' || data[pos] == '\t') {
		pos--
	}
	return pos
}

// AppendArrayEntry appends a new value to the array at the given path.
// The value is inserted before the closing ']'. Comments and formatting
// are preserved.
func AppendArrayEntry(data []byte, arrayPath []string, valueJSON string) ([]byte, error) {
	start, end, err := findValueRange(data, arrayPath)
	if err != nil {
		return nil, err
	}
	if data[start] != '[' {
		return nil, fmt.Errorf("value at path %v is not an array", arrayPath)
	}

	// Find the closing ']'.
	closeBracket := end - 1
	for closeBracket > start && data[closeBracket] != ']' {
		closeBracket--
	}

	indent := detectIndent(data, closeBracket)
	eol := detectLineEnding(data)
	valueJSON = withLineEnding(valueJSON, eol)

	// Check if the array has existing entries.
	hasEntries := false
	scan := start + 1
	scan = skipWhitespaceAndComments(data, scan, len(data))
	if scan < closeBracket {
		hasEntries = true
	}

	if hasEntries {
		// Find the last non-whitespace byte before closeBracket to
		// append comma after the previous entry.
		lastContent := closeBracket - 1
		for lastContent > start && (data[lastContent] == ' ' || data[lastContent] == '\t' || data[lastContent] == '\n' || data[lastContent] == '\r') {
			lastContent--
		}

		lineStart := lastContent
		for lineStart > start && data[lineStart-1] != '\n' {
			lineStart--
		}
		commaAfter := commaInsertPoint(data, lastContent, lineStart)

		comma := ""
		if commaAfter > start && data[commaAfter] != ',' {
			comma = ","
		}
		newEntry := fmt.Sprintf("%s%s  %s%s%s", eol, indent, valueJSON, eol, indent)
		result := make([]byte, 0, len(data)+len(comma)+len(newEntry))
		result = append(result, data[:commaAfter+1]...)
		result = append(result, []byte(comma)...)
		result = append(result, data[commaAfter+1:lastContent+1]...)
		result = append(result, []byte(newEntry)...)
		result = append(result, data[closeBracket:]...)
		return result, nil
	}

	insertion := fmt.Sprintf("%s%s  %s%s%s", eol, indent, valueJSON, eol, indent)
	result := make([]byte, 0, len(data)+len(insertion))
	result = append(result, data[:closeBracket]...)
	result = append(result, []byte(insertion)...)
	result = append(result, data[closeBracket:]...)
	return result, nil
}

// detectIndent returns the whitespace prefix of the line containing position pos.
func detectIndent(data []byte, pos int) string {
	lineStart := pos
	for lineStart > 0 && data[lineStart-1] != '\n' {
		lineStart--
	}
	indent := ""
	for i := lineStart; i < pos; i++ {
		if data[i] == ' ' || data[i] == '\t' {
			indent += string(data[i])
		} else {
			break
		}
	}
	return indent
}

// skipToChar advances to the first occurrence of ch, skipping strings and comments.
func skipToChar(data []byte, i, n int, ch byte) int {
	for i < n {
		if data[i] == '"' {
			i = skipString(data, i, n)
			continue
		}
		if next, isComment := skipComment(data, i, n); isComment {
			i = next
			continue
		}
		if data[i] == ch {
			return i
		}
		i++
	}
	return i
}

// detectLineEnding returns the line ending that most lines of data have: "\r\n"
// if more than half of the line breaks are CRLF, otherwise "\n". Text that is
// inserted gets the same ending, so that a CRLF file does not become a mixed one
// (#729).
func detectLineEnding(data []byte) string {
	crlf := bytes.Count(data, []byte("\r\n"))
	lf := bytes.Count(data, []byte("\n"))
	if crlf > 0 && crlf*2 > lf {
		return "\r\n"
	}
	return "\n"
}

// withLineEnding gives every line break in text the line ending eol.
func withLineEnding(text, eol string) string {
	text = strings.ReplaceAll(text, "\r\n", "\n")
	if eol == "\n" {
		return text
	}
	return strings.ReplaceAll(text, "\n", eol)
}
