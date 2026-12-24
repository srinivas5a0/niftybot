package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

type Config struct {
	SymbolsFile string `json:"symbols_file"`
}

func readConfig(path string) (Config, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return Config{}, fmt.Errorf("read config %s: %w", path, err)
	}

	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	var config Config
	if err := decoder.Decode(&config); err != nil {
		return Config{}, fmt.Errorf("parse config %s: %w", path, err)
	}
	if err := decoder.Decode(&struct{}{}); err != io.EOF {
		if err == nil {
			return Config{}, fmt.Errorf("parse config %s: multiple JSON values", path)
		}
		return Config{}, fmt.Errorf("parse config %s: %w", path, err)
	}
	config.SymbolsFile = strings.TrimSpace(config.SymbolsFile)
	if config.SymbolsFile == "" {
		return Config{}, fmt.Errorf("config %s must set symbols_file", path)
	}
	if !filepath.IsAbs(config.SymbolsFile) {
		config.SymbolsFile = filepath.Join(filepath.Dir(path), config.SymbolsFile)
	}
	return config, nil
}

func resolveSymbolsPath(configPath, cliPath string, cliPathSet bool) (string, error) {
	config, err := readConfig(configPath)
	if err != nil {
		return "", err
	}
	if cliPathSet {
		if strings.TrimSpace(cliPath) == "" {
			return "", fmt.Errorf("-symbols cannot be empty")
		}
		return cliPath, nil
	}
	return config.SymbolsFile, nil
}
