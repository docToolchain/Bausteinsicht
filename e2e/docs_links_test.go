package e2e

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// userDocs are the pages a newcomer reads: the README, the user manual, the
// tutorials and the pages of the "Start here" path (#652).
func userDocs(t *testing.T) []string {
	t.Helper()
	root := findModuleRoot(t)
	docs := []string{filepath.Join(root, "README.adoc")}
	for _, dir := range []string{"manual", "tutorial"} {
		files, err := filepath.Glob(filepath.Join(root, "src", "docs", dir, "*.adoc"))
		if err != nil {
			t.Fatal(err)
		}
		docs = append(docs, files...)
	}
	return docs
}

var (
	linkRe  = regexp.MustCompile(`link:([^\s\[]+)\[`)
	imageRe = regexp.MustCompile(`(?m)^image::([^\[]+)\[`)
)

// TestUserDocsLinksResolve (#652): every relative link and image of the user
// documentation points at a file that exists. The README is read on GitHub and
// links to .adoc files; the pages under src/docs are rendered to HTML, link to
// .html and are checked against the .adoc source of the target.
func TestUserDocsLinksResolve(t *testing.T) {
	root := findModuleRoot(t)
	for _, doc := range userDocs(t) {
		data, err := os.ReadFile(doc)
		if err != nil {
			t.Fatal(err)
		}
		rel, _ := filepath.Rel(root, doc)
		for _, m := range linkRe.FindAllStringSubmatch(string(data), -1) {
			target := m[1]
			if strings.Contains(target, "://") || strings.HasPrefix(target, "mailto:") || strings.HasPrefix(target, "#") {
				continue
			}
			target, _, _ = strings.Cut(target, "#")
			if strings.HasSuffix(target, ".html") {
				target = strings.TrimSuffix(target, ".html") + ".adoc"
			}
			if !exists(filepath.Join(filepath.Dir(doc), target)) {
				t.Errorf("%s: the link %q points at no file", rel, m[1])
			}
		}
		for _, m := range imageRe.FindAllStringSubmatch(string(data), -1) {
			target := m[1]
			if strings.Contains(target, "://") {
				continue
			}
			base := filepath.Dir(doc)
			if strings.HasPrefix(target, "images/") || !strings.Contains(target, "/") {
				base = filepath.Join(root, "src", "docs", "images")
			}
			if !exists(filepath.Join(base, target)) && !exists(filepath.Join(filepath.Dir(doc), target)) && !exists(filepath.Join(root, "src", "docs", "images", target)) {
				t.Errorf("%s: the image %q does not exist", rel, m[1])
			}
		}
	}
}

// TestDocsDownloadNamesMatchTheRelease (#652): the README gave a download URL
// that answered 404, because the release assets are named by the goreleaser
// name template ("Bausteinsicht_<version>_<os>_<arch>", .zip on Windows), not
// "bausteinsicht_linux_amd64.tar.gz".
func TestDocsDownloadNamesMatchTheRelease(t *testing.T) {
	root := findModuleRoot(t)
	config, err := os.ReadFile(filepath.Join(root, ".goreleaser.yml"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(config), `name_template: "{{ .ProjectName }}_{{ .Version }}_{{ .Os }}_{{ .Arch }}"`) {
		t.Fatal("the archive name template of .goreleaser.yml changed; update the documentation and this test")
	}
	valid := regexp.MustCompile(`^Bausteinsicht_(\$\{?[A-Za-z_]+\}?|<version>|\d+\.\d+\.\d+)_(linux|darwin|windows|\$\{?[A-Za-z_]+\}?)_(amd64|arm64|arm|\$\{?[A-Za-z_]+\}?)\.(tar\.gz|zip)$`)
	asset := regexp.MustCompile(`releases/(?:latest/)?download/(?:[^/\s"]+/)?([^\s"'\]\[]+)`)
	found := 0
	for _, doc := range userDocs(t) {
		data, _ := os.ReadFile(doc)
		for _, m := range asset.FindAllStringSubmatch(string(data), -1) {
			if strings.HasSuffix(m[1], ".json") || m[1] == "checksums.txt" {
				continue
			}
			found++
			if !valid.MatchString(m[1]) {
				rel, _ := filepath.Rel(root, doc)
				t.Errorf("%s: %q is not the name of a release asset (Bausteinsicht_<version>_<os>_<arch>.tar.gz or .zip)", rel, m[1])
			}
		}
	}
	if found == 0 {
		t.Error("no download URL found in the user documentation")
	}
}

// TestInstallationIsDescribedOnce (#652): README, tutorial 01 and the manual
// described the installation three times, with different content. There is one
// installation page; the others link to it.
func TestInstallationIsDescribedOnce(t *testing.T) {
	root := findModuleRoot(t)
	read := func(rel string) string {
		data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(rel)))
		if err != nil {
			t.Fatalf("%s: %v", rel, err)
		}
		return string(data)
	}
	page := read("src/docs/manual/installation.adoc")
	for _, want := range []string{"Windows", "PowerShell", "macOS", "Linux", "PATH", "Bausteinsicht_", ".zip", "draw.io", "Go is only needed"} {
		if !strings.Contains(page, want) {
			t.Errorf("the installation page does not mention %q", want)
		}
	}
	for _, rel := range []string{"README.adoc", "src/docs/tutorial/01_getting_started.adoc", "src/docs/manual/user-manual.adoc"} {
		text := read(rel)
		if !strings.Contains(text, "installation.") {
			t.Errorf("%s does not link to the installation page", rel)
		}
		for _, repeated := range []string{"sudo mv", "go install", "go build -o"} {
			if strings.Contains(text, repeated) {
				t.Errorf("%s repeats the installation (%q); it belongs on the installation page", rel, repeated)
			}
		}
	}
	if start := read("src/docs/manual/start-here.adoc"); !strings.Contains(start, "Beginner") || !strings.Contains(start, "Advanced") {
		t.Error("the Start here page must name the beginner and the advanced path")
	}
}
