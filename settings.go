package main

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"sync"
)

// Settings are the switches in the settings dialog, kept in <data>/.settings.json. Every change is a
// read-modify-write under one lock, so turning one switch never resets another.
type Settings struct {
	Share bool `json:"share"`
	Ask   bool `json:"ask"`
}

type settingsFile struct {
	path string
	mu   sync.Mutex
}

// Load returns the switches; all off if the file can't be read.
func (f *settingsFile) Load() Settings {
	f.mu.Lock()
	defer f.mu.Unlock()
	s, _ := f.load()
	return s
}

// load reads the switches: missing or damaged, everything off. An error when the file is there but can't be
// read: a change written on top would turn the other switches off.
func (f *settingsFile) load() (Settings, error) {
	var s Settings
	b, err := os.ReadFile(f.path)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return s, err
	}
	json.Unmarshal(b, &s)
	return s, nil
}

func (f *settingsFile) Update(change func(*Settings)) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	s, err := f.load()
	if err != nil {
		return err
	}
	change(&s)
	return writeJSONAtomic(f.path, s)
}
