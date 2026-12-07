package store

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

type SettingsFile struct {
	Path string
	mu   sync.Mutex
}

// Load returns the switches; all off if the file can't be read.
func (f *SettingsFile) Load() Settings {
	f.mu.Lock()
	defer f.mu.Unlock()
	s, _ := f.Read()
	return s
}

// Read reads the switches: missing or damaged, everything off. An error when the file is there but can't be
// read: a change written on top would turn the other switches off.
func (f *SettingsFile) Read() (Settings, error) {
	var s Settings
	b, err := os.ReadFile(f.Path)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return s, err
	}
	json.Unmarshal(b, &s)
	return s, nil
}

func (f *SettingsFile) Update(change func(*Settings)) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	s, err := f.Read()
	if err != nil {
		return err
	}
	change(&s)
	return writeJSONAtomic(f.Path, s)
}
