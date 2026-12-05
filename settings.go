package main

import (
	"encoding/json"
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

func (f *settingsFile) Load() Settings {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.load()
}

func (f *settingsFile) load() Settings {
	var s Settings
	b, _ := os.ReadFile(f.path)
	json.Unmarshal(b, &s) // missing or damaged: everything off
	return s
}

func (f *settingsFile) Update(change func(*Settings)) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	s := f.load()
	change(&s)
	return writeJSONAtomic(f.path, s)
}
