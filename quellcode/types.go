package main

// Merkmale eines Zugriffs
const (
	fCreate  = 1 << iota // neu angelegt
	fDelete              // gelöscht
	fRename              // umbenannt oder verschoben
	fDenied              // Windows hat den Zugriff verweigert
	fMapped              // über Speicherabbild gelesen, ohne Mengenangabe
	fBusy                // Datei war gesperrt
	fDir                 // Ordner
	fReplace             // vorhandener Inhalt verworfen
)

// Access fasst zusammen, was ein Prozess innerhalb eines Takts mit einer
// Datei gemacht hat.
type Access struct {
	PID           uint32
	Proc          string // Programmpfad, falls beim Start mitgelesen
	Path          string
	From          string // alter Pfad beim Umbenennen
	Opens         uint32
	Reads, Writes uint32
	RB, WB        uint64
	Flags         uint16
}

func (a *Access) changes() bool {
	return a.Writes > 0 || a.Flags&(fCreate|fDelete|fRename|fReplace) != 0
}
func (a *Access) reads() bool { return a.Reads > 0 || a.Flags&fMapped != 0 }

type ProcInfo struct {
	Path     string
	Name     string
	Services []string
}

type FileInfo struct {
	Desc, Company, Icon string
	Signed              int // 0 ungeprüft, 1 gültig, 2 keine Signatur, 3 ungültig
}

type Drive struct {
	Name  string `json:"name"` // C:
	Label string `json:"label"`
	Kind  string `json:"kind"` // fixed, removable, network, cd
	Free  uint64 `json:"free"`
	Total uint64 `json:"total"`
}

// CfaState beschreibt den „Überwachten Ordnerzugriff“ von Windows Defender.
type CfaState struct {
	OK      bool     `json:"ok"`
	Mode    int      `json:"mode"` // 0 aus, 1 an, 2 nur prüfen, 3/4 nur Bootsektoren
	Folders []string `json:"folders"`
	Apps    []string `json:"apps"`
	Active  bool     `json:"active"` // Defender ist der aktive Virenschutz
	Why     string   `json:"why"`
}

type BlockedEvent struct {
	App  string
	Path string
	Time int64
}

type User struct {
	PID  uint32 `json:"pid"`
	Name string `json:"name"`
}

// Platform kapselt alles, was vom Betriebssystem kommt. Es gibt eine
// Windows-Umsetzung und eine Simulation (Demo-Modus, Tests).
type Platform interface {
	Info() map[string]any
	Start(blocked func(BlockedEvent)) (warnings []string)
	Stop()
	Drain() []Access // Zugriffe seit dem letzten Aufruf
	Stats() (events, lost uint64)
	Proc(pid uint32) ProcInfo
	File(path string) FileInfo
	Drives() []Drive
	InUse(path string) ([]User, error)
	Kill(pid uint32) error
	Suspend(pid uint32, on bool) error
	OpenPath(path string) error

	CfaMode() int // -1 unbekannt; schnell, für die laufende Anzeige
	Cfa() CfaState
	CfaSet(what string, on bool, arg string) error // mode, folder, app

	Autostart() bool
	SetAutostart(on bool) error
}
