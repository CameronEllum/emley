package main

import (
	"io"
	"log"
	"os"
	"path/filepath"
)

// Log to data/gateway.log as well as stderr. When the gateway is built with
// -H windowsgui there is no console, so the log file is the only place to see
// startup errors or http errors.
func init() {
	if err := os.MkdirAll("data", 0o755); err != nil {
		return
	}
	f, err := os.OpenFile(filepath.Join("data", "gateway.log"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return
	}
	// File first: in GUI mode stderr may be an invalid handle, but the log
	// entry is already written.
	log.SetOutput(io.MultiWriter(f, os.Stderr))
}
