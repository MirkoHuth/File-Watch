package main

import (
	"fmt"
	"math/rand"
	"strings"
	"sync"
	"time"
)

// Sim ist eine Plattform mit erfundenen Daten: für den Demo-Modus
// (FileWatch.exe --demo) und zum Testen der Oberfläche.
type Sim struct {
	mu      sync.Mutex
	rnd     *rand.Rand
	t       int
	ev      uint64
	stopped map[uint32]bool
	killed  map[uint32]bool
	cfa     CfaState
	auto    bool
}

type simProc struct {
	pid                 uint32
	path, desc, company string
	signed              int
	svc                 []string
}

var simProcs = []simProc{
	{4120, `C:\Program Files\Mozilla Firefox\firefox.exe`, "Firefox", "Mozilla Corporation", 1, nil},
	{5212, `C:\Users\Demo\AppData\Roaming\Spotify\Spotify.exe`, "Spotify", "Spotify AB", 1, nil},
	{6604, `C:\Program Files (x86)\Steam\steam.exe`, "Steam", "Valve Corporation", 1, nil},
	{8044, `C:\Program Files\Microsoft VS Code\Code.exe`, "Visual Studio Code", "Microsoft Corporation", 1, nil},
	{9032, `C:\Program Files\Microsoft OneDrive\OneDrive.exe`, "Microsoft OneDrive", "Microsoft Corporation", 1, nil},
	{7300, `C:\Program Files\Microsoft Office\root\Office16\WINWORD.EXE`, "Microsoft Word", "Microsoft Corporation", 1, nil},
	{7410, `C:\Program Files\Adobe\Adobe Lightroom Classic\Lightroom.exe`, "Adobe Lightroom Classic", "Adobe Inc.", 1, nil},
	{3380, `C:\ProgramData\Microsoft\Windows Defender\Platform\4.18\MsMpEng.exe`, "Antimalware Service Executable", "Microsoft Corporation", 1, []string{"WinDefend"}},
	{2210, `C:\Windows\System32\SearchIndexer.exe`, "Microsoft Windows Search Indexer", "Microsoft Corporation", 1, []string{"WSearch"}},
	{1420, `C:\Windows\System32\svchost.exe`, "Host Process for Windows Services", "Microsoft Corporation", 1, []string{"SysMain", "wuauserv"}},
	{5012, `C:\Windows\explorer.exe`, "Windows Explorer", "Microsoft Corporation", 1, nil},
	{4, ``, "System", "", 1, nil},
	{9900, `C:\Users\Demo\AppData\Local\Temp\7zS4A\helper_x64.exe`, "", "", 2, nil},
	{9950, `C:\Users\Demo\Downloads\invoice_viewer.exe`, "", "", 2, nil},
}

func NewSim() *Sim {
	return &Sim{rnd: rand.New(rand.NewSource(7)), stopped: map[uint32]bool{}, killed: map[uint32]bool{},
		cfa: CfaState{OK: true, Active: true, Folders: []string{`D:\Photos`}, Apps: []string{`C:\Program Files\Adobe\Adobe Lightroom Classic\Lightroom.exe`}}}
}

func (s *Sim) Info() map[string]any {
	return map[string]any{"admin": true, "traffic": true, "demo": true, "host": "DEMO-PC", "home": `C:\Users\Demo`}
}

func (s *Sim) Start(blocked func(BlockedEvent)) []string {
	go func() {
		time.Sleep(2 * time.Second)
		blocked(BlockedEvent{App: `C:\Tools\old_scanner.exe`, Path: `C:\Users\Demo\Documents\Scan 0412.pdf`, Time: time.Now().Unix() - 5400})
	}()
	return nil
}
func (s *Sim) Stop() {}
func (s *Sim) Stats() (uint64, uint64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.ev, 0
}

func (s *Sim) Drain() []Access {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.t++
	t, r := s.t, s.rnd
	var out []Access
	add := func(pid uint32, p string, rb, wb int, f uint16) {
		if s.stopped[pid] || s.killed[pid] {
			return
		}
		a := Access{PID: pid, Path: p, Opens: 1, Flags: f, RB: uint64(rb), WB: uint64(wb)}
		if rb > 0 {
			a.Reads = uint32(rb/65536 + 1)
		}
		if wb > 0 {
			a.Writes = uint32(wb/65536 + 1)
		}
		s.ev += uint64(a.Reads + a.Writes + 2)
		out = append(out, a)
	}
	n := func(k int) int { return r.Intn(k) }
	const u = `C:\Users\Demo\`
	ff := u + `AppData\Roaming\Mozilla\Firefox\Profiles\k2x.default\`
	add(4120, u+fmt.Sprintf(`AppData\Local\Mozilla\Firefox\Profiles\k2x.default\cache2\entries\%08X`, r.Uint32()), 0, 20000+n(300000), fCreate)
	if t%3 == 0 {
		add(4120, ff+"places.sqlite", 32768, 32768*(1+n(4)), 0)
		add(4120, ff+"cookies.sqlite", 4096, 8192, 0)
	}
	if t%40 > 8 && t%40 < 26 {
		add(4120, u+`Downloads\ubuntu-26.10-desktop-amd64.iso.part`, 0, 9_000_000+n(4_000_000), 0)
	}
	if t%4 == 0 {
		add(5212, u+fmt.Sprintf(`AppData\Local\Spotify\Data\%02x\%08x.file`, n(256), n(1<<30)), 0, 160000+n(500000), fCreate)
	}
	if t%60 > 12 && t%60 < 50 {
		add(6604, fmt.Sprintf(`E:\SteamLibrary\steamapps\downloading\2246340\chunk_%02d.pak`, t/9%40), 2_000_000, 24_000_000+n(20_000_000), 0)
	}
	if t%2 == 0 {
		add(8044, fmt.Sprintf(`D:\DEV\Garden_Pump\src\%s`, []string{"main.ino", "sensor.cpp", "sensor.h", "config.h", "README.md"}[n(5)]), 6000, 0, 0)
	}
	if t%11 == 5 {
		add(8044, `D:\DEV\Garden_Pump\src\main.ino`, 0, 6200, fReplace)
		add(8044, u+`AppData\Roaming\Code\User\workspaceStorage\state.vscdb`, 8192, 16384, 0)
	}
	if t%7 == 2 {
		add(7300, u+`Documents\Letters\Insurance claim.docx`, 0, 48000, 0)
		add(7300, u+`Documents\Letters\~$surance claim.docx`, 0, 162, fCreate)
		add(7300, u+`AppData\Roaming\Microsoft\Word\AutoRecovery save of Insurance claim.asd`, 0, 52000, 0)
	}
	if t%30 < 20 {
		add(7410, fmt.Sprintf(`D:\Photos\2026\Norway\DSC_%04d.NEF`, 2100+t%400), 14_000_000+n(9_000_000), 0, 0)
		if t%3 == 0 {
			add(7410, `D:\Photos\Lightroom\Catalog.lrcat`, 65536, 131072, 0)
		}
	}
	if t%9 == 3 {
		f := fmt.Sprintf(`D:\Photos\2026\Norway\DSC_%04d.NEF`, 2100+t%400)
		add(9032, f, 0, 0, 0)
		add(9032, u+`OneDrive\Documents\Budget 2026.xlsx`, 88000, 0, 0)
		add(9032, u+`AppData\Local\Microsoft\OneDrive\logs\Personal\SyncEngine.odl`, 0, 24000, 0)
	}
	add(3380, simDisk[n(len(simDisk))], 200000+n(3_000_000), 0, 0)
	if t%3 == 1 {
		add(2210, fmt.Sprintf(`%sDocuments\Archive\Statement %02d-2025.pdf`, u, 1+n(12)), 180000, 0, 0)
		add(2210, `C:\ProgramData\Microsoft\Search\Data\Applications\Windows\Windows.db`, 65536, 262144, 0)
	}
	add(1420, `C:\Windows\Prefetch\FIREFOX.EXE-1A2B3C4D.pf`, 32000, 0, 0)
	if t%2 == 0 {
		add(1420, `C:\Windows\System32\winevt\Logs\System.evtx`, 0, 69632, 0)
		add(4, `C:\Windows\System32\config\SOFTWARE.LOG1`, 0, 40960, 0)
	}
	if t%25 == 12 {
		add(5012, u+`Desktop\Old notes.txt`, 0, 0, fDelete)
		out = append(out, Access{PID: 5012, Path: u + `Pictures\Garden 2026.jpg`, From: u + `Pictures\IMG_2231.jpg`, Opens: 1, Flags: fRename})
	}
	if t%17 == 4 {
		add(8044, `C:\Windows\System32\config\SAM`, 0, 0, fDenied)
	}
	if t > 25 && t%20 == 6 {
		add(9900, u+`AppData\Local\Google\Chrome\User Data\Default\Login Data`, 61440, 0, 0)
		add(9900, u+`AppData\Local\Temp\7zS4A\out.tmp`, 0, 61440, fCreate)
	}
	if t >= 60 && t < 600 {
		for i := 0; i < 3 && !s.stopped[9950] && !s.killed[9950]; i++ {
			k := (t-60)*3 + i
			f := fmt.Sprintf(`%sDocuments\%s\Report %03d.docx`, u, []string{"Work", "Private", "Taxes", "Letters"}[k%4], k)
			out = append(out, Access{PID: 9950, Path: f + ".l0ckd", From: f, Opens: 1, Reads: 3, Writes: 3, RB: 150000, WB: 150016, Flags: fRename})
		}
	}
	return out
}

var simDisk = []string{`C:\Program Files\Mozilla Firefox\xul.dll`, `C:\Windows\System32\kernel32.dll`, `C:\Users\Demo\Downloads\setup_tool.exe`, `C:\Program Files (x86)\Steam\steamui.dll`, `C:\Program Files\Common Files\Adobe\ARM\armsvc.exe`,
	`C:\Windows\SysWOW64\ntdll.dll`, `D:\DEV\Garden_Pump\build\firmware.elf`, `\\NAS\Media\Music\Mixtape.flac`}

func (s *Sim) Proc(pid uint32) ProcInfo {
	for _, p := range simProcs {
		if p.pid == pid && !s.dead(pid) {
			if p.path == "" {
				return ProcInfo{Name: p.desc}
			}
			return ProcInfo{Path: p.path, Name: baseName(p.path), Services: p.svc}
		}
	}
	return ProcInfo{}
}

func (s *Sim) dead(pid uint32) bool { s.mu.Lock(); defer s.mu.Unlock(); return s.killed[pid] }

func (s *Sim) File(path string) FileInfo {
	for _, p := range simProcs {
		if strings.EqualFold(p.path, path) {
			return FileInfo{Desc: p.desc, Company: p.company, Signed: p.signed}
		}
	}
	return FileInfo{}
}

func (s *Sim) Drives() []Drive {
	return []Drive{{"C:", "Windows", "fixed", 182e9, 953e9}, {"D:", "Data", "fixed", 1240e9, 2000e9}, {"E:", "Games", "fixed", 41e9, 1000e9}, {"F:", "USB stick", "removable", 22e9, 32e9}}
}

func (s *Sim) InUse(path string) ([]User, error) {
	if strings.Contains(path, "Letters") {
		return []User{{7300, "Microsoft Word"}}, nil
	}
	return nil, nil
}
func (s *Sim) Kill(pid uint32) error { s.mu.Lock(); s.killed[pid] = true; s.mu.Unlock(); return nil }
func (s *Sim) Suspend(pid uint32, on bool) error {
	s.mu.Lock()
	s.stopped[pid] = on
	s.mu.Unlock()
	return nil
}
func (s *Sim) OpenPath(string) error { return nil }
func (s *Sim) CfaMode() int          { s.mu.Lock(); defer s.mu.Unlock(); return s.cfa.Mode }
func (s *Sim) Cfa() CfaState         { s.mu.Lock(); defer s.mu.Unlock(); return s.cfa }
func (s *Sim) CfaSet(what string, on bool, arg string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	l := &s.cfa.Folders
	switch what {
	case "mode":
		s.cfa.Mode = map[bool]int{true: 1}[on]
		return nil
	case "app":
		l = &s.cfa.Apps
	}
	n := []string{}
	for _, x := range *l {
		if !strings.EqualFold(x, arg) {
			n = append(n, x)
		}
	}
	if on {
		n = append(n, arg)
	}
	*l = n
	return nil
}
func (s *Sim) Autostart() bool            { return s.auto }
func (s *Sim) SetAutostart(on bool) error { s.auto = on; return nil }
