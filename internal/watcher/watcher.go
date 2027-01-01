// Package watcher monitors file system changes for watch mode operation.
package watcher

import (
	"os"
	"sync"
	"time"

	"github.com/fsnotify/fsnotify"
)

// DefaultDebounce is the default debounce duration.
const DefaultDebounce = 300 * time.Millisecond

// OnChange is the callback type invoked when a watched file changes.
type OnChange func(changedFile string)

// Watcher monitors specific files for write changes with debounce support.
type Watcher struct {
	fsWatcher *fsnotify.Watcher
	debounce  time.Duration
	onChange  OnChange
	done      chan struct{}
	syncing   bool
	mu        sync.Mutex
	syncMu    sync.Mutex // serializes sync execution to prevent concurrent onChange calls
}

// newFsWatcher creates the watcher of the file system; a variable so that a test
// can make it fail (the system has run out of watches, say).
var newFsWatcher = fsnotify.NewWatcher

// New creates a Watcher that monitors the given files. The onChange callback
// is invoked after the debounce duration elapses following a write event.
func New(files []string, debounce time.Duration, onChange OnChange) (*Watcher, error) {
	fsw, err := newFsWatcher()
	if err != nil {
		return nil, err
	}

	for _, f := range files {
		if err := fsw.Add(f); err != nil {
			_ = fsw.Close()
			return nil, err
		}
	}

	return &Watcher{
		fsWatcher: fsw,
		debounce:  debounce,
		onChange:  onChange,
		done:      make(chan struct{}),
	}, nil
}

// Start begins listening for file change events in a background goroutine.
func (w *Watcher) Start() error {
	go w.loop()
	return nil
}

// Stop signals the watcher to shut down and closes the underlying fsnotify watcher.
func (w *Watcher) Stop() {
	close(w.done)
	_ = w.fsWatcher.Close()
}

// SetSyncing sets the syncing flag. While true, file change events are ignored
// to prevent re-triggering from the watcher's own writes.
func (w *Watcher) SetSyncing(v bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.syncing = v
}

func (w *Watcher) isSyncing() bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.syncing
}

func (w *Watcher) loop() {
	var timer *time.Timer

	for {
		select {
		case <-w.done:
			if timer != nil {
				timer.Stop()
			}
			return

		case event, ok := <-w.fsWatcher.Events:
			if !ok {
				return
			}
			timer = w.handleEvent(event, timer)

		case _, ok := <-w.fsWatcher.Errors:
			if !ok {
				return
			}
		}
	}
}

// handleEvent reacts to one file system event and returns the debounce timer
// to use next: a write or create restarts the debounce, a removal starts the
// re-watching of the file.
func (w *Watcher) handleEvent(event fsnotify.Event, timer *time.Timer) *time.Timer {
	// When a file is removed or renamed, try to re-add it.
	// Editors and git often use atomic writes (delete + create).
	if event.Has(fsnotify.Remove) || event.Has(fsnotify.Rename) {
		go w.rewatch(event.Name)
		return timer
	}

	if !event.Has(fsnotify.Write) && !event.Has(fsnotify.Create) {
		return timer
	}
	if w.isSyncing() {
		return timer
	}

	if timer != nil {
		timer.Stop()
	}
	return w.scheduleChange(event.Name)
}

// scheduleChange calls onChange for the file after the debounce time, unless a
// sync is running by then.
func (w *Watcher) scheduleChange(file string) *time.Timer {
	return time.AfterFunc(w.debounce, func() {
		if !w.isSyncing() {
			w.syncMu.Lock()
			defer w.syncMu.Unlock()
			if !w.isSyncing() {
				w.onChange(file)
			}
		}
	})
}

// rewatch polls for a removed file to reappear, then re-adds it to the watcher.
// Uses exponential backoff (50ms → 100ms → ... → 2s max) and polls indefinitely
// until the file reappears or Stop() is called (#268).
func (w *Watcher) rewatch(path string) {
	backoff := 50 * time.Millisecond
	const maxBackoff = 2 * time.Second

	for {
		select {
		case <-w.done:
			return
		default:
		}

		if _, err := os.Stat(path); err == nil {
			// File exists again — re-add to watcher.
			_ = w.fsWatcher.Add(path)
			// File was replaced via atomic rename — trigger callback
			// since the content has changed but no Write event will fire.
			if !w.isSyncing() {
				w.scheduleChange(path)
			}
			return
		}
		time.Sleep(backoff)
		backoff = min(backoff*2, maxBackoff)
	}
}
