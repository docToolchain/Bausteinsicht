package e2e

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// docCommands returns the "bausteinsicht ..." command lines of the [source,bash]
// listings of a page, without comments and continuation lines.
func docCommands(t *testing.T, path string) []string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var cmds []string
	inListing, bash := false, false
	for _, line := range strings.Split(string(data), "\n") {
		trim := strings.TrimSpace(line)
		switch {
		case strings.HasPrefix(trim, "[source,bash"):
			bash = true
		case trim == "----":
			if inListing {
				inListing, bash = false, false
			} else {
				inListing = bash
			}
		case inListing && strings.HasPrefix(trim, "bausteinsicht "):
			trim = strings.TrimSuffix(trim, "\\")
			if i := strings.Index(trim, " #"); i >= 0 {
				trim = trim[:i]
			}
			if i := strings.Index(trim, " | "); i >= 0 {
				trim = trim[:i]
			}
			cmds = append(cmds, strings.TrimSpace(trim))
		}
	}
	return cmds
}

// TestDocumentedCommandsExist (#652): the commands and flags that the user
// documentation shows must exist. The troubleshooting guide had
// "export-diagram --format mermaid" (the flag is --diagram-format) and
// "show context" (show takes an element ID).
func TestDocumentedCommandsExist(t *testing.T) {
	bin := buildBinary(t)
	root := findModuleRoot(t)
	dir := t.TempDir()
	help := map[string]string{} // command path -> help text
	helpFor := func(words []string) (string, bool) {
		key := strings.Join(words, " ")
		if h, ok := help[key]; ok {
			return h, h != ""
		}
		out, code := runCLIAllowFail(t, bin, dir, append(append([]string{}, words...), "--help")...)
		if code != 0 {
			help[key] = ""
			return "", false
		}
		help[key] = out
		return out, true
	}
	flagRe := regexp.MustCompile(`^--[a-z][a-z0-9-]*`)
	for _, doc := range userDocs(t) {
		rel, _ := filepath.Rel(root, doc)
		for _, cmdLine := range docCommands(t, doc) {
			words := strings.Fields(cmdLine)[1:]
			// the command path: leading words that are no flags and no values
			var path []string
			for _, w := range words {
				if strings.HasPrefix(w, "-") || strings.ContainsAny(w, "<>$\"'./=") {
					break
				}
				next := append(append([]string{}, path...), w)
				if _, ok := helpFor(next); !ok {
					break
				}
				path = next
			}
			if len(path) == 0 {
				if len(words) > 0 && !strings.HasPrefix(words[0], "-") && !strings.ContainsAny(words[0], "<>$\"'") {
					t.Errorf("%s: %q: no such command", rel, cmdLine)
				}
				continue
			}
			h, _ := helpFor(path)
			global, _ := helpFor(nil)
			for _, w := range words[len(path):] {
				if f := flagRe.FindString(w); f != "" && !strings.Contains(h, f) && !strings.Contains(global, f) {
					t.Errorf("%s: %q: %s has no flag %s", rel, cmdLine, strings.Join(path, " "), f)
				}
			}
		}
	}
}
