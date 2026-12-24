package main

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestResolveSymbolsPathFromConfigAndLoadCSV(t *testing.T) {
	dir := t.TempDir()
	configPath := filepath.Join(dir, "config.json")
	csvPath := filepath.Join(dir, "symbols.csv")
	if err := os.WriteFile(configPath, []byte(`{"symbols_file":"symbols.csv"}`), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(csvPath, []byte("Company Name,Symbol\nExample Ltd, EXAMPLE \nAnother Inc,OTHER\n"), 0600); err != nil {
		t.Fatal(err)
	}

	path, err := resolveSymbolsPath(configPath, "", false)
	if err != nil {
		t.Fatal(err)
	}
	if path != csvPath {
		t.Fatalf("symbols path = %q, want %q", path, csvPath)
	}
	symbols, err := loadSymbols(path)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"EXAMPLE", "OTHER"}; !reflect.DeepEqual(symbols, want) {
		t.Fatalf("symbols = %v, want %v", symbols, want)
	}
}

func TestResolveSymbolsPathCommandLineOverride(t *testing.T) {
	configPath := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(configPath, []byte(`{"symbols_file":"configured.csv"}`), 0600); err != nil {
		t.Fatal(err)
	}

	got, err := resolveSymbolsPath(configPath, "override.csv", true)
	if err != nil {
		t.Fatal(err)
	}
	if got != "override.csv" {
		t.Fatalf("symbols path = %q, want command-line override", got)
	}
}

func TestReadConfigRejectsInvalidConfig(t *testing.T) {
	for name, content := range map[string]string{
		"invalid JSON": `{"symbols_file":`,
		"unknown key":  `{"symbols_file":"symbols.csv","symblos_file":"typo.csv"}`,
		"missing path": `{}`,
		"blank path":   `{"symbols_file":"   "}`,
		"extra value":  `{"symbols_file":"symbols.csv"} {}`,
	} {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "config.json")
			if err := os.WriteFile(path, []byte(content), 0600); err != nil {
				t.Fatal(err)
			}
			if _, err := readConfig(path); err == nil {
				t.Fatal("expected invalid config error")
			}
		})
	}
}

func TestLoadSymbolsRejectsMissingSymbolColumn(t *testing.T) {
	path := filepath.Join(t.TempDir(), "symbols.csv")
	if err := os.WriteFile(path, []byte("Company Name,ISIN\nExample Ltd,XX\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := loadSymbols(path); err == nil {
		t.Fatal("expected missing Symbol column error")
	}
}

func TestLoadSymbolsRejectsMalformedCSV(t *testing.T) {
	path := filepath.Join(t.TempDir(), "symbols.csv")
	if err := os.WriteFile(path, []byte("Company Name,Symbol\nExample Ltd,EXAMPLE,unexpected\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := loadSymbols(path); err == nil {
		t.Fatal("expected malformed CSV error")
	}
}
