package e2e

import (
	"image/png"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/beevik/etree"
)

// tutorialStep is a command listing of the tutorial and the output listing that
// follows it, if any.
type tutorialStep struct {
	command string
	output  string
	role    string // "" (run it), "drawio-edit" (a manual edit in draw.io comes first)
}

// tutorialSteps reads the [source,bash] listings of a tutorial together with the
// plain listing that shows their output.
func tutorialSteps(t *testing.T, rel string) []tutorialStep {
	t.Helper()
	lines := strings.Split(readDoc(t, rel), "\n")
	var steps []tutorialStep
	for i := 0; i < len(lines); i++ {
		attr := strings.TrimSpace(lines[i])
		if !strings.HasPrefix(attr, "[source,bash") {
			continue
		}
		role := ""
		if m := regexp.MustCompile(`role=([\w-]+)`).FindStringSubmatch(attr); m != nil {
			role = m[1]
		}
		listing := func(from int) (string, int) {
			var body []string
			j := from
			for j < len(lines) && strings.TrimSpace(lines[j]) != "----" {
				j++
			}
			for j++; j < len(lines) && strings.TrimSpace(lines[j]) != "----"; j++ {
				body = append(body, lines[j])
			}
			return strings.Join(body, "\n"), j
		}
		cmd, end := listing(i + 1)
		step := tutorialStep{command: strings.TrimSpace(cmd), role: role}
		// the output listing follows directly after the command listing
		k := end + 1
		for k < len(lines) && strings.TrimSpace(lines[k]) == "" {
			k++
		}
		if k < len(lines) && strings.TrimSpace(lines[k]) == "----" {
			step.output, _ = listing(k)
		}
		steps = append(steps, step)
		i = end
	}
	return steps
}

// TestTutorial01Flow (#652): "every command and every output shown here was
// executed". The test executes the commands of tutorial 01 in order in an empty
// directory and compares the output with the listing that follows (listings
// that are shortened with "..." are only checked for their first line). The step
// "change a title in draw.io" is done by the test the way the text describes it.
func TestTutorial01Flow(t *testing.T) {
	const page = "src/docs/tutorial/01_getting_started.adoc"
	bin := buildBinary(t)
	dir := t.TempDir()
	steps := tutorialSteps(t, page)
	if len(steps) < 6 {
		t.Fatalf("tutorial 01 has %d command listings, want the steps install check, init, sync, a change in the model, sync, a change in draw.io, sync", len(steps))
	}
	ran := map[string]bool{}
	for _, s := range steps {
		if !strings.HasPrefix(s.command, "bausteinsicht ") {
			t.Fatalf("a command listing of tutorial 01 does not start with bausteinsicht: %q", s.command)
		}
		if s.role == "drawio-edit" {
			doc := etree.NewDocument()
			if err := doc.ReadFromFile(filepath.Join(dir, "architecture.drawio")); err != nil {
				t.Fatal(err)
			}
			drawioTitleCell(t, doc, "customer").CreateAttr("value", "Buyer")
			if err := doc.WriteToFile(filepath.Join(dir, "architecture.drawio")); err != nil {
				t.Fatal(err)
			}
		}
		args := splitShellWords(strings.TrimPrefix(s.command, "bausteinsicht "))
		out, code := runCLIAllowFail(t, bin, dir, args...)
		if code != 0 {
			t.Errorf("%q exited with %d:\n%s", s.command, code, out)
		}
		ran[args[0]] = true
		if s.output == "" {
			continue
		}
		want := strings.TrimSpace(s.output)
		got := strings.TrimSpace(out)
		if strings.Contains(want, "...") {
			want = strings.TrimSpace(strings.SplitN(want, "\n", 2)[0])
			got = strings.TrimSpace(strings.SplitN(got, "\n", 2)[0])
		}
		if got != want {
			t.Errorf("%q: the tutorial shows\n%s\nthe tool prints\n%s", s.command, want, got)
		}
	}
	for _, cmd := range []string{"init", "sync", "update"} {
		if !ran[cmd] {
			t.Errorf("tutorial 01 does not run %q", cmd)
		}
	}
	syncs := 0
	for _, s := range steps {
		if strings.HasPrefix(s.command, "bausteinsicht sync") {
			syncs++
		}
	}
	if syncs < 3 {
		t.Errorf("tutorial 01 runs sync %d times, want 3 (first sync, after a change in the model, after a change in draw.io)", syncs)
	}
}

// TestTutorial01Structure (#652): hands-on first, the reasoning at the end, real
// screenshots of draw.io, and a statement of the time it takes.
func TestTutorial01Structure(t *testing.T) {
	text := readDoc(t, "src/docs/tutorial/01_getting_started.adoc")
	order := []string{"== Install", "== Create your first project", "== Generate the diagram", "== Open the diagram in draw.io",
		"== Change a title in the model", "== Change a title in draw.io", "== Look around", "== Why it works this way"}
	last := -1
	for _, h := range order {
		i := strings.Index(text, h)
		if i < 0 {
			t.Errorf("tutorial 01 has no section %q", h)
			continue
		}
		if i < last {
			t.Errorf("section %q is out of order", h)
		}
		last = i
	}
	if !strings.Contains(text, "minutes") {
		t.Error("tutorial 01 must say how long it takes")
	}
	root := findModuleRoot(t)
	shots := regexp.MustCompile(`(?m)^image::([^\[]+\.png)\[`).FindAllStringSubmatch(text, -1)
	if len(shots) < 2 {
		t.Fatalf("tutorial 01 shows %d screenshots, want at least 2 (the generated diagram, a new element with the red dashed border)", len(shots))
	}
	for _, m := range shots {
		f, err := os.Open(filepath.Join(root, "src", "docs", "images", m[1]))
		if err != nil {
			t.Errorf("screenshot %s: %v", m[1], err)
			continue
		}
		cfg, err := png.DecodeConfig(f)
		_ = f.Close()
		if err != nil || cfg.Width < 400 || cfg.Height < 300 {
			t.Errorf("screenshot %s is not a usable PNG (%v, %dx%d)", m[1], err, cfg.Width, cfg.Height)
		}
	}
}

// TestDocImagesHaveAltTextAndCaption (#652): every image of the user documentation
// has alt text.
func TestDocImagesHaveAltText(t *testing.T) {
	re := regexp.MustCompile(`(?m)^image::[^\[]+\[([^\]]*)\]`)
	for _, doc := range userDocs(t) {
		data, _ := os.ReadFile(doc)
		for _, m := range re.FindAllStringSubmatch(string(data), -1) {
			alt := strings.TrimSpace(strings.SplitN(m[1], ",", 2)[0])
			if len(alt) < 15 {
				rel, _ := filepath.Rel(findModuleRoot(t), doc)
				t.Errorf("%s: an image without a meaningful alt text: %q", rel, m[0])
			}
		}
	}
}

// TestWorkflowDiagrams (#652): the README shows a picture that matches its text
// (the workflow: model, sync, diagram), and how-sync-works shows the sync in six
// steps; both are committed SVG files that name the real file names.
func TestWorkflowDiagrams(t *testing.T) {
	root := findModuleRoot(t)
	for _, c := range []struct {
		page, image string
		mentions    []string
	}{
		{"README.adoc", "src/docs/images/workflow-overview.svg", []string{"architecture.jsonc", "architecture.drawio", ".bausteinsicht-sync", "sync"}},
		{"src/docs/manual/how-sync-works.adoc", "src/docs/images/sync-in-six-steps.svg", []string{"architecture.jsonc", "architecture.drawio", ".bausteinsicht-sync", "model wins"}},
	} {
		if !strings.Contains(readDoc(t, c.page), filepath.Base(c.image)) {
			t.Errorf("%s does not show %s", c.page, filepath.Base(c.image))
		}
		data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(c.image)))
		if err != nil {
			t.Errorf("%v", err)
			continue
		}
		svg := string(data)
		for _, m := range c.mentions {
			if !strings.Contains(svg, m) {
				t.Errorf("%s does not mention %q", c.image, m)
			}
		}
	}
}

// splitShellWords splits a command line into words like a shell does for the
// simple case of the tutorials: spaces separate, double quotes group.
func splitShellWords(line string) []string {
	var words []string
	var cur strings.Builder
	inQuote, have := false, false
	for _, r := range line {
		switch {
		case r == '"':
			inQuote, have = !inQuote, true
		case r == ' ' && !inQuote:
			if have || cur.Len() > 0 {
				words = append(words, cur.String())
				cur.Reset()
				have = false
			}
		default:
			cur.WriteRune(r)
		}
	}
	if have || cur.Len() > 0 {
		words = append(words, cur.String())
	}
	return words
}
