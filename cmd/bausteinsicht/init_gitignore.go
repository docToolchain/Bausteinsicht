package main

import (
	"bytes"
	"fmt"
	"os"
	"strings"
)

const (
	gitignoreFile = ".gitignore"
	// lockIgnorePattern matches the lock file that commands taking the model
	// lock leave next to the model (internal/model/lock.go). It does not match
	// bausteinsicht.lock, the workspace pin file, which belongs in version control.
	lockIgnorePattern = "*.jsonc.lock"
	lockIgnoreComment = "# Bausteinsicht: model lock files (commit .bausteinsicht-sync, not these)"
)

// ensureLockIgnored makes sure the .gitignore at path ignores the model lock
// file. It creates the file when it is missing and appends the pattern when an
// existing file does not list it yet, keeping everything that is already there.
// It returns "created", "updated" or "unchanged".
func ensureLockIgnored(path string) (string, error) {
	existing, err := os.ReadFile(path) // #nosec G304 -- fixed file name in the working directory
	if os.IsNotExist(err) {
		content := lockIgnoreComment + "\n" + lockIgnorePattern + "\n"
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			return "", fmt.Errorf("writing %s: %w", path, err)
		}
		return "created", nil
	}
	if err != nil {
		return "", fmt.Errorf("reading %s: %w", path, err)
	}
	for _, line := range strings.Split(string(existing), "\n") {
		if strings.TrimSpace(line) == lockIgnorePattern {
			return "unchanged", nil
		}
	}
	var add bytes.Buffer
	if len(existing) > 0 && !bytes.HasSuffix(existing, []byte("\n")) {
		add.WriteString("\n")
	}
	add.WriteString(lockIgnoreComment + "\n" + lockIgnorePattern + "\n")
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0) // #nosec G304 -- fixed file name in the working directory
	if err != nil {
		return "", fmt.Errorf("opening %s: %w", path, err)
	}
	if _, err := f.Write(add.Bytes()); err != nil {
		_ = f.Close()
		return "", fmt.Errorf("writing %s: %w", path, err)
	}
	if err := f.Close(); err != nil {
		return "", fmt.Errorf("writing %s: %w", path, err)
	}
	return "updated", nil
}
