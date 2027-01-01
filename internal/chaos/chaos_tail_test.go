package chaos

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type recorded struct{ msg string }

// recorder is a fataler that panics instead of stopping the test, so that a helper's failure can be observed.
type recorder struct{}

func (recorder) Fatalf(format string, args ...any) { panic(recorded{fmt.Sprintf(format, args...)}) }

// failureOf runs fn and returns the message of the Fatalf it ended with ("" if it did not fail).
func failureOf(fn func()) (msg string) {
	defer func() {
		if r := recover(); r != nil {
			msg = r.(recorded).msg
		}
	}()
	fn()
	return ""
}

func TestHelpersReportWhatWentWrong(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "f.txt")
	if err := os.WriteFile(file, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	tc := &TestChaos{t: recorder{}, tmpDir: dir}
	missing := filepath.Join(dir, "missing")
	for name, tt := range map[string]struct {
		fn   func()
		want string
	}{
		"CorruptFile of a missing file":          {func() { tc.CorruptFile(missing) }, "CorruptFilePartial"},
		"CorruptFilePartial of a directory":      {func() { tc.CorruptFilePartial(dir, "x") }, "CorruptFilePartial write"},
		"MakeReadOnly of a missing file":         {func() { tc.MakeReadOnly(missing) }, "MakeReadOnly"},
		"MakeWritable of a missing file":         {func() { tc.MakeWritable(missing) }, "MakeWritable"},
		"DeleteFile of a missing file":           {func() { tc.DeleteFile(missing) }, "DeleteFile"},
		"CreateEmptyFile below a file":           {func() { tc.CreateEmptyFile("f.txt/sub/x") }, "CreateEmptyFile mkdir"},
		"CreateEmptyFile over a directory":       {func() { tc.CreateEmptyFile(".") }, "CreateEmptyFile"},
		"CreateFileWithContent below a file":     {func() { tc.CreateFileWithContent("f.txt/sub/x", "c") }, "CreateFileWithContent mkdir"},
		"CreateFileWithContent over a directory": {func() { tc.CreateFileWithContent(".", "c") }, "CreateFileWithContent"},
		"ReadFile of a missing file":             {func() { tc.ReadFile(missing) }, "ReadFile"},
	} {
		if got := failureOf(tt.fn); !strings.Contains(got, tt.want) {
			t.Errorf("%s: %q, want %q", name, got, tt.want)
		}
	}
}

func TestCorruptFileEmptiesTheFile(t *testing.T) {
	tc := NewTestChaos(t)
	path := tc.CreateFileWithContent("a.txt", "content")
	tc.CorruptFile(path)
	if tc.ReadFile(path) != "" {
		t.Error("the file is empty")
	}
	if got := tc.CreateEmptyFile("sub/b.txt"); tc.ReadFile(got) != "" {
		t.Error("an empty file")
	}
}
