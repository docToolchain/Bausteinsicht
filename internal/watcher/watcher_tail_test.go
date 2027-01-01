package watcher

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/fsnotify/fsnotify"
)

func TestNewFailsWhenTheFileSystemWatcherCannotBeCreated(t *testing.T) {
	old := newFsWatcher
	defer func() { newFsWatcher = old }()
	boom := errors.New("no more watches")
	newFsWatcher = func() (*fsnotify.Watcher, error) { return nil, boom }
	if _, err := New([]string{"x"}, time.Millisecond, func(string) {}); !errors.Is(err, boom) {
		t.Errorf("the error of the file system watcher: %v", err)
	}
}

func TestNewFailsForAFileThatIsNotThere(t *testing.T) {
	if _, err := New([]string{filepath.Join(t.TempDir(), "missing.jsonc")}, time.Millisecond, func(string) {}); err == nil {
		t.Error("a file that is not there cannot be watched")
	}
}

// The loop ends when the file system watcher is closed under it: its channels are closed.
func TestLoopEndsWhenTheFileSystemWatcherIsClosed(t *testing.T) {
	file := filepath.Join(t.TempDir(), "m.jsonc")
	if err := os.WriteFile(file, []byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}
	// Both channels are closed together, and select picks one at random: repeat so that both are taken.
	for i := 0; i < 100; i++ {
		w, err := New([]string{file}, time.Millisecond, func(string) {})
		if err != nil {
			t.Fatal(err)
		}
		finished := make(chan struct{})
		go func() { w.loop(); close(finished) }()
		_ = w.fsWatcher.Close()
		select {
		case <-finished:
		case <-time.After(2 * time.Second):
			t.Fatal("the loop does not end")
		}
	}
}

func TestRewatchEndsWhenTheWatcherIsStopped(t *testing.T) {
	file := filepath.Join(t.TempDir(), "m.jsonc")
	if err := os.WriteFile(file, []byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}
	w, err := New([]string{file}, time.Millisecond, func(string) {})
	if err != nil {
		t.Fatal(err)
	}
	w.Stop()
	done := make(chan struct{})
	go func() { w.rewatch(filepath.Join(filepath.Dir(file), "never-comes")); close(done) }()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("rewatch of a file that never comes back does not end after Stop")
	}
}
