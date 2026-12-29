package lsp

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func frame(body string) string {
	return fmt.Sprintf("Content-Length: %d\r\n\r\n%s", len(body), body)
}

func newTestServer(t *testing.T) (*Server, *bytes.Buffer) {
	t.Helper()
	s := NewServer()
	var out bytes.Buffer
	s.out = &out
	return s, &out
}

type brokenReader struct{}

func (brokenReader) Read([]byte) (int, error) { return 0, errors.New("pipe broke") }

func TestServeReadsMessagesAndStopsOnErrors(t *testing.T) {
	s, out := newTestServer(t)
	input := frame(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"rootPath":"/tmp"}}`) +
		frame(`{broken json`) + // ignored
		"Some-Header: x\r\nContent-Length: abc\r\n\r\n" + // not a number: no body is read
		"X-Only: y\r\n\r\n" + // no Content-Length at all
		"a: b: c\r\n" + // a header line with more than one ": " is ignored
		frame(`{"jsonrpc":"2.0","method":"nonsense"}`)
	if err := s.serve(strings.NewReader(input)); err != nil {
		t.Fatalf("a client that disconnects cleanly: %v", err)
	}
	if !strings.Contains(out.String(), `"capabilities"`) || strings.Count(out.String(), "Content-Length") != 1 {
		t.Errorf("only the initialize is answered:\n%s", out.String())
	}

	// A body that is cut off, and a read that fails.
	if err := s.serve(strings.NewReader("Content-Length: 50\r\n\r\nshort")); err == nil {
		t.Error("a body that is cut off is an error")
	}
	if err := s.serve(strings.NewReader("Content-Length: 5\r\n\r\n")); err == nil || !strings.Contains(err.Error(), "unexpected EOF") {
		t.Errorf("a body that is missing: %v", err)
	}
	if err := s.serve(brokenReader{}); err == nil || !strings.Contains(err.Error(), "pipe broke") {
		t.Errorf("a failing read: %v", err)
	}
}

func TestHandleMessageWithBrokenParams(t *testing.T) {
	s, _ := newTestServer(t)
	for _, method := range []string{"initialize", "textDocument/didOpen", "textDocument/didChange", "textDocument/didSave"} {
		msg := &JSONRPCMessage{Method: method, Params: []byte(`"not an object"`)}
		if got := s.handleMessage(msg); got != nil {
			t.Errorf("%s with params of the wrong type: %v", method, got)
		}
	}
	// A change without content, and a notification the server does not know.
	s.handleMessage(&JSONRPCMessage{Method: "textDocument/didChange", Params: []byte(`{"textDocument":{"uri":"file:///x"},"contentChanges":[]}`)})
	if got := s.handleMessage(&JSONRPCMessage{Method: "initialized"}); got != nil {
		t.Errorf("initialized: %v", got)
	}
}

func TestDocumentHandlersWithMissingArguments(t *testing.T) {
	s, out := newTestServer(t)
	uri, text := "file:///x/architecture.jsonc", "{}"
	s.handleDidOpen(nil, &text)
	s.handleDidOpen(&uri, nil)
	s.handleDidChange(nil, 1, "x")
	s.handleDidSave(nil)
	s.publishDiagnostics(&uri) // not open
	if len(s.documents) != 0 || out.Len() != 0 {
		t.Errorf("nothing happens: %v %q", s.documents, out.String())
	}
}

func TestSendMessageThatCannotBeMarshalled(t *testing.T) {
	s, out := newTestServer(t)
	s.sendMessage(&JSONRPCMessage{JSONRPC: "2.0", Result: make(chan int)})
	if out.Len() != 0 {
		t.Errorf("nothing is sent: %q", out.String())
	}
}

func TestShutdownAnswersAndExits(t *testing.T) {
	s, out := newTestServer(t)
	code := -1
	old := exit
	exit = func(c int) { code = c }
	defer func() { exit = old }()
	if got := s.handleMessage(&JSONRPCMessage{Method: "shutdown", ID: float64(7)}); got != nil {
		t.Errorf("the answer is sent, not returned: %v", got)
	}
	if code != 0 || !strings.Contains(out.String(), `"id":7`) {
		t.Errorf("exit code %d, output %q", code, out.String())
	}
}

func TestURIToPathFallbacks(t *testing.T) {
	// A URI that cannot be parsed: the prefix is cut off, or the text is kept.
	if got := URIToPath("file://%zz/x"); got != "%zz/x" {
		t.Errorf("a broken file URI: %q", got)
	}
	if got := URIToPath("%zz/x"); got != "%zz/x" {
		t.Errorf("a broken path: %q", got)
	}
	if withoutLeadingSlashOfDrive("/C:/work/m.jsonc", "windows") != "C:/work/m.jsonc" ||
		withoutLeadingSlashOfDrive("/C:/work/m.jsonc", "linux") != "/C:/work/m.jsonc" ||
		withoutLeadingSlashOfDrive("/ab", "windows") != "/ab" {
		t.Error("the leading slash of a drive path goes on Windows only")
	}
}

func TestEstimateViewCountForAnElementThatIsNotThere(t *testing.T) {
	if got := estimateViewCount("no such text", "missing"); got != 0 {
		t.Errorf("an element that does not occur counts 0 views: %d", got)
	}
}

// fakeBausteinsicht puts a program named bausteinsicht on the PATH.
func fakeBausteinsicht(t *testing.T, script string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the stand-in is a shell script")
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "bausteinsicht"), []byte("#!/bin/sh\n"+script+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
}

func TestValidateDocument(t *testing.T) {
	model := &Document{Filename: "/work/architecture.jsonc", Content: "{\n  \"model\": {\n    \"shop\": {}\n  }\n}"}

	if got := ValidateDocument(&Document{Filename: "/work/notes.txt"}, "."); got != nil {
		t.Errorf("a file that is not a model: %v", got)
	}
	got := ValidateDocument(&Document{Filename: "../architecture.jsonc"}, ".")
	if len(got) != 1 || !strings.Contains(got[0].Message, "directory traversal") {
		t.Errorf("a path with ..: %v", got)
	}

	// JSON output: an error and a warning, located by line or by path.
	fakeBausteinsicht(t, `echo '{"valid":false,"errors":[{"path":"model.shop","message":"bad kind","line":3}],"warnings":[{"path":"model.shop","message":"no title"}]}'; exit 1`)
	got = ValidateDocument(model, ".")
	if len(got) != 2 || got[0].Severity != DiagnosticError || got[0].Range.Start.Line != 2 || got[1].Severity != DiagnosticWarning || got[1].Message != "no title" {
		t.Errorf("diagnostics: %+v", got)
	}

	// Output that is not JSON: the errors are read from stderr.
	fakeBausteinsicht(t, `echo 'Error: model has a problem: details' >&2; echo 'plain line' >&2; echo 'garbage'; exit 2`)
	got = ValidateDocument(model, ".")
	if len(got) != 1 || got[0].Message != "model has a problem: details" || got[0].Severity != DiagnosticError {
		t.Errorf("errors from stderr: %+v", got)
	}
	if got := parseValidationErrors(""); got != nil {
		t.Errorf("no output, no diagnostics: %v", got)
	}
}

func TestDocumentLifecycleThroughMessages(t *testing.T) {
	fakeBausteinsicht(t, `echo '{"valid":true}'`)
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "architecture.jsonc"), []byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}
	s, out := newTestServer(t)
	uri := "file://" + filepath.ToSlash(filepath.Join(dir, "architecture.jsonc"))

	// The model in the root of the workspace is found.
	s.handleInitialize(1, &InitializeParams{RootPath: dir})
	if s.modelPath == "" {
		t.Error("the model of the root is detected")
	}

	for _, msg := range []string{
		`{"method":"textDocument/didOpen","params":{"textDocument":{"uri":"` + uri + `","text":"{}"}}}`,
		`{"method":"textDocument/didChange","params":{"textDocument":{"uri":"` + uri + `","version":2},"contentChanges":[{"text":"{ }"}]}}`,
		`{"method":"textDocument/didSave","params":{"textDocument":{"uri":"` + uri + `"}}}`,
	} {
		before := strings.Count(out.String(), "publishDiagnostics")
		if err := s.serve(strings.NewReader(frame(msg))); err != nil {
			t.Fatal(err)
		}
		if strings.Count(out.String(), "publishDiagnostics") != before+1 {
			t.Errorf("%s publishes the diagnostics of the model file", msg)
		}
	}
	if doc := s.documents[uri]; doc == nil || doc.Content != "{ }" || doc.Version != 2 {
		t.Errorf("the document follows the changes: %+v", doc)
	}

	// Documents that were never opened.
	other := "file:///elsewhere/architecture.jsonc"
	before := out.Len()
	s.handleDidChange(&other, 1, "x")
	s.handleDidSave(&other)
	if out.Len() != before {
		t.Error("changes of a document that is not open publish nothing")
	}
	// An open document that is not a model file publishes nothing on save.
	txt, content := "file:///elsewhere/notes.txt", "x"
	s.handleDidOpen(&txt, &content)
	s.handleDidSave(&txt)
	if out.Len() != before {
		t.Error("a document that is not a model file publishes nothing")
	}
}
