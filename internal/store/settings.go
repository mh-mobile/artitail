package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"os"
	"regexp"
	"slices"
	"strings"
	"sync"
)

// Settings are the switches in the settings dialog, kept in <data>/.settings.json. Every change is a
// read-modify-write under one lock, so turning one switch never resets another.
type Settings struct {
	Share bool `json:"share"`
	Ask   bool `json:"ask"`
	// Colors: the owner's colors for the list's kind icons, by kind (KindColor); a kind left out has the page's own
	Colors map[string]string `json:"colors,omitempty"`
}

// The kinds a color may be set for (the page's icon names: ui/js KINDS), and how a color is written.
var (
	ColorKinds = []string{"html", "video", "audio", "pdf", "doc", "board", "whiteboard", "image", "file"}
	reColor    = regexp.MustCompile(`^#[0-9a-f]{6}$`)
)

// ErrColor: a kind not in ColorKinds, or a color not #rrggbb.
var ErrColor = errors.New("a kind of html, video, audio, pdf, doc, board, whiteboard, image or file, and a color as #rrggbb (empty: the default)")

// KindColor sets kind's color in s; "" puts back the default.
func (s *Settings) KindColor(kind, color string) error {
	color = strings.ToLower(color)
	if !slices.Contains(ColorKinds, kind) || color != "" && !reColor.MatchString(color) {
		return ErrColor
	}
	if color == "" {
		delete(s.Colors, kind)
		return nil
	}
	if s.Colors == nil {
		s.Colors = map[string]string{}
	}
	s.Colors[kind] = color
	return nil
}

type SettingsFile struct {
	Path string
	mu   sync.Mutex
	said bool // that it can't be read, in the log
}

// ErrSettings: the file is there, but isn't settings any more (a disk error, an edit by hand).
var ErrSettings = Words{"設定のファイル（データフォルダの .settings.json）が壊れているので、変更できません。直すか、データフォルダの外へ動かしてください（設定は初期値になります）", "The settings file (.settings.json in the data folder) is damaged, so nothing can be changed: mend it, or move it out of the data folder (the settings go back to their defaults)"}

// Load returns the switches; all off if the file can't be read.
func (f *SettingsFile) Load() Settings {
	if f == nil { // none kept (tests)
		return Settings{}
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	s, err := f.Read()
	if err != nil && !f.said {
		f.said = true
		log.Printf("settings: everything is off: %v", err)
	}
	return s
}

// Read reads the switches: missing, everything off. An error when the file is there but can't be read, or is
// damaged: a change written on top would turn the other switches off.
func (f *SettingsFile) Read() (Settings, error) {
	var s Settings
	b, err := os.ReadFile(f.Path)
	if errors.Is(err, fs.ErrNotExist) {
		return s, nil
	} else if err != nil {
		return s, err
	}
	if err := json.Unmarshal(b, &s); err != nil {
		return Settings{}, fmt.Errorf("%w (%w)", ErrSettings, err)
	}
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
