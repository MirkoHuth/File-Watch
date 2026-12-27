//go:build windows

package main

import (
	"encoding/binary"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"log"
	"os"
	"strings"
	"sync"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

var (
	errNeedAdmin   = fmt.Errorf("File Watch needs administrator rights for this. Right-click it and choose Run as administrator")
	createNoWindow = uint32(0x08000000)
	ntdll          = windows.NewLazySystemDLL("ntdll.dll")
	pQuerySystem   = ntdll.NewProc("NtQuerySystemInformation")
	pSuspend       = ntdll.NewProc("NtSuspendProcess")
	pResume        = ntdll.NewProc("NtResumeProcess")
	rstrt          = windows.NewLazySystemDLL("rstrtmgr.dll")
	pRmStart       = rstrt.NewProc("RmStartSession")
	pRmRegister    = rstrt.NewProc("RmRegisterResources")
	pRmList        = rstrt.NewProc("RmGetList")
	pRmEnd         = rstrt.NewProc("RmEndSession")
	wevtapi        = windows.NewLazySystemDLL("wevtapi.dll")
	pEvtSubscribe  = wevtapi.NewProc("EvtSubscribe")
	pEvtNext       = wevtapi.NewProc("EvtNext")
	pEvtRender     = wevtapi.NewProc("EvtRender")
	pEvtClose      = wevtapi.NewProc("EvtClose")
)

type liveProc struct {
	path string
	end  time.Time
}

type winPlatform struct {
	admin bool
	etw   *etwSession
	tr    *tracker
	quit  chan struct{}

	mu     sync.Mutex
	svcs   map[uint32][]string
	svcAt  time.Time
	drives map[string]string // \Device\HarddiskVolume3 → C:
	procs  map[uint32]liveProc
	paths  map[string]string // Kernel-Pfad → Anzeige
}

func newWinPlatform() *winPlatform {
	return &winPlatform{admin: windows.GetCurrentProcessToken().IsElevated(), tr: newTracker(), quit: make(chan struct{}), procs: map[uint32]liveProc{}, paths: map[string]string{}}
}

func (w *winPlatform) Info() map[string]any {
	host, _ := windows.ComputerName()
	home, _ := os.UserHomeDir()
	return map[string]any{"admin": w.admin, "traffic": w.etw != nil, "demo": false, "host": host, "home": home}
}

func (w *winPlatform) Start(blocked func(BlockedEvent)) []string {
	var warn []string
	w.mapDrives()
	if !w.admin {
		return append(warn, "Without administrator rights, Windows does not report file access. Close File Watch, right-click it and choose Run as administrator.")
	}
	enablePrivilege("SeDebugPrivilege")
	s, err := startETW(w)
	if err != nil {
		warn = append(warn, "File access cannot be recorded: "+err.Error())
	} else {
		w.etw = s
		go w.resolver()
	}
	go w.readBlocked(blocked)
	go func() {
		for {
			select {
			case <-w.quit:
				return
			case <-time.After(20 * time.Second):
				w.mapDrives()
			}
		}
	}()
	return warn
}

func (w *winPlatform) Stop() {
	close(w.quit)
	if w.etw != nil {
		w.etw.stop()
	}
}

func (w *winPlatform) Stats() (uint64, uint64) {
	w.tr.mu.Lock()
	n := w.tr.events
	w.tr.mu.Unlock()
	if w.etw == nil {
		return n, 0
	}
	return n, w.etw.lost()
}

// ---- Laufwerke ----

func (w *winPlatform) mapDrives() {
	m := map[string]string{}
	for c := 'A'; c <= 'Z'; c++ {
		d, _ := windows.UTF16PtrFromString(string(c) + ":")
		var b [512]uint16
		if n, _ := windows.QueryDosDevice(d, &b[0], 512); n > 0 {
			if dev := windows.UTF16ToString(b[:]); strings.HasPrefix(dev, `\Device\HarddiskVolume`) || strings.HasPrefix(dev, `\Device\CdRom`) {
				m[dev] = string(c) + ":"
			}
		}
	}
	w.mu.Lock()
	if fmt.Sprint(m) != fmt.Sprint(w.drives) {
		w.drives, w.paths = m, map[string]string{}
	}
	w.mu.Unlock()
}

func (w *winPlatform) dos(p string) string {
	if p == "" {
		return ""
	}
	if r, ok := w.paths[p]; ok {
		return r
	}
	r := dosPath(p, w.drives)
	if len(w.paths) > 50000 {
		w.paths = map[string]string{}
	}
	w.paths[p] = r
	return r
}

func (w *winPlatform) Drives() []Drive {
	var out []Drive
	mask, _ := windows.GetLogicalDrives()
	for i := 0; i < 26; i++ {
		if mask&(1<<i) == 0 {
			continue
		}
		n := string(rune('A'+i)) + ":"
		root, _ := windows.UTF16PtrFromString(n + `\`)
		d := Drive{Name: n}
		switch windows.GetDriveType(root) {
		case windows.DRIVE_REMOVABLE:
			d.Kind = "removable"
		case windows.DRIVE_REMOTE:
			d.Kind = "network"
			out = append(out, d) // keine Abfrage: getrennte Netzlaufwerke würden hängen
			continue
		case windows.DRIVE_CDROM:
			d.Kind = "cd"
			out = append(out, d)
			continue
		case windows.DRIVE_FIXED, windows.DRIVE_RAMDISK:
			d.Kind = "fixed"
		default:
			continue
		}
		var name [261]uint16
		if windows.GetVolumeInformation(root, &name[0], 261, nil, nil, nil, nil, 0) != nil {
			if d.Kind == "removable" {
				continue // leerer Kartenleser
			}
		}
		d.Label = windows.UTF16ToString(name[:])
		_ = windows.GetDiskFreeSpaceEx(root, nil, &d.Total, &d.Free)
		out = append(out, d)
	}
	return out
}

// ---- Zugriffe ----

func (w *winPlatform) procStart(pid uint32, img string) {
	w.mu.Lock()
	w.procs[pid] = liveProc{path: dosPath(img, w.drives)}
	w.mu.Unlock()
}

func (w *winPlatform) procStop(pid uint32) {
	w.mu.Lock()
	if p, ok := w.procs[pid]; ok {
		p.end = time.Now()
		w.procs[pid] = p
	}
	w.mu.Unlock()
}

func (w *winPlatform) Drain() []Access {
	m := w.tr.drain()
	out := make([]Access, 0, len(m))
	w.mu.Lock()
	defer w.mu.Unlock()
	for _, a := range m {
		x := *a
		if x.Path = w.dos(x.Path); x.Path == "" {
			continue
		}
		x.From = w.dos(x.From)
		x.Proc = w.procs[x.PID].path
		out = append(out, x)
	}
	for pid, p := range w.procs {
		if !p.end.IsZero() && time.Since(p.end) > 20*time.Second {
			delete(w.procs, pid)
		}
	}
	return out
}

// resolver benennt Dateien, die schon vor dem Start offen waren. Windows
// meldet für sie nur eine Kernel-Adresse, die Handle-Liste kennt den Rest.
func (w *winPlatform) resolver() {
	for n := 0; ; n++ {
		wait := 3 * time.Second
		if n > 20 {
			wait = time.Minute
		}
		select {
		case <-w.quit:
			return
		case <-time.After(wait):
		}
		w.tr.mu.Lock()
		want := w.tr.unknown
		w.tr.unknown = map[uint64]uint32{}
		w.tr.mu.Unlock()
		if len(want) == 0 {
			continue
		}
		hs, err := fileHandles(want)
		if err != nil {
			log.Println("Open files cannot be listed:", err)
			return
		}
		got := 0
		for obj, h := range hs {
			res := make(chan string, 1)
			go func() { res <- handlePath(h.pid, h.handle) }()
			select {
			case p := <-res:
				if p != "" {
					got++
				}
				w.tr.named(obj, p)
			case <-time.After(1500 * time.Millisecond):
				// Manche Pipes antworten nie. Dann lieber ganz aufhören.
				log.Println("Naming of open files stopped after a handle did not respond")
				return
			}
		}
		if n < 3 {
			log.Printf("Files that were already open: %d asked, %d found, %d named", len(want), len(hs), got)
		}
	}
}

type handleRef struct{ pid, handle uintptr }

func fileHandles(want map[uint64]uint32) (map[uint64]handleRef, error) {
	size := uint32(16 << 20)
	var buf []byte
	for {
		buf = make([]byte, size)
		var need uint32
		r, _, _ := pQuerySystem.Call(64, uintptr(unsafe.Pointer(&buf[0])), uintptr(size), uintptr(unsafe.Pointer(&need)))
		if r == 0 {
			break
		}
		if uint32(r) != 0xC0000004 || size > 512<<20 {
			return nil, fmt.Errorf("status 0x%x", uint32(r))
		}
		size = max(size*2, need+1<<20)
	}
	n := int(binary.LittleEndian.Uint64(buf))
	out := map[uint64]handleRef{}
	for i := 0; i < n && 16+(i+1)*40 <= len(buf); i++ {
		e := buf[16+i*40:]
		obj := binary.LittleEndian.Uint64(e)
		if _, ok := want[obj]; ok && obj != 0 {
			out[obj] = handleRef{uintptr(binary.LittleEndian.Uint64(e[8:])), uintptr(binary.LittleEndian.Uint64(e[16:]))}
		}
	}
	return out, nil
}

func handlePath(pid, handle uintptr) string {
	p, err := windows.OpenProcess(windows.PROCESS_DUP_HANDLE, false, uint32(pid))
	if err != nil {
		return ""
	}
	defer windows.CloseHandle(p)
	var h windows.Handle
	if windows.DuplicateHandle(p, windows.Handle(handle), windows.CurrentProcess(), &h, 0, false, windows.DUPLICATE_SAME_ACCESS) != nil {
		return ""
	}
	defer windows.CloseHandle(h)
	if t, _ := windows.GetFileType(h); t != windows.FILE_TYPE_DISK {
		return ""
	}
	b := make([]uint16, 4096)
	n, err := windows.GetFinalPathNameByHandle(h, &b[0], uint32(len(b)), 2 /* VOLUME_NAME_NT */)
	if err != nil || n == 0 || int(n) >= len(b) {
		return ""
	}
	return windows.UTF16ToString(b[:n])
}

// ---- Prozesse ----

func (w *winPlatform) Suspend(pid uint32, on bool) error {
	h, err := windows.OpenProcess(windows.PROCESS_SUSPEND_RESUME, false, pid)
	if err != nil {
		return fmt.Errorf("Windows does not allow access to this process (%v)", err)
	}
	defer windows.CloseHandle(h)
	f := pResume
	if on {
		f = pSuspend
	}
	if r, _, _ := f.Call(uintptr(h)); r != 0 {
		return fmt.Errorf("Windows refused the request (0x%x)", uint32(r))
	}
	return nil
}

// InUse fragt den Neustart-Manager, wer eine Datei gerade offen hält.
func (w *winPlatform) InUse(path string) ([]User, error) {
	if _, err := os.Stat(path); err != nil {
		return nil, fmt.Errorf("The file no longer exists")
	}
	var ses uint32
	var key [33]uint16
	if r, _, _ := pRmStart.Call(uintptr(unsafe.Pointer(&ses)), 0, uintptr(unsafe.Pointer(&key[0]))); r != 0 {
		return nil, fmt.Errorf("Windows cannot answer right now (%d)", r)
	}
	defer pRmEnd.Call(uintptr(ses))
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return nil, err
	}
	files := [1]*uint16{p}
	if r, _, _ := pRmRegister.Call(uintptr(ses), 1, uintptr(unsafe.Pointer(&files[0])), 0, 0, 0, 0); r != 0 {
		return nil, fmt.Errorf("Windows cannot check this file (%d)", r)
	}
	var out []User
	n := uint32(16)
	for try := 0; try < 4; try++ {
		buf := make([]rmProcess, n)
		var need, why uint32
		got := n
		r, _, _ := pRmList.Call(uintptr(ses), uintptr(unsafe.Pointer(&need)), uintptr(unsafe.Pointer(&got)), uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&why)))
		if r == uintptr(windows.ERROR_MORE_DATA) {
			n = need + 8
			continue
		}
		if r != 0 {
			return nil, fmt.Errorf("Windows cannot check this file (%d)", r)
		}
		for _, x := range buf[:min(int(got), len(buf))] {
			name := windows.UTF16ToString(x.App[:])
			if pi := w.Proc(x.PID); pi.Name != "" {
				if d, _ := versionInfo(pi.Path); d != "" {
					name = d
				} else if name == "" {
					name = pi.Name
				}
			}
			out = append(out, User{x.PID, name})
		}
		break
	}
	return out, nil
}

type rmProcess struct { // RM_PROCESS_INFO, 668 Byte
	PID              uint32
	StartLo, StartHi uint32
	App              [256]uint16
	Service          [64]uint16
	Type             uint32
	Status           uint32
	Session          uint32
	Restartable      int32
}

// ---- Überwachter Ordnerzugriff (Windows Defender) ----

const cfaKey = `Windows Defender\Windows Defender Exploit Guard\Controlled Folder Access`

func (w *winPlatform) CfaMode() int {
	for _, base := range []string{`SOFTWARE\Policies\Microsoft\`, `SOFTWARE\Microsoft\`} {
		k, err := registry.OpenKey(registry.LOCAL_MACHINE, base+cfaKey, registry.QUERY_VALUE)
		if err != nil {
			continue
		}
		v, _, err := k.GetIntegerValue("EnableControlledFolderAccess")
		_ = k.Close()
		if err == nil {
			return int(v)
		}
	}
	return 0
}

// powershell führt einen festen Befehl aus. Eingaben gehen nur über eine
// Umgebungsvariable hinein und werden nie Teil des Befehls.
func powershell(cmd, arg string) (string, error) {
	c := hidden(`WindowsPowerShell\v1.0\powershell.exe`, "-NoProfile", "-NonInteractive", "-Command",
		"$ErrorActionPreference='Stop'; [Console]::OutputEncoding=[Text.Encoding]::UTF8; try { "+cmd+" } catch { Write-Output ('ERR:'+$_.Exception.Message); exit 1 }")
	c.Env = append(os.Environ(), "FILEWATCH_ARG="+arg)
	b, err := c.Output()
	s := strings.TrimSpace(strings.TrimPrefix(string(b), "\ufeff"))
	if i := strings.Index(s, "ERR:"); i >= 0 {
		return "", fmt.Errorf("%s", strings.TrimSpace(s[i+4:]))
	}
	return s, err
}

func (w *winPlatform) Cfa() CfaState {
	st := CfaState{Folders: []string{}, Apps: []string{}}
	s, err := powershell(`$p=Get-MpPreference; $s=Get-MpComputerStatus; ConvertTo-Json -Compress @{mode=[int]$p.EnableControlledFolderAccess; folders=@($p.ControlledFolderAccessProtectedFolders | Where-Object {$_}); apps=@($p.ControlledFolderAccessAllowedApplications | Where-Object {$_}); active=[bool]$s.RealTimeProtectionEnabled}`, "")
	if err == nil {
		err = json.Unmarshal([]byte(s), &st)
	}
	if err != nil {
		st.Why = "Windows Defender does not answer: " + err.Error()
		return st
	}
	st.OK = true
	if !st.Active {
		st.Why = "Real-time protection of Windows Defender is off, or another virus scanner has taken over. Folder protection has no effect until Defender is active."
	}
	return st
}

func (w *winPlatform) CfaSet(what string, on bool, arg string) error {
	if !w.admin {
		return errNeedAdmin
	}
	verb := map[bool]string{true: "Add", false: "Remove"}[on]
	cmd := ""
	switch what {
	case "mode":
		cmd = "Set-MpPreference -EnableControlledFolderAccess " + map[bool]string{true: "Enabled", false: "Disabled"}[on]
	case "folder":
		cmd = verb + "-MpPreference -ControlledFolderAccessProtectedFolders $env:FILEWATCH_ARG"
	case "app":
		cmd = verb + "-MpPreference -ControlledFolderAccessAllowedApplications $env:FILEWATCH_ARG"
	default:
		return fmt.Errorf("Unknown setting")
	}
	if on && what != "mode" {
		fi, err := os.Stat(arg)
		if err != nil || fi.IsDir() != (what == "folder") {
			return fmt.Errorf("This path does not exist: %s", arg)
		}
	}
	if _, err := powershell(cmd, arg); err != nil {
		return fmt.Errorf("Windows Defender did not accept the change: %v", err)
	}
	return nil
}

func parseBlocked(x string) (BlockedEvent, bool) {
	var ev struct {
		System struct {
			TimeCreated struct {
				SystemTime string `xml:"SystemTime,attr"`
			}
		}
		EventData struct {
			Data []struct {
				Name string `xml:"Name,attr"`
				V    string `xml:",chardata"`
			}
		}
	}
	if xml.Unmarshal([]byte(x), &ev) != nil {
		return BlockedEvent{}, false
	}
	b := BlockedEvent{Time: time.Now().Unix()}
	if t, err := time.Parse(time.RFC3339Nano, ev.System.TimeCreated.SystemTime); err == nil {
		b.Time = t.Unix()
	}
	for _, d := range ev.EventData.Data {
		switch d.Name {
		case "Path":
			b.Path = d.V
		case "Process Name":
			b.App = d.V
		}
	}
	return b, b.App != "" && b.Path != ""
}

// readBlocked liest, was der Ordnerschutz in den letzten sieben Tagen
// abgewiesen hat, und danach laufend neue Einträge.
func (w *winPlatform) readBlocked(blocked func(BlockedEvent)) {
	sig, err := windows.CreateEvent(nil, 1, 1, nil)
	if err != nil {
		return
	}
	ch, _ := windows.UTF16PtrFromString("Microsoft-Windows-Windows Defender/Operational")
	q, _ := windows.UTF16PtrFromString("*[System[(EventID=1123 or EventID=1127) and TimeCreated[timediff(@SystemTime) <= 604800000]]]")
	sub, _, _ := pEvtSubscribe.Call(0, uintptr(sig), uintptr(unsafe.Pointer(ch)), uintptr(unsafe.Pointer(q)), 0, 0, 0, 2)
	if sub == 0 {
		return
	}
	defer pEvtClose.Call(sub)
	buf := make([]uint16, 1<<15)
	for {
		select {
		case <-w.quit:
			return
		default:
		}
		_, _ = windows.WaitForSingleObject(sig, 1000)
		for {
			var hs [16]uintptr
			var n uint32
			if r, _, _ := pEvtNext.Call(sub, 16, uintptr(unsafe.Pointer(&hs[0])), 0, 0, uintptr(unsafe.Pointer(&n))); r == 0 || n == 0 {
				break
			}
			for _, h := range hs[:n] {
				var used, props uint32
				if r, _, _ := pEvtRender.Call(0, h, 1, uintptr(len(buf)*2), uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&used)), uintptr(unsafe.Pointer(&props))); r != 0 {
					if b, ok := parseBlocked(windows.UTF16ToString(buf[:used/2])); ok {
						w.mu.Lock()
						b.App, b.Path = w.dos(b.App), w.dos(b.Path)
						w.mu.Unlock()
						blocked(b)
					}
				}
				pEvtClose.Call(h)
			}
		}
		_ = windows.ResetEvent(sig)
	}
}
