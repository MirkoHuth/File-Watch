package main

import (
	"encoding/csv"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

const appVersion = "1.0.0"

// Call ist die einzige Schnittstelle der Oberfläche zum Kern.
func (e *Engine) Call(method string, raw json.RawMessage) (any, error) {
	var p struct {
		Key   string   `json:"key"`
		ID    int64    `json:"id"`
		On    bool     `json:"on"`
		PID   uint32   `json:"pid"`
		Hours int      `json:"hours"`
		Kind  string   `json:"kind"`
		Path  string   `json:"path"`
		Q     string   `json:"q"`
		Op    string   `json:"op"`
		What  string   `json:"what"`
		Rule  Rule     `json:"rule"`
		Keys  []string `json:"keys"`
		Filter
	}
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &p); err != nil {
			return nil, err
		}
	}
	switch method {
	case "init":
		info := e.plat.Info()
		e.mu.Lock()
		defer e.mu.Unlock()
		info["version"] = appVersion
		info["warnings"] = e.warnings
		info["settings"] = e.st.Settings
		info["series"] = e.series
		info["born"] = e.st.Born
		info["dataDir"] = e.store.dir
		return info, nil

	case "alerts":
		e.mu.Lock()
		defer e.mu.Unlock()
		out := make([]Alert, 0, len(e.st.Alerts))
		for _, a := range e.st.Alerts {
			out = append(out, *a)
		}
		return out, nil
	case "alerts.read":
		e.mu.Lock()
		defer e.mu.Unlock()
		for _, a := range e.st.Alerts {
			if p.ID == 0 || a.ID == p.ID {
				a.Read = true
			}
		}
		e.alertRev++
		return true, nil
	case "alerts.clear":
		e.mu.Lock()
		defer e.mu.Unlock()
		e.st.Alerts = nil
		e.alertRev++
		return true, nil
	case "app.trust":
		e.mu.Lock()
		defer e.mu.Unlock()
		m := e.st.Apps[p.Key]
		if m == nil {
			m = &AppMem{First: time.Now().Unix()}
			if a := e.apps[p.Key]; a != nil {
				m.Name, m.Path = a.Name, a.Path
			}
			e.st.Apps[p.Key] = m
		}
		m.Trusted = p.On
		return true, nil
	case "app.pause":
		return true, e.pauseApp(p.Key, p.On)

	case "icons":
		e.mu.Lock()
		defer e.mu.Unlock()
		out := map[string]string{}
		for _, k := range p.Keys {
			if a := e.apps[k]; a != nil && a.File.Icon != "" {
				out[k] = a.File.Icon
			}
		}
		return out, nil

	case "files":
		return e.files(p.Filter), nil
	case "file":
		return e.file(p.Path), nil
	case "file.users":
		u, err := e.plat.InUse(p.Path)
		if u == nil {
			u = []User{}
		}
		return u, err
	case "folders":
		return e.folders(), nil
	case "usage":
		return e.usage(p.Hours), nil
	case "log":
		e.flushJournal(time.Now())
		l, more := e.jour.search(p.Q, p.Op, 300)
		if l == nil {
			l = []jline{}
		}
		return map[string]any{"rows": l, "more": more, "size": e.jour.size()}, nil

	case "rules":
		e.mu.Lock()
		defer e.mu.Unlock()
		out := make([]Rule, 0, len(e.st.Rules))
		for _, r := range e.st.Rules {
			out = append(out, *r)
		}
		return out, nil
	case "rule.preview":
		if err := p.Rule.check(); err != nil {
			return map[string]any{"error": err.Error()}, nil
		}
		return map[string]any{"hints": p.Rule.hints()}, nil
	case "rule.add":
		r := p.Rule
		if err := r.check(); err != nil {
			return nil, err
		}
		e.mu.Lock()
		e.st.NextID++
		r.ID, r.On, r.Hits, r.Last = e.st.NextID, true, 0, 0
		if r.Minutes > 0 {
			r.Expires = time.Now().Unix() + int64(r.Minutes)*60
		}
		e.st.Rules = append(e.st.Rules, &r)
		e.ruleRev++
		e.mu.Unlock()
		e.Save()
		return r.ID, nil
	case "rule.delete", "rule.toggle":
		e.mu.Lock()
		l := []*Rule{}
		for _, r := range e.st.Rules {
			if r.ID == p.ID {
				if method == "rule.delete" {
					continue
				}
				r.On = p.On
			}
			l = append(l, r)
		}
		e.st.Rules = l
		e.ruleRev++
		e.mu.Unlock()
		e.Save()
		return true, nil

	case "cfa":
		e.mu.Lock()
		c, old := e.cfa, time.Since(e.cfaAt) > 2*time.Minute
		e.mu.Unlock()
		if old || p.On {
			c = e.plat.Cfa()
			e.mu.Lock()
			e.cfa, e.cfaAt = c, time.Now()
			if c.OK {
				e.cfaMode = c.Mode
			}
			e.mu.Unlock()
		}
		e.mu.Lock()
		defer e.mu.Unlock()
		b := make([]blockedRow, 0, len(e.blocked))
		for _, x := range e.blocked {
			b = append(b, *x)
		}
		sort.Slice(b, func(i, j int) bool { return b[i].Last > b[j].Last })
		return map[string]any{"cfa": c, "blocked": b}, nil
	case "cfa.set":
		arg := cleanPath(p.Path)
		if p.What != "mode" && !(len(arg) > 3 && arg[1] == ':' || strings.HasPrefix(arg, `\\`)) {
			return nil, fmt.Errorf(`Enter the full path, for example D:\Photos`)
		}
		if p.What == "app" && p.On && !strings.EqualFold(filepath.Ext(arg), ".exe") {
			return nil, fmt.Errorf("Choose the program file, it ends with .exe")
		}
		err := e.plat.CfaSet(p.What, p.On, arg)
		c := e.plat.Cfa()
		e.mu.Lock()
		e.cfa, e.cfaAt = c, time.Now()
		if c.OK {
			e.cfaMode = c.Mode
		}
		e.mu.Unlock()
		if err != nil {
			return nil, err
		}
		if p.What == "mode" && c.OK && (c.Mode == 1) != p.On {
			return nil, fmt.Errorf("Windows did not accept the change. A policy of your organization may control this setting")
		}
		return true, nil

	case "proc.kill":
		e.mu.Lock()
		pi := e.procs[p.PID].info
		e.mu.Unlock()
		if pi.Path == "" {
			pi = e.plat.Proc(p.PID)
		}
		if p.PID <= 4 || systemNames[strings.ToLower(baseName(pi.Path))] && inWindows(pi.Path) {
			return nil, fmt.Errorf("This is a Windows system process. Ending it can crash the PC")
		}
		if int(p.PID) == os.Getpid() {
			return nil, fmt.Errorf("This is File Watch itself")
		}
		if err := e.plat.Kill(p.PID); err != nil {
			return nil, err
		}
		e.mu.Lock()
		delete(e.st.Paused, p.PID)
		for _, a := range e.apps {
			delete(a.PIDs, p.PID)
		}
		e.mu.Unlock()
		return true, nil
	case "open":
		if p.Path == "" {
			p.Path = e.store.dir
			_ = os.MkdirAll(p.Path, 0o755)
		}
		return true, e.plat.OpenPath(p.Path)

	case "settings":
		e.mu.Lock()
		q := struct {
			Settings *Settings `json:"settings"`
		}{&Settings{}}
		*q.Settings = e.st.Settings
		if err := json.Unmarshal(raw, &q); err != nil || q.Settings == nil {
			e.mu.Unlock()
			return nil, fmt.Errorf("Invalid setting")
		}
		s := *q.Settings
		s.MassFiles = min(max(s.MassFiles, 20), 10000)
		s.WriteGB = min(max(s.WriteGB, 1), 10000)
		s.KeepDays = min(max(s.KeepDays, 1), 365)
		s.JournalDays = min(max(s.JournalDays, 1), 90)
		s.ListMin = min(max(s.ListMin, 1), 120)
		e.st.Settings = s
		e.mu.Unlock()
		e.Save()
		return s, nil
	case "autostart":
		return true, e.plat.SetAutostart(p.On)
	case "status":
		ev, lost := e.plat.Stats()
		return map[string]any{"autostart": e.plat.Autostart(), "events": ev, "lost": lost, "logSize": e.jour.size()}, nil
	case "export":
		return e.export(p.Kind, p.Hours, p.Filter, p.Q, p.Op)
	case "wipe":
		e.mu.Lock()
		e.st.Hours, e.st.Places = map[int64]Usage{}, map[int64]Usage{}
		e.mu.Unlock()
		e.jour.mu.Lock()
		e.jour.buf = nil
		for _, f := range e.jour.files() {
			_ = os.Remove(f)
		}
		e.jour.mu.Unlock()
		e.Save()
		return true, nil
	}
	return nil, fmt.Errorf("Unknown command %s", method)
}

type Filter struct {
	Text  string `json:"text"`
	Scope string `json:"scope"` // "", personal, changes, denied, apps, system
	App   string `json:"app"`
	Place string `json:"place"`
	Sort  string `json:"sort"`
	Group string `json:"group"` // "", app, place, kind
	Idle  bool   `json:"idle"`  // auch nur geöffnete Dateien
	Limit int    `json:"limit"`
}

type rOut struct {
	ID   string `json:"id"`
	App  string `json:"app"`
	PID  uint32 `json:"pid"`
	Path string `json:"path"`
	From string `json:"from,omitempty"`
	Z    string `json:"z"`
	P    string `json:"p"`
	K    string `json:"k,omitempty"`
	Ops  string `json:"ops"`
	Dir  bool   `json:"dir,omitempty"`
	Busy bool   `json:"busy,omitempty"`
	Bad  string `json:"bad,omitempty"`
	Dn   uint64 `json:"dn"`
	Up   uint64 `json:"up"`
	RD   uint64 `json:"rd"`
	RU   uint64 `json:"ru"`
	T    int64  `json:"t"`
	L    int64  `json:"l"`
}

func (r *Row) out() rOut {
	return rOut{ID: r.ID, App: r.App, PID: r.PID, Path: r.Path, From: r.From, Z: r.Place.Zone, P: r.Place.Name, K: kindOf(r.Path), Ops: opsOf(r.read(), r.Writes > 0, r.Flags),
		Dir: r.Flags&fDir != 0, Busy: r.Flags&fBusy != 0, Bad: r.Secret, Dn: r.RB, Up: r.WB, RD: r.RR, RU: r.RW, T: r.First.Unix(), L: r.Last.Unix()}
}

func (e *Engine) match(r *Row, f *Filter, q string) bool {
	if r.idle() && !f.Idle || f.App != "" && f.App != r.App || f.Place != "" && f.Place != r.Place.Name {
		return false
	}
	switch f.Scope {
	case "personal":
		if !isPersonal(r.Place) {
			return false
		}
	case "changes":
		if !r.changed() {
			return false
		}
	case "denied":
		if r.Flags&fDenied == 0 {
			return false
		}
	case "apps", "system":
		if r.Place.Zone != f.Scope {
			return false
		}
	}
	if q == "" || strings.Contains(r.low, q) || strings.Contains(r.App, q) || strings.Contains(strings.ToLower(r.Place.Name), q) || strings.Contains(strings.ToLower(kindOf(r.Path)), q) {
		return true
	}
	a := e.apps[r.App]
	return a != nil && strings.Contains(strings.ToLower(a.Name), q)
}

func (e *Engine) files(f Filter) map[string]any {
	if f.Limit <= 0 || f.Limit > 5000 {
		f.Limit = 400
	}
	q := strings.ToLower(strings.Trim(f.Text, `" `))
	e.mu.Lock()
	defer e.mu.Unlock()
	var l []*Row
	for _, r := range e.rows {
		if e.match(r, &f, q) {
			l = append(l, r)
		}
	}
	name := func(r *Row) string {
		if a := e.apps[r.App]; a != nil {
			return strings.ToLower(a.Name)
		}
		return r.App
	}
	less := func(a, b *Row) bool { return a.Last.Unix() > b.Last.Unix() }
	switch f.Sort {
	case "app":
		less = func(a, b *Row) bool { return name(a) < name(b) }
	case "file":
		less = func(a, b *Row) bool { return baseName(a.low) < baseName(b.low) }
	case "kind":
		less = func(a, b *Row) bool { return kindOf(a.Path) < kindOf(b.Path) }
	case "ops":
		rank := func(r *Row) int {
			switch {
			case r.Flags&fDelete != 0:
				return 0
			case r.Flags&fRename != 0:
				return 1
			case r.Flags&fCreate != 0:
				return 2
			case r.changed():
				return 3
			case r.Flags&fDenied != 0:
				return 4
			}
			return 5
		}
		less = func(a, b *Row) bool { return rank(a) < rank(b) }
	case "dn":
		less = func(a, b *Row) bool { return a.RB > b.RB }
	case "up":
		less = func(a, b *Row) bool { return a.WB > b.WB }
	}
	sort.Slice(l, func(i, j int) bool {
		if less(l[i], l[j]) {
			return true
		}
		if less(l[j], l[i]) {
			return false
		}
		return l[i].ID < l[j].ID
	})
	type group struct {
		K  string `json:"k"`
		N  int    `json:"n"`
		Dn uint64 `json:"dn"`
		Up uint64 `json:"up"`
		R  uint64 `json:"r"`
		c  int
	}
	gs := []*group{}
	out := []rOut{}
	if f.Group == "" {
		for _, r := range l[:min(len(l), f.Limit)] {
			out = append(out, r.out())
		}
		return map[string]any{"rows": out, "total": len(l), "groups": gs}
	}
	// Je Gruppe nur die ersten Zeilen senden, damit keine Gruppe verschwindet
	by := map[string]*group{}
	key := func(r *Row) string {
		switch f.Group {
		case "place":
			return r.Place.Name
		case "kind":
			if k := kindOf(r.Path); k != "" {
				return k
			}
			return "Other files"
		}
		return r.App
	}
	for _, r := range l {
		k := key(r)
		g := by[k]
		if g == nil {
			g = &group{K: k}
			by[k] = g
			gs = append(gs, g)
		}
		g.N++
		g.Dn += r.RB
		g.Up += r.WB
		g.R += r.RR + r.RW
	}
	per := max(8, f.Limit/max(1, len(gs)))
	for _, r := range l {
		if g := by[key(r)]; g.c < per && len(out) < f.Limit*2 {
			g.c++
			out = append(out, r.out())
		}
	}
	return map[string]any{"rows": out, "total": len(l), "groups": gs}
}

func (e *Engine) file(p string) []rOut {
	low := strings.ToLower(p)
	e.mu.Lock()
	defer e.mu.Unlock()
	out := []rOut{}
	for _, r := range e.rows {
		if r.low == low {
			out = append(out, r.out())
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].L != out[j].L {
			return out[i].L > out[j].L
		}
		return out[i].ID < out[j].ID
	})
	return out
}

type folder struct {
	P    string            `json:"p"`
	Z    string            `json:"z"`
	Root string            `json:"root"`
	Dn   uint64            `json:"dn"`
	Up   uint64            `json:"up"`
	N    int               `json:"n"`
	C    int               `json:"c"`
	R    uint64            `json:"r"`
	Apps map[string][3]int `json:"apps"` // Dateien, gelesen, geschrieben
}

func (e *Engine) folders() map[string]any {
	e.mu.Lock()
	defer e.mu.Unlock()
	m := map[string]*folder{}
	for _, r := range e.rows {
		if r.idle() {
			continue
		}
		f := m[r.Place.Name]
		if f == nil {
			f = &folder{P: r.Place.Name, Z: r.Place.Zone, Root: r.Place.Root, Apps: map[string][3]int{}}
			m[r.Place.Name] = f
		}
		f.Dn += r.RB
		f.Up += r.WB
		f.R += r.RR + r.RW
		f.N++
		if r.changed() {
			f.C++
		}
		a := f.Apps[r.App]
		f.Apps[r.App] = [3]int{a[0] + 1, a[1] + int(r.RB), a[2] + int(r.WB)}
	}
	l := make([]*folder, 0, len(m))
	for _, f := range m {
		l = append(l, f)
	}
	sort.Slice(l, func(i, j int) bool { return l[i].P < l[j].P })
	d := e.drives
	if d == nil {
		d = []Drive{}
	}
	return map[string]any{"folders": l, "drives": d, "min": e.st.Settings.ListMin}
}

type useRow struct {
	Key  string `json:"key"`
	Name string `json:"name"`
	Dn   uint64 `json:"dn"`
	Up   uint64 `json:"up"`
}

func (e *Engine) usage(hours int) map[string]any {
	if hours <= 0 {
		hours = 24
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	now := time.Now()
	type bucket struct {
		T  int64  `json:"t"`
		Dn uint64 `json:"dn"`
		Up uint64 `json:"up"`
	}
	var bs []bucket
	start := now.Truncate(time.Hour).Add(-time.Duration(hours-1) * time.Hour)
	next := func(t time.Time) time.Time { return t.Add(time.Hour) }
	if hours > 48 {
		y, m, d := now.Date()
		start = time.Date(y, m, d-hours/24+1, 0, 0, 0, 0, now.Location())
		next = func(t time.Time) time.Time { return t.AddDate(0, 0, 1) }
	}
	for t := start; !t.After(now); t = next(t) {
		bs = append(bs, bucket{T: t.Unix()})
	}
	sum := func(src map[int64]Usage, series bool) []useRow {
		tot := Usage{}
		for h, u := range src {
			t := h * 3600
			if t < start.Unix()-1800 {
				continue
			}
			i := sort.Search(len(bs), func(i int) bool { return bs[i].T > t+1800 }) - 1
			for k, v := range u {
				x := tot[k]
				tot[k] = [2]uint64{x[0] + v[0], x[1] + v[1]}
				if series && i >= 0 {
					bs[i].Dn += v[0]
					bs[i].Up += v[1]
				}
			}
		}
		out := make([]useRow, 0, len(tot))
		for k, v := range tot {
			n := k
			if m := e.st.Apps[k]; m != nil && series {
				n = m.Name
			}
			out = append(out, useRow{k, n, v[0], v[1]})
		}
		sort.Slice(out, func(i, j int) bool {
			if a, b := out[i].Dn+out[i].Up, out[j].Dn+out[j].Up; a != b {
				return a > b
			}
			return out[i].Key < out[j].Key
		})
		return out
	}
	apps := sum(e.st.Hours, true)
	places := sum(e.st.Places, false)
	return map[string]any{"buckets": bs, "apps": apps, "places": places, "daily": hours > 48}
}

func csvSafe(s string) string {
	// Verhindert, dass Tabellenprogramme fremde Namen als Formel ausführen
	if s != "" && strings.ContainsRune("=+-@\t\r", rune(s[0])) {
		return "'" + s
	}
	return s
}

func opWords(o string) string {
	var l []string
	for _, c := range o {
		l = append(l, map[rune]string{'c': "created", 'r': "read", 'w': "changed", 'n': "renamed", 'd': "deleted", 'x': "denied"}[c])
	}
	return strings.Join(l, ", ")
}

func (e *Engine) export(kind string, hours int, f Filter, q, op string) (any, error) {
	dir := filepath.Join(e.store.dir, "Export")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	rows := [][]string{}
	name := "Activity"
	tf := func(t int64) string { return time.Unix(t, 0).Format("2006-01-02 15:04:05") }
	switch kind {
	case "usage":
		name = "Volume"
		rows = append(rows, []string{"Type", "Name", "Read (bytes)", "Written (bytes)"})
		u := e.usage(hours)
		for _, x := range [][2]string{{"apps", "Program"}, {"places", "Folder"}} {
			for _, r := range u[x[0]].([]useRow) {
				rows = append(rows, []string{x[1], csvSafe(r.Name), fmt.Sprint(r.Dn), fmt.Sprint(r.Up)})
			}
		}
	case "log":
		name = "FileLog"
		rows = append(rows, []string{"Time", "Program", "Program path", "Access", "File", "Previous path", "Read (bytes)", "Written (bytes)"})
		l, _ := e.jour.search(q, op, 50000)
		for _, x := range l {
			rows = append(rows, []string{tf(x.T), csvSafe(x.N), csvSafe(x.A), opWords(x.O), csvSafe(x.P), csvSafe(x.F), fmt.Sprint(x.R), fmt.Sprint(x.W)})
		}
	default:
		rows = append(rows, []string{"Last access", "First access", "Program", "Program path", "PID", "Access", "File", "Previous path", "Type", "Folder", "Read (bytes)", "Written (bytes)"})
		f.Limit, f.Group = 5000, ""
		for _, r := range e.files(f)["rows"].([]rOut) {
			e.mu.Lock()
			n, pt := r.App, ""
			if a := e.apps[r.App]; a != nil {
				n, pt = a.Name, a.Path
			}
			e.mu.Unlock()
			rows = append(rows, []string{tf(r.L), tf(r.T), csvSafe(n), csvSafe(pt), fmt.Sprint(r.PID), opWords(r.Ops), csvSafe(r.Path), csvSafe(r.From), r.K, csvSafe(r.P), fmt.Sprint(r.Dn), fmt.Sprint(r.Up)})
		}
	}
	file := filepath.Join(dir, name+"-"+time.Now().Format("2006-01-02_150405")+".csv")
	h, err := os.Create(file)
	if err != nil {
		return nil, err
	}
	defer h.Close()
	_, _ = h.WriteString("\ufeff") // damit Excel die Umlaute erkennt
	w := csv.NewWriter(h)
	w.Comma = ';'
	if err := w.WriteAll(rows); err != nil {
		return nil, err
	}
	return file, nil
}
