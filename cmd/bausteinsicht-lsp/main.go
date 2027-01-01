package main

import (
	"flag"
	"log"
	"os"

	"github.com/docToolchain/Bausteinsicht/internal/lsp"
)

// serve runs the language server and fatalf reports why it stopped; tests replace them.
var (
	serve  = func() error { return lsp.NewServer().Run() }
	fatalf = log.Fatalf
)

func main() {
	var debug bool
	var stdio bool // Accept -stdio flag (used by LSP clients, can be ignored)
	flag.BoolVar(&debug, "debug", false, "Enable debug logging to stderr")
	flag.BoolVar(&stdio, "stdio", false, "Use stdio for LSP communication (default behavior)")
	flag.Parse()

	// Set up logging
	logFile := os.Stderr
	if !debug {
		logFile, _ = os.OpenFile(os.DevNull, os.O_WRONLY, 0)
	}
	log.SetOutput(logFile)

	// Create and run LSP server
	if err := serve(); err != nil {
		fatalf("LSP server error: %v", err)
	}
}
