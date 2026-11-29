package e2e

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/beevik/etree"
)

func readDoc(t *testing.T, rel string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(findModuleRoot(t), filepath.FromSlash(rel)))
	if err != nil {
		t.Fatalf("%s: %v", rel, err)
	}
	return string(data)
}

// TestGlossary (#652): the terms a newcomer meets are defined in one place and
// the pages that introduce them link there. "container" has three meanings and
// the glossary says so.
func TestGlossary(t *testing.T) {
	glossary := readDoc(t, "src/docs/manual/glossary.adoc")
	for _, term := range []string{
		"Element", "Kind", "Notation", "Specification", "Model", "View", "Scope", "Include",
		"Relationship", "Relationship lifting", "Element ID", "Container", "Sync", "Sync state",
		"Model wins", "Template", "draw.io", "C4", "Workspace", "Prefix", "Lock file",
	} {
		if !regexp.MustCompile(`(?m)^` + regexp.QuoteMeta(term) + `::`).MatchString(glossary) {
			t.Errorf("the glossary does not define %q", term)
		}
	}
	container := glossary[strings.Index(glossary, "Container::"):]
	for _, meaning := range []string{"C4 level", "`container: true`", "draw.io container"} {
		if !strings.Contains(container[:min(len(container), 1500)], meaning) {
			t.Errorf("the entry for Container does not explain %q", meaning)
		}
	}
	for _, page := range []string{
		"README.adoc", "src/docs/manual/start-here.adoc", "src/docs/manual/user-manual.adoc",
		"src/docs/tutorial/01_getting_started.adoc", "src/docs/tutorial/02_modeling.adoc",
	} {
		if !strings.Contains(readDoc(t, page), "glossary.") {
			t.Errorf("%s does not link to the glossary", page)
		}
	}
}

func drawioTitleCell(t *testing.T, doc *etree.Document, id string) *etree.Element {
	t.Helper()
	for _, cell := range doc.FindElements("//mxCell") {
		cid := cell.SelectAttrValue("id", "")
		if strings.HasSuffix(cid, "--"+id+"-title") || cid == id+"-title" {
			return cell
		}
	}
	t.Fatalf("no title cell of %s", id)
	return nil
}

// TestHowSyncWorks (#652): "How sync works in 5 minutes" has a table of what
// sync does for a change on each side. Every row of the table is run against the
// binary here, so the page cannot say more than the product does.
func TestHowSyncWorks(t *testing.T) {
	page := readDoc(t, "src/docs/manual/how-sync-works.adoc")
	for _, want := range []string{
		"model wins", "one model per directory", ".bausteinsicht-sync", "red dashed border",
		"Layout", "title", "is not read back", "--drawio",
	} {
		if !strings.Contains(page, want) {
			t.Errorf("how-sync-works does not mention %q", want)
		}
	}

	bin := buildBinary(t)
	newProject := func() string {
		dir := t.TempDir()
		runCLI(t, bin, dir, "init")
		runCLI(t, bin, dir, "sync")
		return dir
	}
	loadDrawio := func(dir string) *etree.Document {
		doc := etree.NewDocument()
		if err := doc.ReadFromFile(filepath.Join(dir, "architecture.drawio")); err != nil {
			t.Fatal(err)
		}
		return doc
	}
	saveDrawio := func(dir string, doc *etree.Document) {
		if err := doc.WriteToFile(filepath.Join(dir, "architecture.drawio")); err != nil {
			t.Fatal(err)
		}
	}

	t.Run("title changed in the model: the diagram follows", func(t *testing.T) {
		dir := newProject()
		runCLI(t, bin, dir, "update", "element", "--id", "customer", "--title", "Client")
		runCLI(t, bin, dir, "sync")
		if v := drawioTitleCell(t, loadDrawio(dir), "customer").SelectAttrValue("value", ""); v != "Client" {
			t.Errorf("title in draw.io = %q, want Client", v)
		}
	})

	t.Run("title changed in draw.io: the model follows", func(t *testing.T) {
		dir := newProject()
		doc := loadDrawio(dir)
		drawioTitleCell(t, doc, "customer").CreateAttr("value", "Buyer")
		saveDrawio(dir, doc)
		runCLI(t, bin, dir, "sync")
		if out := runCLI(t, bin, dir, "show", "customer"); !strings.Contains(out, "Buyer") {
			t.Errorf("model title after sync:\n%s", out)
		}
	})

	t.Run("both changed: the model wins and sync warns", func(t *testing.T) {
		dir := newProject()
		runCLI(t, bin, dir, "update", "element", "--id", "customer", "--title", "Model title")
		doc := loadDrawio(dir)
		drawioTitleCell(t, doc, "customer").CreateAttr("value", "Diagram title")
		saveDrawio(dir, doc)
		out, code := runCLIAllowFail(t, bin, dir, "sync")
		if code != 1 || !strings.Contains(page, "exit code `1`") {
			t.Errorf("sync exit code %d, want 1 (conflicts resolved), and the page must say so:\n%s", code, out)
		}
		if !strings.Contains(strings.ToLower(out), "conflict") {
			t.Errorf("sync must warn about the conflict:\n%s", out)
		}
		if v := drawioTitleCell(t, loadDrawio(dir), "customer").SelectAttrValue("value", ""); v != "Model title" {
			t.Errorf("title in draw.io = %q, the model must win", v)
		}
	})

	t.Run("element added to the model: a shape with a red dashed border", func(t *testing.T) {
		dir := newProject()
		runCLI(t, bin, dir, "add", "element", "--id", "newbox", "--kind", "actor", "--title", "New Box")
		runCLI(t, bin, dir, "add", "view", "context", "--include", "newbox")
		runCLI(t, bin, dir, "sync")
		data, _ := os.ReadFile(filepath.Join(dir, "architecture.drawio"))
		if !strings.Contains(string(data), "newbox") || !strings.Contains(string(data), "strokeColor=#FF0000") {
			t.Error("the new element must appear with strokeColor=#FF0000 (red dashed border)")
		}
	})

	t.Run("shape moved in draw.io: the model does not change", func(t *testing.T) {
		dir := newProject()
		before, _ := os.ReadFile(filepath.Join(dir, "architecture.jsonc"))
		doc := loadDrawio(dir)
		for _, g := range doc.FindElements("//object[@bausteinsicht_id='customer']/mxCell/mxGeometry") {
			g.CreateAttr("x", "777")
			g.CreateAttr("y", "555")
		}
		saveDrawio(dir, doc)
		runCLI(t, bin, dir, "sync")
		after, _ := os.ReadFile(filepath.Join(dir, "architecture.jsonc"))
		if string(before) != string(after) {
			t.Error("moving a shape must not change the model")
		}
	})

	t.Run("shape deleted in draw.io: the element is removed from the model", func(t *testing.T) {
		dir := newProject()
		doc := loadDrawio(dir)
		for _, obj := range doc.FindElements("//object[@bausteinsicht_id='email-service']") {
			obj.Parent().RemoveChild(obj)
		}
		saveDrawio(dir, doc)
		runCLI(t, bin, dir, "sync")
		if _, code := runCLIAllowFail(t, bin, dir, "show", "email-service"); code == 0 {
			t.Error("the element email-service must be gone from the model")
		}
	})
}

// TestTroubleshooting (#652): one troubleshooting source in AsciiDoc, the
// problems a beginner meets first, with the messages the tool really prints.
func TestTroubleshooting(t *testing.T) {
	page := readDoc(t, "src/docs/manual/troubleshooting.adoc")
	order := []string{"command not found", "no model file found", "parsing architecture.jsonc", "draw.io shows nothing", "red dashed border", "Sync seems to hang"}
	last := -1
	for _, heading := range order {
		i := strings.Index(page, heading)
		if i < 0 {
			t.Errorf("the troubleshooting page does not mention %q", heading)
			continue
		}
		if i < last {
			t.Errorf("%q must come before the problems listed after it (beginner problems first)", heading)
		}
		last = i
	}

	// The quoted messages are the real ones.
	bin := buildBinary(t)
	empty := t.TempDir()
	out, _ := runCLIAllowFail(t, bin, empty, "sync")
	if !strings.Contains(page, strings.SplitN(out, " in ", 2)[0]) {
		t.Errorf("the page does not quote the message of a missing model: %q", out)
	}
	broken := t.TempDir()
	if err := os.WriteFile(filepath.Join(broken, "architecture.jsonc"), []byte(`{"model": {, "a": {}}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	out, _ = runCLIAllowFail(t, bin, broken, "validate")
	const syntaxPrefix = "parsing architecture.jsonc: invalid character"
	if !strings.Contains(out, syntaxPrefix) || !strings.Contains(page, syntaxPrefix) {
		t.Errorf("the tool says %q, the page must quote %q", out, syntaxPrefix)
	}

	// One source: the Markdown file at the root only points to the page, and the
	// manual has no troubleshooting copy of its own.
	root := readDoc(t, "TROUBLESHOOTING.md")
	if len(strings.Split(strings.TrimSpace(root), "\n")) > 12 || !strings.Contains(root, "troubleshooting.adoc") {
		t.Error("TROUBLESHOOTING.md must only point to src/docs/manual/troubleshooting.adoc")
	}
	manual := readDoc(t, "src/docs/manual/user-manual.adoc")
	if strings.Contains(manual, "==== Elements appear with red dashed borders") || !strings.Contains(manual, "troubleshooting.html") {
		t.Error("the manual must link to the troubleshooting page instead of keeping its own copy")
	}
	for _, page := range []string{"README.adoc", "src/docs/manual/start-here.adoc"} {
		if !strings.Contains(readDoc(t, page), "troubleshooting.") {
			t.Errorf("%s does not link to the troubleshooting page", page)
		}
	}
}
