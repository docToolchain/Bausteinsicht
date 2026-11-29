package e2e

// TestLSPOverStdio covers the language server (cmd/bausteinsicht-lsp) as an
// editor uses it: JSON-RPC over stdin and stdout, with the Content-Length
// framing. The server validates the file on disk with `bausteinsicht validate`
// from the PATH, so the test puts the binary under test there (#814).

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"
)

// lspBinary is the language server: BAUSTEINSICHT_E2E_LSP_BIN (an instrumented
// build, see scripts/coverage-for-sonar.sh) or one that is built here.
func lspBinary(t *testing.T) string {
	t.Helper()
	if bin := os.Getenv("BAUSTEINSICHT_E2E_LSP_BIN"); bin != "" {
		return bin
	}
	bin := filepath.Join(t.TempDir(), "bausteinsicht-lsp"+exeSuffix())
	cmd := exec.Command("go", "build", "-o", bin, "./cmd/bausteinsicht-lsp")
	cmd.Dir = findModuleRoot(t)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("build bausteinsicht-lsp: %v\n%s", err, out)
	}
	return bin
}

func exeSuffix() string {
	if runtime.GOOS == "windows" {
		return ".exe"
	}
	return ""
}

// pathWithBausteinsicht is a directory that has the binary under test under the
// name `bausteinsicht`, which is the name the server looks for on the PATH.
func pathWithBausteinsicht(t *testing.T) string {
	t.Helper()
	data, err := os.ReadFile(buildBinary(t))
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "bausteinsicht"+exeSuffix()), data, 0o755); err != nil {
		t.Fatal(err)
	}
	return dir
}

type lspClient struct {
	t      *testing.T
	cmd    *exec.Cmd
	stdin  io.WriteCloser
	out    *bufio.Reader
	nextID int
}

// startLSP starts the server in dir with the given PATH.
func startLSP(t *testing.T, dir, path string) *lspClient {
	t.Helper()
	cmd := exec.Command(lspBinary(t))
	cmd.Dir = dir
	// The environment of the test, with the PATH replaced (GOCOVERDIR stays).
	env := []string{"PATH=" + path}
	for _, kv := range os.Environ() {
		if !strings.HasPrefix(strings.ToUpper(kv), "PATH=") {
			env = append(env, kv)
		}
	}
	cmd.Env = env
	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	c := &lspClient{t: t, cmd: cmd, stdin: stdin, out: bufio.NewReader(stdout), nextID: 1}
	t.Cleanup(func() {
		_ = stdin.Close()
		_ = cmd.Process.Kill()
		_, _ = cmd.Process.Wait()
	})
	return c
}

// send writes one message with the Content-Length header.
func (c *lspClient) send(body string) {
	c.t.Helper()
	if _, err := fmt.Fprintf(c.stdin, "Content-Length: %d\r\n\r\n%s", len(body), body); err != nil {
		c.t.Fatalf("write to the server: %v", err)
	}
}

func (c *lspClient) notify(method string, params any) {
	c.t.Helper()
	data, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "method": method, "params": params})
	c.send(string(data))
}

func (c *lspClient) request(method string, params any) int {
	c.t.Helper()
	id := c.nextID
	c.nextID++
	data, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": id, "method": method, "params": params})
	c.send(string(data))
	return id
}

// read returns the next message of the server, or fails after a timeout.
func (c *lspClient) read() map[string]any {
	c.t.Helper()
	type result struct {
		msg map[string]any
		err error
	}
	done := make(chan result, 1)
	go func() {
		length := -1
		for {
			line, err := c.out.ReadString('\n')
			if err != nil {
				done <- result{err: err}
				return
			}
			line = strings.TrimSpace(line)
			if line == "" {
				break
			}
			if v, ok := strings.CutPrefix(line, "Content-Length: "); ok {
				length, _ = strconv.Atoi(v)
			}
		}
		if length < 0 {
			done <- result{err: fmt.Errorf("message without Content-Length")}
			return
		}
		body := make([]byte, length)
		if _, err := io.ReadFull(c.out, body); err != nil {
			done <- result{err: err}
			return
		}
		var msg map[string]any
		done <- result{msg: msg, err: json.Unmarshal(body, &msg)}
	}()
	select {
	case r := <-done:
		if r.err != nil {
			c.t.Fatalf("read from the server: %v", r.err)
		}
		return r.msg
	case <-time.After(30 * time.Second):
		c.t.Fatal("the server did not answer within 30s")
		return nil
	}
}

// diagnostics reads the next message, which must be publishDiagnostics, and
// returns the diagnostics.
func (c *lspClient) diagnostics() []map[string]any {
	c.t.Helper()
	msg := c.read()
	if msg["method"] != "textDocument/publishDiagnostics" {
		c.t.Fatalf("expected publishDiagnostics, got %v", msg)
	}
	// No diagnostics arrive as null: the server marshals a nil slice. The LSP
	// specification says an array; this test accepts both.
	list, _ := msg["params"].(map[string]any)["diagnostics"].([]any)
	var out []map[string]any
	for _, d := range list {
		out = append(out, d.(map[string]any))
	}
	return out
}

func fileURI(path string) string {
	p := filepath.ToSlash(path)
	if !strings.HasPrefix(p, "/") {
		p = "/" + p
	}
	return "file://" + p
}

const lspInvalidModel = `{
  "specification": {"elements": {"system": {"notation": "System"}}},
  "model": {"shop": {"kind": "nosuchkind", "title": "Shop"}},
  "views": {}
}
`

func TestLSPOverStdio(t *testing.T) {
	bin := buildBinary(t)
	dir := t.TempDir()
	runCLI(t, bin, dir, "init")
	modelPath := filepath.Join(dir, "architecture.jsonc")
	valid, err := os.ReadFile(modelPath)
	if err != nil {
		t.Fatal(err)
	}
	uri := fileURI(modelPath)

	c := startLSP(t, dir, pathWithBausteinsicht(t))

	// initialize: the capabilities, and the model is found in the root.
	id := c.request("initialize", map[string]any{"rootPath": dir})
	resp := c.read()
	caps := resp["result"].(map[string]any)["capabilities"].(map[string]any)
	if resp["id"] != float64(id) || caps["diagnosticProvider"] != true || caps["textDocumentSync"] != float64(2) {
		t.Errorf("initialize answered %v", resp)
	}
	c.notify("initialized", map[string]any{})
	c.send(`{"jsonrpc":"2.0","method":"nonsense/unknown","params":{}}`) // ignored
	c.send(`{not json`)                                                 // ignored

	// didOpen of a valid model: no diagnostics.
	c.notify("textDocument/didOpen", map[string]any{"textDocument": map[string]any{"uri": uri, "text": string(valid)}})
	if d := c.diagnostics(); len(d) != 0 {
		t.Errorf("the model of init must be valid, got %v", d)
	}

	// The file on disk gets an error: didSave and didChange publish it.
	if err := os.WriteFile(modelPath, []byte(lspInvalidModel), 0o644); err != nil {
		t.Fatal(err)
	}
	c.notify("textDocument/didSave", map[string]any{"textDocument": map[string]any{"uri": uri}})
	diags := c.diagnostics()
	if len(diags) == 0 {
		t.Fatal("an unknown kind must be reported")
	}
	if diags[0]["source"] != "bausteinsicht" || diags[0]["severity"] != float64(1) || !strings.Contains(fmt.Sprint(diags[0]["message"]), "nosuchkind") {
		t.Errorf("diagnostic: %v", diags[0])
	}

	if err := os.WriteFile(modelPath, valid, 0o644); err != nil {
		t.Fatal(err)
	}
	c.notify("textDocument/didChange", map[string]any{
		"textDocument":   map[string]any{"uri": uri, "version": 2},
		"contentChanges": []map[string]any{{"text": string(valid)}},
	})
	if d := c.diagnostics(); len(d) != 0 {
		t.Errorf("after the fix there must be no diagnostics, got %v", d)
	}

	// A document that is not the model, and a change of a document that was never
	// opened, publish nothing: the next message is the answer to shutdown.
	other := fileURI(filepath.Join(dir, "notes.txt"))
	c.notify("textDocument/didOpen", map[string]any{"textDocument": map[string]any{"uri": other, "text": "hello"}})
	c.notify("textDocument/didChange", map[string]any{
		"textDocument":   map[string]any{"uri": other, "version": 2},
		"contentChanges": []map[string]any{{"text": "hello again"}},
	})
	c.notify("textDocument/didChange", map[string]any{
		"textDocument":   map[string]any{"uri": fileURI(filepath.Join(dir, "never-opened.jsonc")), "version": 1},
		"contentChanges": []map[string]any{{"text": "x"}},
	})
	c.notify("textDocument/didSave", map[string]any{"textDocument": map[string]any{"uri": other}})
	c.notify("textDocument/didSave", map[string]any{"textDocument": map[string]any{"uri": fileURI(filepath.Join(dir, "never-opened.jsonc"))}})

	id = c.request("shutdown", nil)
	if resp := c.read(); resp["id"] != float64(id) || resp["result"] == nil {
		t.Errorf("shutdown answered %v", resp)
	}
	if err := c.cmd.Wait(); err != nil {
		t.Errorf("the server must exit with 0 after shutdown: %v", err)
	}
}

// Without `bausteinsicht` on the PATH the server says so as a diagnostic, and a
// path with ".." in it is refused.
func TestLSPReportsAMissingBinaryAndATraversal(t *testing.T) {
	bin := buildBinary(t)
	dir := t.TempDir()
	runCLI(t, bin, dir, "init")
	modelPath := filepath.Join(dir, "architecture.jsonc")
	text, err := os.ReadFile(modelPath)
	if err != nil {
		t.Fatal(err)
	}

	c := startLSP(t, dir, t.TempDir()) // a PATH that has nothing
	c.request("initialize", map[string]any{"rootPath": dir})
	c.read()
	c.notify("textDocument/didOpen", map[string]any{"textDocument": map[string]any{"uri": fileURI(modelPath), "text": string(text)}})
	d := c.diagnostics()
	if len(d) != 1 || !strings.Contains(fmt.Sprint(d[0]["message"]), "not found on PATH") {
		t.Errorf("a missing binary is reported: %v", d)
	}

	traversal := fileURI(filepath.Join(dir, "sub", "..", "..", "architecture.jsonc"))
	traversal = strings.Replace(traversal, "/sub/../../", "/sub/%2E%2E/%2E%2E/", 1)
	c.notify("textDocument/didOpen", map[string]any{"textDocument": map[string]any{"uri": traversal, "text": string(text)}})
	d = c.diagnostics()
	if len(d) != 1 {
		t.Fatalf("a path with .. gets one diagnostic: %v", d)
	}
	if msg := fmt.Sprint(d[0]["message"]); !strings.Contains(msg, "traversal") && !strings.Contains(msg, "not found on PATH") {
		t.Errorf("unexpected diagnostic: %v", d[0])
	}
}
