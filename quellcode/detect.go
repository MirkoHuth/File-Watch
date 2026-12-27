package main

import (
	"fmt"
	"os"
	"strings"
	"time"
)

// In der ersten halben Stunde lernt File Watch, was auf diesem PC normal ist.
const learnSeconds = 30 * 60

// Windows-Prozesse, die nur aus dem Windows-Ordner laufen dürfen.
var systemNames = map[string]bool{
	"svchost.exe": true, "lsass.exe": true, "csrss.exe": true, "services.exe": true, "winlogon.exe": true, "wininit.exe": true, "smss.exe": true,
	"explorer.exe": true, "spoolsv.exe": true, "taskhostw.exe": true, "runtimebroker.exe": true, "dwm.exe": true, "conhost.exe": true, "sihost.exe": true,
}

// Bordmittel, die Schadsoftware gern für sich arbeiten lässt.
var scriptHosts = map[string]string{
	"powershell.exe": "PowerShell", "pwsh.exe": "PowerShell", "wscript.exe": "Windows Script Host", "cscript.exe": "Windows Script Host", "mshta.exe": "HTML application host",
	"rundll32.exe": "Rundll32", "regsvr32.exe": "Regsvr32", "certutil.exe": "Certutil", "bitsadmin.exe": "Bitsadmin", "cmd.exe": "Command Prompt",
}

func inWindows(p string) bool {
	w := os.Getenv("SystemRoot")
	if w == "" {
		w = `C:\Windows`
	}
	return strings.HasPrefix(strings.ToLower(p), strings.ToLower(w)+`\`)
}

// winOwn: gehört zu Windows und arbeitet nicht im Auftrag eines Skripts.
func winOwn(path string) bool {
	l := strings.ToLower(path)
	if inWindows(path) {
		return scriptHosts[baseName(l)] == "" && !strings.Contains(l, `\temp\`) && !strings.Contains(l, `\tasks\`)
	}
	return strings.Contains(l, `:\programdata\microsoft\windows defender\`) || strings.Contains(l, `:\program files\windows defender\`)
}

func protected(path string) bool { return path == "" || winOwn(path) }

func ownWindows(a *App) bool {
	return a.Key == "#system" || winOwn(a.Path) && a.File.Signed != 2 && a.File.Signed != 3
}

func tempPath(p string) bool {
	p = strings.ToLower(p)
	for _, s := range []string{`\temp\`, `\tmp\`, `\downloads\`, `\$recycle.bin\`, `\users\public\`} {
		if strings.Contains(p, s) {
			return true
		}
	}
	return false
}

type chg struct {
	t    int64
	path string
	ext  string // neue Endung bei Umbenennung
	del  bool
}

type window struct {
	list []chg
	seen map[string]bool
}

func (w *window) add(c chg, span int64) {
	if w.seen == nil {
		w.seen = map[string]bool{}
	}
	i := 0
	for i < len(w.list) && c.t-w.list[i].t > span {
		delete(w.seen, w.list[i].path)
		i++
	}
	w.list = w.list[i:]
	if w.seen[c.path] || len(w.list) > 5000 {
		return
	}
	w.seen[c.path] = true
	w.list = append(w.list, c)
}

type detector struct {
	mass  map[string]*window // Änderungen an Dokumenten
	reads map[string]*window // gelesene persönliche Dateien
	pend  map[string][]func()
}

func (d *detector) init() {
	d.mass, d.reads, d.pend = map[string]*window{}, map[string]*window{}, map[string][]func(){}
}

func (e *Engine) alert(a Alert) {
	now := time.Now().Unix()
	if m := e.st.Apps[a.Key]; m != nil && m.Trusted && a.Sev < 3 && a.Kind != "rule" {
		return
	}
	span := int64(24 * 3600)
	if a.Kind == "rule" {
		span = 600
	}
	for _, o := range e.st.Alerts {
		if o.Dedup == a.Dedup && now-o.Time < span {
			o.Count++
			if now-o.Last > 5 {
				e.alertRev++
			}
			o.Last = now
			return
		}
	}
	e.st.NextID++
	a.ID, a.Time, a.Last, a.Count = e.st.NextID, now, now, 1
	n := a
	e.st.Alerts = append([]*Alert{&n}, e.st.Alerts...)
	if len(e.st.Alerts) > 500 {
		e.st.Alerts = e.st.Alerts[:500]
	}
	e.alertRev++
	mode := e.st.Settings.Notify
	if e.OnAlert != nil && (mode == "alles" || mode == "wichtig" && a.Sev >= 2) {
		c := n
		go e.OnAlert(&c)
	}
}

// later führt f aus, sobald die Signatur des Programms geprüft ist.
func (d *detector) later(a *App, f func()) {
	if a.fileDone {
		f()
	} else if len(d.pend[a.Key]) < 40 {
		d.pend[a.Key] = append(d.pend[a.Key], f)
	}
}

func (d *detector) fileKnown(e *Engine, a *App) {
	l := d.pend[a.Key]
	delete(d.pend, a.Key)
	for _, f := range l {
		f()
	}
}

func (d *detector) newApp(e *Engine, a *App) {
	exe := strings.ToLower(baseName(a.Path))
	if a.Path != "" && systemNames[exe] && !inWindows(a.Path) {
		e.alert(Alert{Sev: 3, Kind: "masquerade", App: a.Name, Key: a.Key, File: a.Path, Dedup: "masq|" + a.Key,
			Title:  exe + " is running from the wrong place",
			Text:   "A program named like a part of Windows is stored at " + a.Path + ". The original is always in the Windows folder. Malware disguises itself this way.",
			Advice: "Pause the program now and run a full scan with Windows Security."})
	}
	if a.Path != "" {
		d.later(a, func() {
			if a.File.Signed == 3 {
				e.alert(Alert{Sev: 3, Kind: "signature", App: a.Name, Key: a.Key, File: a.Path, Dedup: "sig|" + a.Key,
					Title:  a.Name + " has an invalid signature",
					Text:   "The file " + a.Path + " was changed after it was signed, or its certificate is not trusted.",
					Advice: "Download the program again from its publisher and do not run this file until then."})
			}
		})
	}
}

func unsigned(a *App) bool { return a.File.Signed == 2 || a.File.Signed == 3 }

func sigText(a *App) string {
	switch {
	case unsigned(a):
		return "The program has no valid signature, so its origin cannot be verified."
	case a.File.Signed == 0:
		return "The signature could not be checked."
	case a.File.Company != "":
		return "Valid signature, publisher as stated: " + strings.TrimSuffix(a.File.Company, ".") + "."
	}
	return "Valid signature."
}

func (d *detector) access(e *Engine, a *App, r *Row, x *Access, now time.Time) {
	exe := strings.ToLower(baseName(a.Path))
	t := now.Unix()
	win := ownWindows(a)
	ext := extOf(r.Path)

	// Passwörter, Sitzungen, Schlüssel
	if x.reads() && r.Secret == "" && e.st.Settings.Secrets && !win {
		if what, owner := secret(r.Path); what != "" && !has(owner, exe) {
			r.Secret = what
			path := r.Path
			d.later(a, func() {
				sev := 2
				if unsigned(a) {
					sev = 3
				}
				e.alert(Alert{Sev: sev, Kind: "secret", App: a.Name, Key: a.Key, File: path, Dedup: "secret|" + a.Key + "|" + what,
					Title:  a.Name + " read " + what,
					Text:   path + " normally only concerns the program it belongs to. Password stealers copy such files. " + sigText(a),
					Advice: "Normal for virus scanners, backups, browser imports and password managers. Otherwise pause the program and change the affected passwords from another device."})
			})
		}
	}

	pers := isPersonal(r.Place)
	if x.changes() {
		d.change(e, a, r, x, ext, exe, win, t)
		if pers && isDocument(orig(x, r)) && !(r.own && x.Flags&fRename == 0) {
			w := d.mass[a.Key]
			if w == nil {
				w = &window{}
				d.mass[a.Key] = w
			}
			c := chg{t: t, path: strings.ToLower(orig(x, r)), del: x.Flags&fDelete != 0}
			if x.Flags&fRename != 0 && x.From != "" && extOf(x.From) != ext {
				c.ext = ext
			}
			w.add(c, 60)
			d.massCheck(e, a, w)
		}
	}
	if pers && x.reads() && isDocument(r.Path) && !win {
		w := d.reads[a.Key]
		if w == nil {
			w = &window{}
			d.reads[a.Key] = w
		}
		w.add(chg{t: t, path: r.low}, 300)
		if n := len(w.list); n >= 300 && n%50 == 0 {
			d.later(a, func() {
				sev := 1
				if unsigned(a) {
					sev = 2
				}
				e.alert(Alert{Sev: sev, Kind: "massread", App: a.Name, Key: a.Key, File: r.Path, Dedup: "massread|" + a.Key,
					Title:  a.Name + " is reading many personal files",
					Text:   fmt.Sprintf("%d documents, pictures or media files within five minutes, most recently %s. %s", n, r.Path, sigText(a)),
					Advice: "Normal for backups, cloud sync, photo libraries and virus scanners. Otherwise check whether the program also uploads data."})
			})
		}
	}
	if pers && (x.reads() || x.changes()) && !win && a.Path != "" {
		m := e.st.Apps[a.Key]
		if m == nil {
			m = &AppMem{First: t, Name: a.Name, Path: a.Path}
			e.st.Apps[a.Key] = m
		}
		if !m.Personal {
			m.Personal = true
			path, learn := r.Path, e.learning(now) > 0
			d.later(a, func() {
				if unsigned(a) && tempPath(a.Path) && !under(r.low, strings.ToLower(dirName(a.Path))) {
					e.alert(Alert{Sev: 2, Kind: "temp", App: a.Name, Key: a.Key, File: path, Dedup: "temp|" + a.Key,
						Title:  "Unknown program from a temporary folder uses your files",
						Text:   a.Path + " is unsigned and accessed " + path + ".",
						Advice: "It is often an installer or a portable tool. If you did not start it, pause it."})
					return
				}
				if learn || !e.st.Settings.AlertNewApp {
					return
				}
				sev := 0
				if unsigned(a) {
					sev = 1
				}
				e.alert(Alert{Sev: sev, Kind: "new", App: a.Name, Key: a.Key, File: path, Dedup: "new|" + a.Key,
					Title: a.Name + " uses your personal files for the first time", Text: "First file: " + path + ". " + sigText(a),
					Advice: "If you know the program, there is nothing to do."})
			})
		}
	}
	// Laufwerk unter Umgehung des Dateisystems
	if isDrive(r.Path) && !win && (x.Writes > 0 || x.Reads > 0) {
		sev, w := 1, "is reading"
		if x.Writes > 0 {
			sev, w = 2, "is writing to"
		}
		e.alert(Alert{Sev: sev, Kind: "raw", App: a.Name, Key: a.Key, File: r.Path, Dedup: "raw|" + a.Key + w,
			Title:  a.Name + " " + w + " drive " + r.Path + " directly",
			Text:   "It bypasses the file system, so the individual files are not visible here.",
			Advice: "Normal for backup, partitioning and disk tools. Otherwise end the program."})
	}
}

func orig(x *Access, r *Row) string {
	if x.Flags&fRename != 0 && x.From != "" {
		return x.From
	}
	return r.Path
}

func isExe(ext string) bool {
	switch ext {
	case ".exe", ".dll", ".sys", ".scr", ".com", ".msi", ".bat", ".cmd", ".ps1", ".vbs", ".js", ".hta", ".wsf":
		return true
	}
	return false
}

func (d *detector) change(e *Engine, a *App, r *Row, x *Access, ext, exe string, win bool, t int64) {
	made := x.Flags&(fCreate|fRename) != 0 || x.Writes > 0
	switch {
	case strings.HasSuffix(r.low, `\system32\drivers\etc\hosts`):
		e.alert(Alert{Sev: 2, Kind: "hosts", App: a.Name, Key: a.Key, File: r.Path, Dedup: "hosts|" + a.Key,
			Title:  a.Name + " changed the hosts file",
			Text:   "This file decides where web addresses lead, before any name lookup. Malware uses it to redirect or block sites.",
			Advice: "Normal for ad blockers, VPNs and development tools such as Docker. Otherwise open the file in an editor and check the entries."})
	case made && strings.Contains(r.low, `\start menu\programs\startup\`) && !strings.HasSuffix(r.low, "desktop.ini"):
		e.alert(Alert{Sev: 2, Kind: "autostart", App: a.Name, Key: a.Key, File: r.Path, Dedup: "startup|" + r.low,
			Title:  baseName(r.Path) + " will start with Windows",
			Text:   a.Name + " placed it in the startup folder " + dirName(r.Path) + ".",
			Advice: "If you do not want this, delete the entry from the folder."})
	case x.Flags&fCreate != 0 && strings.Contains(r.low, `\system32\tasks\`) && !strings.Contains(r.low, `\tasks\microsoft\`):
		if e.learning(time.Unix(t, 0)) == 0 {
			e.alert(Alert{Sev: 1, Kind: "autostart", App: a.Name, Key: "", File: r.Path, Dedup: "task|" + r.low,
				Title:  "New scheduled task: " + baseName(r.Path),
				Text:   "Windows will run this task on its own. Installers use this for updates, malware to survive a restart.",
				Advice: "You can view and turn off the task in the Windows Task Scheduler."})
		}
	}
	if !isExe(ext) || !(x.Writes > 0 || x.Flags&(fCreate|fRename) != 0) {
		return
	}
	b := strings.TrimSuffix(strings.ToLower(baseName(r.Path)), ext)
	if (ext == ".exe" || ext == ".scr" || ext == ".js" || ext == ".vbs" || ext == ".hta" || ext == ".com" || ext == ".bat") && isPersonal(r.Place) {
		switch extOf(b) {
		case ".pdf", ".doc", ".docx", ".xls", ".xlsx", ".jpg", ".jpeg", ".png", ".txt", ".zip", ".mp4":
			e.alert(Alert{Sev: 2, Kind: "disguise", App: a.Name, Key: a.Key, File: r.Path, Dedup: "disguise|" + r.low,
				Title:  baseName(r.Path) + " only pretends to be a document",
				Text:   "The file is really a program. Windows hides the last ending by default, so it looks like " + b + ". It was saved by " + a.Name + ".",
				Advice: "Do not open it. Delete the file."})
		}
	}
	if win {
		return
	}
	if n, ok := scriptHosts[exe]; ok && (ext == ".exe" || ext == ".dll" || ext == ".scr" || ext == ".sys") && x.Writes > 0 {
		e.alert(Alert{Sev: 1, Kind: "drop", App: a.Name, Key: a.Key, File: r.Path, Dedup: "drop|" + a.Key + "|" + strings.ToLower(dirName(r.Path)),
			Title:  n + " saved a program",
			Text:   r.Path + ". Scripts, including malicious ones, use built-in Windows tools like this to install more software.",
			Advice: "Harmless if you just started a script or an installation yourself."})
		return
	}
	if inWindows(r.Path) && r.Place.Name != "Temporary files" && (ext == ".exe" || ext == ".dll" || ext == ".sys") {
		d.later(a, func() {
			sev := 1
			if unsigned(a) {
				sev = 2
			}
			e.alert(Alert{Sev: sev, Kind: "drop", App: a.Name, Key: a.Key, File: r.Path, Dedup: "sysdrop|" + a.Key,
				Title:  a.Name + " saved a program in the Windows folder",
				Text:   r.Path + ". " + sigText(a),
				Advice: "Normal while installing drivers or large programs. Otherwise check the file with Windows Security."})
		})
	}
}

// massCheck erkennt das Muster von Erpressungssoftware.
func (d *detector) massCheck(e *Engine, a *App, w *window) {
	n := len(w.list)
	limit := max(20, e.st.Settings.MassFiles)
	if n < 20 {
		return
	}
	dirs, exts, del := map[string]bool{}, map[string]int{}, 0
	for _, c := range w.list {
		dirs[dirName(c.path)] = true
		if c.ext != "" && kinds[c.ext] == "" {
			exts[c.ext]++
		}
		if c.del {
			del++
		}
	}
	last := w.list[n-1].path
	for x, k := range exts {
		if k >= 20 {
			e.alert(Alert{Sev: 3, Kind: "ransom", App: a.Name, Key: a.Key, File: last, Dedup: "ransom|" + a.Key,
				Title:  a.Name + " may be encrypting your files",
				Text:   fmt.Sprintf("It gave %d personal files the unknown ending “%s” within one minute, in %d %s. Ransomware works like this.", k, x, len(dirs), map[bool]string{true: "folder", false: "folders"}[len(dirs) == 1]),
				Advice: "Pause the program right away. If you did not start this yourself, disconnect the PC from the network and unplug backup drives."})
			return
		}
	}
	if n < limit || ownWindows(a) && a.Key != strings.ToLower(os.Getenv("SystemRoot"))+`\explorer.exe` {
		return
	}
	d.later(a, func() {
		sev, what := 1, "changed"
		if del*2 > n {
			what = "deleted"
		}
		if !ownWindows(a) && len(dirs) >= 3 {
			sev = 2
			if unsigned(a) {
				sev = 3
			}
		}
		e.alert(Alert{Sev: sev, Kind: "mass", App: a.Name, Key: a.Key, File: last, Dedup: "mass|" + a.Key + what,
			Title:  a.Name + " " + what + " many personal files",
			Text:   fmt.Sprintf("%d existing files in %d folders within one minute, most recently %s. %s", n, len(dirs), last, sigText(a)),
			Advice: "Normal for cloud sync, photo editing in bulk or tidying up. If you did not start this, pause the program."})
	})
}

func (d *detector) cfa(e *Engine, was, is int) {
	if was == 1 && is == 0 {
		e.alert(Alert{Sev: 2, Kind: "cfaoff", App: "Windows Security", Dedup: "cfaoff|" + time.Now().Format("2006-01-02 15"),
			Title: "Folder protection was turned off", Text: "Programs can change files in your protected folders again.",
			Advice: "If this was not you, turn it back on under Protection and check which program was installed last."})
	}
}

func (d *detector) tick(e *Engine, now time.Time) {
	limit := uint64(max(1, e.st.Settings.WriteGB)) * 1e9
	for _, a := range e.apps {
		if a.w5Sum < limit/4 {
			continue
		}
		m := e.st.Apps[a.Key]
		if m == nil {
			continue
		}
		if a.w5Sum > limit && a.w5Sum > 3*m.MaxW5 {
			e.alert(Alert{Sev: 1, Kind: "write", App: a.Name, Key: a.Key, Dedup: "write|" + a.Key,
				Title:  a.Name + " is writing an unusual amount",
				Text:   fmt.Sprintf("%.1f GB in five minutes, previously %.1f GB at most.", float64(a.w5Sum)/1e9, float64(m.MaxW5)/1e9),
				Advice: "Normal for downloads, video editing and backups. Constant heavy writing fills the drive and wears out an SSD."})
		} else if a.w5Sum > m.MaxW5 {
			m.MaxW5 = a.w5Sum
		}
	}
	if now.Unix()%60 == 0 {
		for _, m := range []map[string]*window{d.mass, d.reads} {
			for k, w := range m {
				if n := len(w.list); n == 0 || now.Unix()-w.list[n-1].t > 600 {
					delete(m, k)
				}
			}
		}
	}
}
