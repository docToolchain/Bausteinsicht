//go:build !windows

package main

import (
	"os"
	"strings"
	"syscall"
	"testing"
)

func TestInitWithAUmaskThatMakesTheSampleModelUnreadable(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root reads every file")
	}
	dirs := []string{t.TempDir(), t.TempDir()} // made before the umask, which would make them unusable
	for i, args := range [][]string{{"init"}, {"init", "--generate-template"}} {
		t.Chdir(dirs[i])
		old := syscall.Umask(0o477) // the new file gets the mode 0200: it can be written, not read
		_, err := runIn(t, args...)
		syscall.Umask(old)
		if err == nil || !strings.Contains(err.Error(), "loading model") {
			t.Errorf("%v: %v", args, err)
		}
	}
}
