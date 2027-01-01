package main

import (
	"os"
	"runtime/debug"
)

var version = "dev"

func buildVersion(injected string, info *debug.BuildInfo) string {
	if injected != "dev" || info == nil {
		return injected
	}

	// A local Go build can carry a generated module version as well as a
	// VCS stamp. Prefer the revision when that stamp is available.
	for _, setting := range info.Settings {
		if setting.Key == "vcs.revision" && setting.Value != "" {
			return "dev-" + setting.Value
		}
	}
	if v := info.Main.Version; v != "" && v != "(devel)" {
		return v
	}
	return injected
}

func main() {
	rootCmd := NewRootCmd()

	if err := ExecuteRoot(rootCmd); err != nil {
		if e, ok := err.(*exitError); ok {
			os.Exit(e.code)
		}
		os.Exit(1)
	}
}
