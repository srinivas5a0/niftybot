package main

import (
	"io"
	"log"
	"os"
	"path/filepath"
	"time"
)

func openLogFile(dir string, now time.Time) (*os.File, error) {
	if err := os.MkdirAll(dir, 0755); err != nil {
		return nil, err
	}
	name := filepath.Join(dir, now.In(ist).Format("2006-01-02")+".log")
	return os.OpenFile(name, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0644)
}

func setupLogging() (*os.File, error) {
	file, err := openLogFile("logs", time.Now())
	if err != nil {
		return nil, err
	}
	log.SetOutput(io.MultiWriter(os.Stderr, file))
	log.SetFlags(log.Ldate | log.Ltime | log.Lshortfile)
	return file, nil
}
