package main

import (
	"runtime/debug"
	"testing"
)

func TestBuildVersion(t *testing.T) {
	info := &debug.BuildInfo{
		Main: debug.Module{Version: "v1.2.1"},
	}
	local := &debug.BuildInfo{
		Main:     debug.Module{Version: "v1.2.1+dirty"},
		Settings: []debug.BuildSetting{{Key: "vcs.revision", Value: "0123456789abcdef"}},
	}
	for _, tc := range []struct {
		name, injected string
		info           *debug.BuildInfo
		want           string
	}{
		{"injected release", "1.2.1", local, "1.2.1"},
		{"versioned install", "dev", info, "v1.2.1"},
		{"stamped checkout", "dev", local, "dev-0123456789abcdef"},
		{"unversioned build", "dev", &debug.BuildInfo{Main: debug.Module{Version: "(devel)"}}, "dev"},
		{"empty metadata", "dev", &debug.BuildInfo{}, "dev"},
		{"missing metadata", "dev", nil, "dev"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := buildVersion(tc.injected, tc.info); got != tc.want {
				t.Errorf("buildVersion(%q, %v) = %q, want %q", tc.injected, tc.info, got, tc.want)
			}
		})
	}
}
