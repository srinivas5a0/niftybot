package main

import (
	"os"
	"testing"
)

// Tests must never reach the real kite CLI or write into your trade logs.
func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "niftybot-test")
	if err != nil {
		panic(err)
	}
	os.Setenv("PATH", "")
	if err := os.Chdir(dir); err != nil {
		panic(err)
	}
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}
