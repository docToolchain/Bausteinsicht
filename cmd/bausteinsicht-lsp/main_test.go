package main

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"testing"
)

func TestMainReportsAServerThatFailed(t *testing.T) {
	oldServe, oldFatalf, oldArgs, oldFlags := serve, fatalf, os.Args, flag.CommandLine
	t.Cleanup(func() { serve, fatalf, os.Args, flag.CommandLine = oldServe, oldFatalf, oldArgs, oldFlags })
	flag.CommandLine = flag.NewFlagSet("bausteinsicht-lsp", flag.ContinueOnError) // main registers its flags on it
	var got string
	serve = func() error { return errors.New("broken pipe") }
	fatalf = func(format string, args ...any) { got = fmt.Sprintf(format, args...) }
	os.Args = []string{"bausteinsicht-lsp", "-stdio"}
	main()
	if got != "LSP server error: broken pipe" {
		t.Errorf("%q", got)
	}
}
