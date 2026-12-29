package main

import (
	"errors"
	"fmt"
	"os"
	"testing"
)

func TestMainReportsAServerThatFailed(t *testing.T) {
	oldServe, oldFatalf, oldArgs := serve, fatalf, os.Args
	t.Cleanup(func() { serve, fatalf, os.Args = oldServe, oldFatalf, oldArgs })
	var got string
	serve = func() error { return errors.New("broken pipe") }
	fatalf = func(format string, args ...any) { got = fmt.Sprintf(format, args...) }
	os.Args = []string{"bausteinsicht-lsp", "-stdio"}
	main()
	if got != "LSP server error: broken pipe" {
		t.Errorf("%q", got)
	}
}
