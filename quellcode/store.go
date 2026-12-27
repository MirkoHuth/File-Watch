package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
	"time"
)

type Settings struct {
	Theme       string `json:"theme"`  // auto, hell, dunkel
	Notify      string `json:"notify"` // aus, wichtig, alles
	Tray        bool   `json:"tray"`
	Quiet       bool   `json:"quiet"` // Windows-Eigenbetrieb in Live ausblenden
	AlertNewApp bool   `json:"alertNewApp"`
	Secrets     bool   `json:"secrets"`
	MassFiles   int    `json:"massFiles"`
	WriteGB     int    `json:"writeGb"`
	ListMin     int    `json:"listMin"`
	Journal     bool   `json:"journal"`
	JournalDays int    `json:"journalDays"`
	KeepDays    int    `json:"keepDays"`
}

type AppMem struct {
	First    int64  `json:"first"`
	Name     string `json:"name"`
	Path     string `json:"path"`
	Personal bool   `json:"personal,omitempty"` // hat schon persönliche Dateien angefasst
	MaxW5    uint64 `json:"maxW5,omitempty"`
	Trusted  bool   `json:"trusted,omitempty"`
}

type Alert struct {
	ID     int64  `json:"id"`
	Time   int64  `json:"time"`
	Last   int64  `json:"last"`
	Count  int    `json:"count"`
	Sev    int    `json:"sev"` // 0 Info, 1 Hinweis, 2 Warnung, 3 Kritisch
	Kind   string `json:"kind"`
	Title  string `json:"title"`
	Text   string `json:"text"`
	Advice string `json:"advice"`
	App    string `json:"app"`
	Key    string `json:"path"`
	File   string `json:"file"`
	Read   bool   `json:"read"`
	Dedup  string `json:"dedup"`
}

type Usage map[string][2]uint64 // Schlüssel → [gelesen, geschrieben]

type State struct {
	Version  int                `json:"version"`
	Born     int64              `json:"born"`
	Settings Settings           `json:"settings"`
	Apps     map[string]*AppMem `json:"apps"`
	Alerts   []*Alert           `json:"alerts"`
	Hours    map[int64]Usage    `json:"hours"`  // Unix-Stunde → Programm
	Places   map[int64]Usage    `json:"places"` // Unix-Stunde → Ordner
	Rules    []*Rule            `json:"rules"`
	Paused   map[uint32]string  `json:"paused"` // angehaltene Prozesse → Programmpfad
	NextID   int64              `json:"nextId"`
}

type Store struct {
	dir string
	mu  sync.Mutex
}

func (s *Store) path() string { return filepath.Join(s.dir, "state.json") }

func (s *Store) Load() *State {
	st := &State{}
	b, err := os.ReadFile(s.path())
	if err == nil && json.Unmarshal(b, st) != nil {
		// Beschädigte Datei nicht überschreiben, sondern zur Seite legen
		_ = os.Rename(s.path(), s.path()+".defekt-"+time.Now().Format("20060102-150405"))
		st = &State{}
	}
	if st.Version == 0 {
		st.Version = 1
		st.Born = time.Now().Unix()
		st.Settings = Settings{Theme: "auto", Notify: "wichtig", Tray: true, Quiet: true, AlertNewApp: true, Secrets: true, MassFiles: 60, WriteGB: 20, ListMin: 10, Journal: true, JournalDays: 7, KeepDays: 31}
	}
	if st.Apps == nil {
		st.Apps = map[string]*AppMem{}
	}
	if st.Hours == nil {
		st.Hours = map[int64]Usage{}
	}
	if st.Places == nil {
		st.Places = map[int64]Usage{}
	}
	if st.Paused == nil {
		st.Paused = map[uint32]string{}
	}
	return st
}

func (s *Store) Save(b []byte) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	_ = os.MkdirAll(s.dir, 0o755)
	tmp := s.path() + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, s.path())
}
