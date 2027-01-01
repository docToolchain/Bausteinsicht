package e2e

import (
	"debug/buildinfo"
	"strings"
	"testing"
)

func TestVersionReportsBuildRevision(t *testing.T) {
	bin := buildBinary(t)
	info, err := buildinfo.ReadFile(bin)
	if err != nil {
		t.Fatalf("read build information: %v", err)
	}
	for _, setting := range info.Settings {
		// Go can omit linker flags from build info when trimpath is enabled.
		if setting.Key == "-trimpath" && setting.Value == "true" {
			t.Skip("trimpath build may hide an explicit version")
		}
		if setting.Key == "-ldflags" && strings.Contains(setting.Value, "main.version=") {
			t.Skip("binary was built with an explicit version")
		}
	}
	for _, setting := range info.Settings {
		if setting.Key != "vcs.revision" || setting.Value == "" {
			continue
		}
		got := strings.TrimSpace(runCLI(t, bin, t.TempDir(), "--version"))
		want := "bausteinsicht version dev-" + setting.Value
		if got != want {
			t.Errorf("--version = %q, want %q", got, want)
		}
		return
	}
	t.Skip("development build has no VCS metadata")
}
