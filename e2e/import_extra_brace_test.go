package e2e

import (
	"strings"
	"testing"
	"time"
)

// TestImportOfADSLWithAnExtraClosingBraceEnds covers an endless loop of the
// parser of the Structurizr and LikeC4 importers: a "}" without a "{" was never
// consumed. The import must end with an error that names the brace.
func TestImportOfADSLWithAnExtraClosingBraceEnds(t *testing.T) {
	bin := buildBinary(t)
	for _, c := range []struct{ from, file, text string }{
		{"structurizr", "x.dsl", "workspace \"w\" {\n  model {\n    u = person \"U\"\n  }\n}\n}\n"},
		{"likec4", "x.c4", "specification {\n  element person\n}\nmodel {\n  u = person \"U\"\n}\n}\n"},
	} {
		dir := t.TempDir()
		writeFile(t, dir+"/"+c.file, c.text)
		done := make(chan struct{})
		var out string
		var code int
		go func() {
			out, code = runCLIAllowFail(t, bin, dir, "import", c.file, "--from", c.from, "--output", "out.jsonc")
			close(done)
		}()
		select {
		case <-done:
		case <-time.After(30 * time.Second):
			t.Fatalf("%s: the import does not end", c.from)
		}
		if code == 0 || !strings.Contains(out, "unexpected '}'") {
			t.Errorf("%s: want an error that names the brace, got exit %d:\n%s", c.from, code, out)
		}
	}
}
