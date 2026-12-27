package main

import (
	"encoding/json"
	"fmt"
	"hash/fnv"
	"log"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

// Row: ein Programm und eine Datei.
type Row struct {
	ID       string
	App      string
	Path     string
	low      string
	From     string
	Place    Place
	Flags    uint16
	Opens    uint32
	Reads    uint32
	Writes   uint32
	RB, WB   uint64
	RR, RW   uint64 // im letzten Takt
	First    time.Time
	Last     time.Time
	PID      uint32
	own      bool // vom selben Programm angelegt
	Secret   string
	jr, jw   uint64 // noch nicht im Protokoll
	jops     uint16
	jrd, jwr bool
}

func (r *Row) changed() bool {
	return r.Writes > 0 || r.Flags&(fCreate|fDelete|fRename|fReplace) != 0
}
func (r *Row) read() bool { return r.Reads > 0 || r.Flags&fMapped != 0 }
func (r *Row) idle() bool { return !r.changed() && !r.read() && r.Flags&fDenied == 0 }

type App struct {
	Key, Name, Path string
	Services        []string
	File            FileInfo
	fileDone        bool
	R, W            uint64 // seit Programmstart von File Watch
	RR, RW          uint64
	Spark           []uint64
	PIDs            map[uint32]time.Time
	w5              []uint64 // Schreibmenge der letzten 300 s
	w5Sum           uint64
	unsignedSeen    bool
}

type procEntry struct {
	info ProcInfo
	at   time.Time
}

type blockedRow struct {
	App   string `json:"app"`
	Path  string `json:"path"`
	File  string `json:"file"`
	Count int    `json:"count"`
	Last  int64  `json:"last"`
}

const maxRows = 20000

type Engine struct {
	plat  Platform
	store *Store

	mu       sync.Mutex
	st       *State
	rows     map[string]*Row
	apps     map[string]*App
	procs    map[uint32]procEntry
	places   map[string]Place
	series   [][2]uint64 // Gesamtrate je Sekunde, max. 600
	blocked  []*blockedRow
	drives   []Drive
	ext      map[string]bool
	cfaMode  int
	cfa      CfaState
	cfaAt    time.Time
	alertRev int
	ruleRev  int
	warnings []string
	det      detector
	jour     *journal
	dataLow  string
	exeLow   string
	lost     uint64
	lostNow  bool

	fileQ chan string
	quit  chan struct{}
	once  sync.Once

	OnTick  func([]byte)
	OnAlert func(*Alert)
}

func NewEngine(p Platform, dir string) *Engine {
	exe, _ := os.Executable()
	e := &Engine{plat: p, store: &Store{dir: dir}, rows: map[string]*Row{}, apps: map[string]*App{}, procs: map[uint32]procEntry{}, places: map[string]Place{},
		ext: map[string]bool{}, cfaMode: -1, fileQ: make(chan string, 1024), quit: make(chan struct{}), dataLow: strings.ToLower(dir), exeLow: strings.ToLower(exe)}
	e.st = e.store.Load()
	e.jour = &journal{dir: filepath.Join(dir, "Journal")}
	e.det.init()
	for pid, path := range e.st.Paused { // nur behalten, was noch derselbe Prozess ist
		if !strings.EqualFold(p.Proc(pid).Path, path) {
			delete(e.st.Paused, pid)
		}
	}
	return e
}

func (e *Engine) Start() {
	e.setDrives(e.plat.Drives())
	e.cfaMode = e.plat.CfaMode()
	e.warnings = e.plat.Start(e.onBlocked)
	go e.fileWorker()
	go func() {
		t := time.NewTicker(time.Second)
		defer t.Stop()
		for n := 1; ; n++ {
			select {
			case <-e.quit:
				return
			case <-t.C:
			}
			e.Tick(time.Now())
			if n%60 == 0 {
				e.flushJournal(time.Now())
				e.Save()
			}
			if n%10 == 0 {
				d, m := e.plat.Drives(), e.plat.CfaMode()
				e.mu.Lock()
				e.setDrives(d)
				if m != e.cfaMode {
					e.det.cfa(e, e.cfaMode, m)
					e.cfaMode, e.cfaAt = m, time.Time{}
				}
				e.mu.Unlock()
			}
			if n == 15 || n == 60 || n%3600 == 0 {
				e.logStats()
			}
		}
	}()
}

func (e *Engine) setDrives(d []Drive) {
	e.drives = d
	m := map[string]bool{}
	for _, x := range d {
		if x.Kind != "fixed" {
			m[strings.ToUpper(x.Name)] = true
		}
	}
	if fmt.Sprint(m) != fmt.Sprint(e.ext) {
		e.ext, e.places = m, map[string]Place{}
	}
}

// logStats notiert nur Anzahlen, keine Dateinamen.
func (e *Engine) logStats() {
	ev, lost := e.plat.Stats()
	e.mu.Lock()
	defer e.mu.Unlock()
	c := map[string]int{}
	for _, r := range e.rows {
		c[r.Place.Zone]++
		if r.read() {
			c["read"]++
		}
		if r.changed() {
			c["changed"]++
		}
		if r.Flags&fCreate != 0 {
			c["created"]++
		}
		if r.Flags&fDenied != 0 {
			c["denied"]++
		}
	}
	log.Printf("%d events, %d lost, %d programs, %d files: %v", ev, lost, len(e.apps), len(e.rows), c)
}

func (e *Engine) Stop() {
	e.once.Do(func() {
		close(e.quit)
		e.plat.Stop()
		e.flushJournal(time.Now())
		e.Save()
	})
}

func (e *Engine) Save() {
	e.mu.Lock()
	cut := time.Now().Add(-time.Duration(max(1, e.st.Settings.KeepDays))*24*time.Hour).Unix() / 3600
	for h := range e.st.Hours {
		if h < cut {
			delete(e.st.Hours, h)
		}
	}
	for h, u := range e.st.Places {
		if h < cut {
			delete(e.st.Places, h)
		} else if len(u) > 200 {
			trimUsage(u, 150)
		}
	}
	b, err := json.Marshal(e.st)
	e.mu.Unlock()
	if err == nil {
		if err = e.store.Save(b); err != nil {
			log.Println("State not saved:", err)
		}
	}
}

func trimUsage(u Usage, keep int) {
	type kv struct {
		k string
		n uint64
	}
	var l []kv
	for k, v := range u {
		if k != "Other" {
			l = append(l, kv{k, v[0] + v[1]})
		}
	}
	sort.Slice(l, func(i, j int) bool { return l[i].n > l[j].n })
	rest := u["Other"]
	for _, x := range l[min(keep, len(l)):] {
		rest[0] += u[x.k][0]
		rest[1] += u[x.k][1]
		delete(u, x.k)
	}
	u["Other"] = rest
}

func (e *Engine) fileWorker() {
	for {
		select {
		case <-e.quit:
			return
		case key := <-e.fileQ:
			e.mu.Lock()
			a := e.apps[key]
			path := ""
			if a != nil {
				path = a.Path
			}
			e.mu.Unlock()
			if path == "" {
				continue
			}
			fi := e.plat.File(path)
			e.mu.Lock()
			a.File, a.fileDone = fi, true
			if fi.Desc != "" {
				a.Name = fi.Desc
				if m := e.st.Apps[key]; m != nil {
					m.Name = fi.Desc
				}
			}
			e.det.fileKnown(e, a)
			e.mu.Unlock()
		}
	}
}

func (e *Engine) onBlocked(b BlockedEvent) {
	e.mu.Lock()
	defer e.mu.Unlock()
	fresh := time.Now().Unix()-b.Time < 120
	for _, r := range e.blocked {
		if strings.EqualFold(r.Path, b.App) && strings.EqualFold(r.File, b.Path) {
			r.Count++
			r.Last = max(r.Last, b.Time)
			fresh = false
			return
		}
	}
	e.blocked = append(e.blocked, &blockedRow{App: baseName(b.App), Path: b.App, File: b.Path, Count: 1, Last: b.Time})
	if len(e.blocked) > 500 {
		sort.Slice(e.blocked, func(i, j int) bool { return e.blocked[i].Last > e.blocked[j].Last })
		e.blocked = e.blocked[:400]
	}
	if fresh {
		e.alert(Alert{Sev: 1, Kind: "cfa", App: baseName(b.App), Key: strings.ToLower(b.App), File: b.Path, Dedup: "cfa|" + strings.ToLower(b.App),
			Title: "Windows stopped " + baseName(b.App), Text: "Folder protection blocked a change to " + b.Path + ".",
			Advice: "If you know the program and it needs this folder, allow it under Protection, Blocked."})
	}
}

// ---- Sekundentakt ----

func (e *Engine) app(pid uint32, known string, now time.Time) *App {
	pe, ok := e.procs[pid]
	if !ok || now.Sub(pe.at) > 30*time.Second || known != "" && !strings.EqualFold(known, pe.info.Path) {
		pi := e.plat.Proc(pid)
		if known != "" && !strings.EqualFold(pi.Path, known) {
			pi = ProcInfo{Path: known, Name: baseName(known)}
		}
		if pi.Name != "" || !ok {
			pe.info = pi
		}
		pe.at = now
		e.procs[pid] = pe
	}
	pi := pe.info
	if pi.Name == "" {
		pi.Name = "Ended process"
	}
	key := strings.ToLower(pi.Path)
	if key == "" {
		key = "#" + strings.ToLower(pi.Name)
	}
	a := e.apps[key]
	if a == nil {
		a = &App{Key: key, Name: pi.Name, Path: pi.Path, PIDs: map[uint32]time.Time{}}
		if pi.Path == "" {
			a.fileDone = true
			if pi.Name == "System" {
				a.File.Signed = 1
			}
		} else {
			select {
			case e.fileQ <- key:
			default:
			}
		}
		e.apps[key] = a
		e.det.newApp(e, a)
	}
	a.PIDs[pid] = now
	for _, s := range pi.Services {
		if !has(a.Services, s) {
			a.Services = append(a.Services, s)
		}
	}
	return a
}

func has(l []string, s string) bool {
	for _, x := range l {
		if x == s {
			return true
		}
	}
	return false
}

func (e *Engine) place(p string) Place {
	d := dirName(p)
	if pl, ok := e.places[d]; ok && d != p {
		return pl
	}
	pl := placeOf(p, e.ext)
	if len(e.places) > 20000 {
		e.places = map[string]Place{}
	}
	// Dateien direkt im Laufwerk können je Name verschieden eingeordnet sein
	if strings.Count(p, `\`) > 1 {
		e.places[d] = pl
	}
	return pl
}

func rowID(app, low string) string {
	h := fnv.New64a()
	h.Write([]byte(app))
	h.Write([]byte{0})
	h.Write([]byte(low))
	return fmt.Sprintf("%x", h.Sum64())
}

func (e *Engine) mine(a *Access, low string) bool {
	return a.PID == uint32(os.Getpid()) || under(low, e.dataLow)
}

func (e *Engine) Tick(now time.Time) {
	acc := e.plat.Drain()
	ev, lost := e.plat.Stats()
	_ = ev

	e.mu.Lock()
	e.lostNow = lost > e.lost
	e.lost = lost
	for _, r := range e.rows {
		r.RR, r.RW = 0, 0
	}
	for _, a := range e.apps {
		a.RR, a.RW = 0, 0
	}
	var totR, totW uint64
	hour := now.Unix() / 3600
	hu, hp := e.st.Hours[hour], e.st.Places[hour]
	if hu == nil {
		hu = Usage{}
		e.st.Hours[hour] = hu
	}
	if hp == nil {
		hp = Usage{}
		e.st.Places[hour] = hp
	}
	var pause []pauseReq
	for i := range acc {
		x := &acc[i]
		if x.Path == "" || x.PID == 0 || x.PID == 0xffffffff || metaFile(x.Path) {
			continue
		}
		low := strings.ToLower(x.Path)
		if e.mine(x, low) {
			continue
		}
		a := e.app(x.PID, x.Proc, now)
		id := rowID(a.Key, low)
		r := e.rows[id]
		if r == nil {
			if len(e.rows) >= maxRows && x.Opens > 0 && !x.changes() && !x.reads() {
				continue
			}
			r = &Row{ID: id, App: a.Key, Path: x.Path, low: low, First: now, Place: e.place(x.Path), own: x.Flags&fCreate != 0}
			e.rows[id] = r
		}
		r.Last, r.PID = now, x.PID
		if x.Flags&fCreate != 0 && r.Flags&fDelete != 0 {
			r.Flags &^= fDelete // nach dem Löschen neu angelegt
		}
		r.Flags |= x.Flags
		if x.From != "" {
			r.From = x.From
		}
		r.Opens += x.Opens
		r.Reads += x.Reads
		r.Writes += x.Writes
		r.RB += x.RB
		r.WB += x.WB
		r.RR += x.RB
		r.RW += x.WB
		r.jr += x.RB
		r.jw += x.WB
		r.jops |= x.Flags
		r.jrd = r.jrd || x.reads()
		r.jwr = r.jwr || x.Writes > 0
		if x.RB+x.WB > 0 {
			totR += x.RB
			totW += x.WB
			a.R += x.RB
			a.W += x.WB
			a.RR += x.RB
			a.RW += x.WB
			v := hu[a.Key]
			hu[a.Key] = [2]uint64{v[0] + x.RB, v[1] + x.WB}
			v = hp[r.Place.Name]
			hp[r.Place.Name] = [2]uint64{v[0] + x.RB, v[1] + x.WB}
			if e.st.Apps[a.Key] == nil {
				e.st.Apps[a.Key] = &AppMem{First: now.Unix(), Name: a.Name, Path: a.Path}
			}
		}
		e.det.access(e, a, r, x, now)
		pause = append(pause, e.checkRules(a, r, x, now)...)
	}
	e.prune(now)
	e.series = append(e.series, [2]uint64{totR, totW})
	if len(e.series) > 600 {
		e.series = e.series[len(e.series)-600:]
	}
	for _, a := range e.apps {
		a.Spark = append(a.Spark, a.RR+a.RW)
		if len(a.Spark) > 60 {
			a.Spark = a.Spark[1:]
		}
		a.w5 = append(a.w5, a.RW)
		a.w5Sum += a.RW
		if len(a.w5) > 300 {
			a.w5Sum -= a.w5[0]
			a.w5 = a.w5[1:]
		}
	}
	e.det.tick(e, now)
	e.expireRules(now)
	var msg []byte
	if e.OnTick != nil {
		msg, _ = json.Marshal(e.snapshot(now, totR, totW))
	}
	e.mu.Unlock()
	for _, p := range pause {
		e.autoPause(p)
	}
	if msg != nil {
		e.OnTick(msg)
	}
}

func (e *Engine) prune(now time.Time) {
	if now.Unix()%5 != 0 && len(e.rows) <= maxRows {
		return
	}
	keep := time.Duration(max(1, e.st.Settings.ListMin)) * time.Minute
	for id, r := range e.rows {
		if now.Sub(r.Last) > keep || r.idle() && now.Sub(r.Last) > time.Minute {
			if r.pending() {
				e.jour.add(e.line(r, now))
			}
			delete(e.rows, id)
		}
	}
	if over := len(e.rows) - maxRows*9/10; over > maxRows/10 {
		l := make([]*Row, 0, len(e.rows))
		for _, r := range e.rows {
			l = append(l, r)
		}
		sort.Slice(l, func(i, j int) bool { return l[i].Last.Before(l[j].Last) })
		for _, r := range l[:over] {
			if r.pending() {
				e.jour.add(e.line(r, now))
			}
			delete(e.rows, r.ID)
		}
	}
	if now.Unix()%30 == 0 {
		for pid, p := range e.procs {
			if now.Sub(p.at) > 10*time.Minute {
				delete(e.procs, pid)
			}
		}
		for _, a := range e.apps {
			for pid, t := range a.PIDs {
				if _, stop := e.st.Paused[pid]; !stop && now.Sub(t) > 5*time.Minute {
					delete(a.PIDs, pid)
				}
			}
		}
	}
}

type linkOut struct {
	A   string `json:"a"`
	Z   string `json:"z"`
	P   string `json:"p"`
	RD  uint64 `json:"rd"`
	RU  uint64 `json:"ru"`
	N   int    `json:"n"`
	Chg int    `json:"c"`
	Bad bool   `json:"bad,omitempty"`
	F   string `json:"f"`
	t   time.Time
}

type aOut struct {
	Key     string   `json:"key"`
	Name    string   `json:"name"`
	Path    string   `json:"path"`
	Exe     string   `json:"exe"`
	Company string   `json:"company,omitempty"`
	Signed  int      `json:"signed"`
	Svc     []string `json:"svc,omitempty"`
	Dn      uint64   `json:"dn"`
	Up      uint64   `json:"up"`
	RD      uint64   `json:"rd"`
	RU      uint64   `json:"ru"`
	Spark   []uint64 `json:"spark"`
	PIDs    []uint32 `json:"pids"`
	First   int64    `json:"first"`
	Trusted bool     `json:"trusted,omitempty"`
	Paused  bool     `json:"paused,omitempty"`
	Sys     bool     `json:"sys,omitempty"`
	Icon    bool     `json:"icon,omitempty"`
	N       int      `json:"n"`  // Dateien
	Chg     int      `json:"c"`  // davon geändert
	Pers    int      `json:"pn"` // davon persönlich
}

func isPersonal(p Place) bool { return p.Zone == "personal" || p.Zone == "ext" }

func (e *Engine) snapshot(now time.Time, d, u uint64) map[string]any {
	type cnt struct{ n, c, p int }
	cn := map[string]*cnt{}
	links := map[string]*linkOut{}
	quiet := e.st.Settings.Quiet
	total, live := 0, 0
	for _, r := range e.rows {
		if r.idle() {
			continue
		}
		total++
		c := cn[r.App]
		if c == nil {
			c = &cnt{}
			cn[r.App] = c
		}
		c.n++
		if r.changed() {
			c.c++
		}
		if isPersonal(r.Place) {
			c.p++
		}
		if now.Sub(r.Last) > 45*time.Second {
			continue
		}
		live++
		if quiet && r.Place.Zone == "system" && (inWindows(r.App) || r.App == "#system") {
			continue
		}
		k := r.App + "\n" + r.Place.Name
		l := links[k]
		if l == nil {
			l = &linkOut{A: r.App, Z: r.Place.Zone, P: r.Place.Name}
			links[k] = l
		}
		l.RD += r.RR
		l.RU += r.RW
		l.N++
		if r.changed() {
			l.Chg++
		}
		l.Bad = l.Bad || r.Secret != ""
		if r.Last.After(l.t) || r.Last.Equal(l.t) && r.RR+r.RW > 0 {
			l.t, l.F = r.Last, baseName(r.Path)
		}
	}
	ls := make([]*linkOut, 0, len(links))
	for _, l := range links {
		ls = append(ls, l)
	}
	sort.Slice(ls, func(i, j int) bool { return ls[i].A+ls[i].P < ls[j].A+ls[j].P })
	as := make([]aOut, 0, len(e.apps))
	for _, a := range e.apps {
		o := aOut{Key: a.Key, Name: a.Name, Path: a.Path, Exe: baseName(a.Path), Company: a.File.Company, Signed: a.File.Signed, Svc: a.Services, Dn: a.R, Up: a.W, RD: a.RR, RU: a.RW,
			Spark: a.Spark, PIDs: []uint32{}, Icon: a.File.Icon != "", Sys: protected(a.Path)}
		if a.Path == "" {
			o.Exe = a.Name
		}
		for p := range a.PIDs {
			o.PIDs = append(o.PIDs, p)
			if _, ok := e.st.Paused[p]; ok {
				o.Paused = true
			}
		}
		sort.Slice(o.PIDs, func(i, j int) bool { return o.PIDs[i] < o.PIDs[j] })
		if m := e.st.Apps[a.Key]; m != nil {
			o.First, o.Trusted = m.First, m.Trusted
		}
		if c := cn[a.Key]; c != nil {
			o.N, o.Chg, o.Pers = c.n, c.c, c.p
		}
		as = append(as, o)
	}
	sort.Slice(as, func(i, j int) bool { return as[i].Key < as[j].Key })
	unread, worst := 0, -1
	for _, a := range e.st.Alerts {
		if !a.Read {
			unread++
			worst = max(worst, a.Sev)
		}
	}
	return map[string]any{"t": now.Unix(), "dn": d, "up": u, "links": ls, "apps": as, "unread": unread, "worst": worst, "alertRev": e.alertRev, "ruleRev": e.ruleRev,
		"cfa": e.cfaMode, "files": total, "live": live, "lost": e.lostNow, "learn": e.learning(now)}
}

func (e *Engine) learning(now time.Time) int64 {
	return max(0, e.st.Born+learnSeconds-now.Unix())
}
