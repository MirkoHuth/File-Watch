package main

import (
	"encoding/binary"
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"
	"unicode/utf16"
)

func ev(parts ...any) []byte {
	var b []byte
	for _, p := range parts {
		switch x := p.(type) {
		case uint64:
			b = binary.LittleEndian.AppendUint64(b, x)
		case int:
			b = binary.LittleEndian.AppendUint32(b, uint32(x))
		case uint32:
			b = binary.LittleEndian.AppendUint32(b, x)
		case string:
			for _, c := range utf16.Encode([]rune(x)) {
				b = binary.LittleEndian.AppendUint16(b, c)
			}
			b = append(b, 0, 0)
		}
	}
	return b
}

func TestTrace(t *testing.T) {
	const vol = `\Device\HarddiskVolume3`
	u := func(n int) uint64 { return uint64(n) }
	for _, ver := range []uint8{0, 1} {
		tr := newTracker()
		create := func(irp, obj int, opts uint32, name string) {
			if ver == 0 {
				tr.Event(evCreate, 0, 77, ev(u(irp), u(9), u(obj), opts, 0, 0, name))
			} else {
				tr.Event(evCreate, 1, 77, ev(u(irp), u(obj), 9, opts, 0, 0, name))
			}
		}
		io := func(id uint16, irp, obj, size, flags int) {
			if ver == 0 {
				tr.Event(id, 0, 77, ev(u(0), u(irp), u(9), u(obj), u(1000+obj), size, flags))
			} else {
				tr.Event(id, 1, 77, ev(u(0), u(irp), u(obj), u(1000+obj), 9, size, flags, 0))
			}
		}
		end := func(irp, info int, st uint32) { tr.Event(evOpEnd, 0, 77, ev(u(irp), u(info), st)) }
		path := func(id uint16, obj int, name string) {
			if ver == 0 {
				tr.Event(id, 0, 77, ev(u(5), u(9), u(obj), u(1), u(1), 13, name))
			} else {
				tr.Event(id, 1, 77, ev(u(5), u(obj), u(1), u(1), 9, 13, name))
			}
		}
		create(1, 10, 3<<24, vol+`\Users\Ä\a.txt`) // neu angelegt
		end(1, 2, 0)
		io(evWrite, 2, 10, 500, 0)
		end(2, 500, 0)
		io(evWrite, 3, 10, 4096, 0x43) // Dateicache, zählt nicht doppelt
		end(3, 4096, 0)
		create(4, 11, 1<<24, vol+`\b.bin`)
		end(4, 1, 0)
		io(evRead, 5, 11, 65536, 0)
		end(5, 100, 0) // nur 100 Byte geliefert
		create(6, 12, 1<<24, vol+`\fehlt.txt`)
		end(6, 0, 0xC0000034)
		create(7, 13, 1<<24, vol+`\geheim.txt`)
		end(7, 0, stDenied)
		create(8, 14, 1<<24|1, vol+`\Ordner`)
		end(8, 1, 0)
		create(9, 15, 1<<24, `\Device\NamedPipe\x`)
		end(9, 1, 0)
		io(evRead, 20, 15, 10, 0)
		create(21, 16, 1<<24, vol+`\alt.docx`)
		end(21, 1, 0)
		path(evRenamePath, 16, vol+`\neu.docx`)
		path(evDeletePath, 11, vol+`\b.bin`)
		create(22, 17, 5<<24, vol+`\ersetzt.txt`)
		end(22, 3, 0)
		create(23, 18, 1<<24, vol+`\map.dll`)
		end(23, 1, 0)
		io(evRead, 24, 18, 4096, 0x43)
		io(evRead, 25, 99, 4096, 0) // schon vor dem Start offen
		tr.Event(evNameCreate, 0, 0, ev(u(1000+98), vol+`\perkey.txt`))
		io(evRead, 26, 98, 10, 0)
		end(26, 10, 0)
		if tr.unknown[99] != 77 {
			t.Error("unbekannte Datei nicht vorgemerkt")
		}
		tr.named(99, vol+`\spaet.db`)
		io(evRead, 27, 99, 10, 0)
		end(27, 10, 0)

		m := tr.drain()
		get := func(p string) *Access { return m[accKey{77, vol + p}] }
		if a := get(`\Users\Ä\a.txt`); a == nil || a.WB != 500 || a.Writes != 1 || a.Flags != fCreate {
			t.Errorf("v%d anlegen: %+v", ver, a)
		}
		if a := get(`\b.bin`); a == nil || a.RB != 100 || a.Flags != fDelete {
			t.Errorf("v%d lesen/löschen: %+v", ver, a)
		}
		if a := get(`\geheim.txt`); a == nil || a.Flags != fDenied || a.Opens != 0 {
			t.Errorf("v%d verweigert: %+v", ver, a)
		}
		if a := get(`\neu.docx`); a == nil || a.Flags != fRename || a.From != vol+`\alt.docx` {
			t.Errorf("v%d umbenennen: %+v", ver, a)
		}
		if a := get(`\ersetzt.txt`); a == nil || a.Flags != fReplace {
			t.Errorf("v%d ersetzen: %+v", ver, a)
		}
		if a := get(`\map.dll`); a == nil || a.Flags != fMapped || a.RB != 0 {
			t.Errorf("v%d Speicherabbild: %+v", ver, a)
		}
		for _, p := range []string{`\perkey.txt`, `\spaet.db`} {
			if a := get(p); a == nil || a.RB != 10 {
				t.Errorf("v%d %s: %+v", ver, p, a)
			}
		}
		if get(`\fehlt.txt`) != nil || get(`\Ordner`) != nil || len(m) != 9 {
			t.Errorf("v%d: %d Einträge", ver, len(m))
		}
		// Zugriff ohne Endmeldung geht nicht verloren
		io(evRead, 40, 10, 77, 0)
		n := uint64(0)
		for i := 0; i < 8; i++ {
			for _, a := range tr.drain() {
				n += a.RB
			}
		}
		if n != 77 {
			t.Errorf("ohne Ende: %d", n)
		}
		for i := range 60 { // abgeschnittene Daten dürfen nichts auslösen
			for _, id := range []uint16{10, 11, 12, 15, 16, 24, 26, 27} {
				tr.Event(id, ver, 1, make([]byte, i))
			}
		}
	}
}

func TestDosPath(t *testing.T) {
	d := map[string]string{`\Device\HarddiskVolume3`: "C:", `\Device\HarddiskVolume30`: "D:"}
	for in, want := range map[string]string{
		`\Device\HarddiskVolume3\a\b.txt`:                        `C:\a\b.txt`,
		`\device\harddiskvolume30\x`:                             `D:\x`,
		`\Device\HarddiskVolume3`:                                `C:`,
		`\Device\HarddiskVolume3\a.exe:Zone.Identifier`:          `C:\a.exe`,
		`\Device\HarddiskVolume7\EFI\x`:                          `Volume 7\EFI\x`,
		`\Device\Mup\;LanmanRedirector\;Z:00001\nas\media\s.mp3`: `\\nas\media\s.mp3`,
		`\Device\Mup\nas\media\s.mp3`:                            `\\nas\media\s.mp3`,
	} {
		if g := dosPath(in, d); g != want {
			t.Errorf("%s: %s", in, g)
		}
	}
	if imageName(append([]byte{1, 2, 3, 4, 5, 6, 7, 8, 9}, ev(`\Device\HarddiskVolume3\w.exe`)...)) != `\Device\HarddiskVolume3\w.exe` {
		t.Error("imageName")
	}
}

func TestPlaces(t *testing.T) {
	for p, want := range map[string]string{
		`C:\Users\Me\Documents\x\a.docx`:                      "personal|Documents",
		`C:\Users\Me\a.txt`:                                   "personal|Me (user folder)",
		`C:\Users\Me\NTUSER.DAT`:                              "system|User profile",
		`C:\Users\Me\AppData\Local\Google\Chrome\User Data\x`: "apps|Google Chrome data",
		`C:\Users\Me\AppData\Local\Temp\a\b.tmp`:              "apps|Temporary files",
		`C:\Users\Me\AppData\Local\Packages\A.B_8wek\x\y`:     "apps|A.B data",
		`C:\Users\Me\.cache\x\y`:                              "apps|.cache",
		`C:\Windows\System32\a.dll`:                           `system|Windows\System32`,
		`C:\Windows\Temp\a`:                                   "apps|Temporary files",
		`C:\Program Files\Foo\a.exe`:                          "apps|Foo",
		`C:\ProgramData\Foo\a`:                                "apps|Foo data",
		`D:\DEV\File_Watch\src\a.go`:                          `personal|D:\DEV\File_Watch`,
		`D:\a.txt`:                                            `personal|D:\`,
		`C:\pagefile.sys`:                                     "system|Windows memory files",
		`F:\x\a.txt`:                                          `ext|F:\x`,
		`\\nas\media\a\b.mp3`:                                 `ext|\\nas\media`,
		`E:\SteamLibrary\steamapps\x\a.pak`:                   `apps|E:\SteamLibrary\steamapps`,
		`C:`:                                                  "system|C: (raw disk access)",
	} {
		g := placeOf(p, map[string]bool{"F:": true})
		if g.Zone+"|"+g.Name != want {
			t.Errorf("%s: %+v", p, g)
		}
	}
}

type fake struct {
	Sim
	next []Access
	proc map[uint32]string
	sig  int
}

func (f *fake) Drain() []Access         { x := f.next; f.next = nil; return x }
func (f *fake) Stats() (uint64, uint64) { return 0, 0 }
func (f *fake) Proc(p uint32) ProcInfo  { return ProcInfo{Path: f.proc[p], Name: baseName(f.proc[p])} }
func (f *fake) File(string) FileInfo    { return FileInfo{Signed: f.sig} }

func setup(t *testing.T, sig int) (*Engine, *fake) {
	f := &fake{Sim: *NewSim(), proc: map[uint32]string{50: `C:\Tools\x.exe`, 51: `C:\Windows\System32\svchost.exe`, 52: `C:\Program Files\Google\Chrome\Application\chrome.exe`, 53: `C:\Tools\svchost.exe`}, sig: sig}
	e := NewEngine(f, t.TempDir())
	e.st.Born = 1
	go e.fileWorker()
	t.Cleanup(func() { close(e.quit) })
	return e, f
}

func (e *Engine) kindsOf() map[string]int {
	time.Sleep(60 * time.Millisecond)
	e.mu.Lock()
	defer e.mu.Unlock()
	m := map[string]int{}
	for _, a := range e.st.Alerts {
		m[a.Kind] = a.Sev
	}
	return m
}

func TestDetect(t *testing.T) {
	const doc = `C:\Users\Me\Documents\`
	login := `C:\Users\Me\AppData\Local\Google\Chrome\User Data\Default\Login Data`
	now := time.Now()

	e, f := setup(t, 2)
	f.next = []Access{{PID: 52, Path: login, Reads: 1}, {PID: 51, Path: login, Reads: 1}}
	e.Tick(now)
	if k := e.kindsOf(); k["secret"] != 0 {
		t.Error("Eigentümer gemeldet", k)
	}
	f.next = []Access{{PID: 50, Path: login, Reads: 1}, {PID: 53, Path: doc + "a", Reads: 1}}
	e.Tick(now)
	if k := e.kindsOf(); k["secret"] != 3 || k["masquerade"] != 3 {
		t.Error("nicht gemeldet", k)
	}

	e, f = setup(t, 1)
	for i := range 25 {
		n := doc + string(rune('a'+i)) + ".docx"
		f.next = append(f.next, Access{PID: 50, Path: n + ".lock3d", From: n, Flags: fRename})
	}
	e.Tick(now)
	if k := e.kindsOf(); k["ransom"] != 3 {
		t.Error("Verschlüsselung", k)
	}

	e, f = setup(t, 1)
	for i := range 90 { // selbst angelegte Dateien zählen nicht
		f.next = append(f.next, Access{PID: 50, Path: doc + string(rune('a'+i%3)) + `\` + string(rune(200+i)) + ".jpg", Writes: 1, Flags: fCreate})
	}
	e.Tick(now)
	if k := e.kindsOf(); k["mass"] != 0 || k["ransom"] != 0 {
		t.Error("Fehlalarm", k)
	}
	for i := range 90 {
		f.next = append(f.next, Access{PID: 50, Path: doc + string(rune('a'+i%3)) + `\alt` + string(rune(200+i)) + ".jpg", Writes: 1})
	}
	e.Tick(now)
	if k := e.kindsOf(); k["mass"] != 2 {
		t.Error("Massenänderung", k)
	}
	f.next = []Access{{PID: 50, Path: `C:\Windows\System32\drivers\etc\hosts`, Writes: 1}, {PID: 50, Path: doc + "Rechnung.pdf.exe", Flags: fCreate}, {PID: 50, Path: "D:", Writes: 2},
		{PID: 50, Path: `C:\Users\Me\AppData\Roaming\Microsoft\Windows\Start Menu\Programs\Startup\x.lnk`, Flags: fCreate}}
	e.Tick(now)
	if k := e.kindsOf(); k["hosts"] != 2 || k["disguise"] != 2 || k["raw"] != 2 || k["autostart"] != 2 {
		t.Error(k)
	}
}

func call(t *testing.T, e *Engine, m, p string) any {
	t.Helper()
	v, err := e.Call(m, json.RawMessage(p))
	if err != nil {
		t.Fatalf("%s: %v", m, err)
	}
	return v
}

func TestRulesAndLog(t *testing.T) {
	e, f := setup(t, 1)
	for _, bad := range []string{`{}`, `{"path":"Documents","op":"any"}`, `{"path":"C:\\a*","op":"any"}`, `{"app":"C:\\Windows\\explorer.exe","op":"any","pause":true}`} {
		if _, err := e.Call("rule.add", json.RawMessage(`{"rule":`+bad+`}`)); err == nil {
			t.Error("angenommen:", bad)
		}
	}
	call(t, e, "rule.add", `{"rule":{"name":"R","path":"\"D:\\Geheim\\\"","op":"change","except":"windows","pause":true}}`)
	now := time.Now()
	f.next = []Access{{PID: 50, Path: `D:\Geheimnis\a.txt`, Writes: 1}, {PID: 50, Path: `D:\Geheim\a.txt`, Reads: 1}, {PID: 51, Path: `D:\Geheim\a.txt`, Writes: 1}}
	e.Tick(now)
	if e.st.Rules[0].Hits != 0 {
		t.Error("falscher Treffer")
	}
	f.next = []Access{{PID: 50, Path: `D:\geheim\Sub\a.txt`, Writes: 1, WB: 5}}
	e.Tick(now)
	if e.st.Rules[0].Hits != 1 || !f.stopped[50] || e.st.Paused[50] == "" {
		t.Error("Regel ohne Wirkung", e.st.Rules[0], f.stopped)
	}
	call(t, e, "app.pause", `{"key":"c:\\tools\\x.exe","on":false}`)
	if f.stopped[50] || len(e.st.Paused) != 0 {
		t.Error("nicht fortgesetzt")
	}
	if _, err := e.Call("app.pause", json.RawMessage(`{"key":"c:\\windows\\system32\\svchost.exe","on":true}`)); err == nil {
		t.Error("svchost angehalten")
	}
	l := call(t, e, "log", `{"q":"sub\\a.txt"}`).(map[string]any)["rows"].([]jline)
	if len(l) != 1 || l[0].O != "w" || l[0].W != 5 {
		t.Errorf("Protokoll: %+v", l)
	}
	if n := len(call(t, e, "log", `{"q":"geheim","op":"r"}`).(map[string]any)["rows"].([]jline)); n != 1 {
		t.Error("Filter", n)
	}
	r := call(t, e, "files", `{"scope":"changes","group":"app"}`).(map[string]any)
	if r["total"].(int) != 3 {
		t.Error("Liste", r["total"])
	}
	for _, k := range []string{"files", "log", "usage"} {
		p := call(t, e, "export", `{"kind":"`+k+`"}`).(string)
		if b, _ := os.ReadFile(p); strings.Count(string(b), "\n") < 2 {
			t.Error("Export leer:", k)
		}
	}
	s := call(t, e, "settings", `{"settings":{"massFiles":1}}`).(Settings)
	if s.MassFiles != 20 || s.JournalDays != 7 || !s.Tray {
		t.Errorf("%+v", s)
	}
	e.Save()
	if st := e.store.Load(); len(st.Rules) != 1 {
		t.Error("Regel nicht gespeichert")
	}
}

func BenchmarkTrace(b *testing.B) {
	tr := newTracker()
	c := ev(uint64(1), uint64(10), 9, 1<<24, 0, 0, `\Device\HarddiskVolume3\Users\Me\Documents\Projekt\Datei.txt`)
	r := ev(uint64(0), uint64(2), uint64(10), uint64(5), 9, 4096, 0, 0)
	x := ev(uint64(2), uint64(4096), 0)
	tr.Event(evCreate, 1, 7, c)
	for b.Loop() {
		tr.Event(evRead, 1, 7, r)
		tr.Event(evOpEnd, 0, 7, x)
	}
}
