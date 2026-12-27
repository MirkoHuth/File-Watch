package main

import (
	"fmt"
	"os"
	"strings"
	"time"
)

// Rule: „Sag Bescheid, wenn …“. Windows kennt keine Dateisperre je Programm,
// deshalb kann eine Regel melden oder das Programm anhalten.
type Rule struct {
	ID      int64  `json:"id"`
	Name    string `json:"name"`
	On      bool   `json:"on"`
	Pause   bool   `json:"pause"`
	App     string `json:"app"`     // Programmpfad, leer = alle
	Op      string `json:"op"`      // any, read, change, delete
	Path    string `json:"path"`    // Datei oder Ordner, leer = überall
	Except  string `json:"except"`  // none, windows, trusted
	Expires int64  `json:"expires"` // Unix-Zeit oder 0
	Hits    int    `json:"hits"`
	Last    int64  `json:"last"`
	Minutes int    `json:"minutes,omitempty"`
}

type pauseReq struct {
	pid  uint32
	app  string
	path string
	name string
}

func cleanPath(p string) string {
	p = strings.ReplaceAll(strings.Trim(strings.TrimSpace(p), `"`), "/", `\`)
	if len(p) > 3 {
		p = strings.TrimRight(p, `\`)
	}
	return p
}

func (q *Rule) check() error {
	q.App, q.Path = cleanPath(q.App), cleanPath(q.Path)
	full := func(p string) bool { return len(p) >= 2 && p[1] == ':' || strings.HasPrefix(p, `\\`) }
	switch {
	case q.App == "" && q.Path == "":
		return fmt.Errorf("Choose a program or a folder, otherwise the rule would match everything")
	case q.Path != "" && !full(q.Path):
		return fmt.Errorf(`Enter the full path, for example C:\Users\You\Documents`)
	case strings.ContainsAny(q.Path, `*?<>|`):
		return fmt.Errorf("Placeholders are not possible. A folder already includes everything inside it")
	case q.App != "" && !full(q.App):
		return fmt.Errorf(`Enter the full path of the program, for example C:\Tools\app.exe`)
	case q.App != "" && q.Pause && protected(q.App):
		return fmt.Errorf("This is a Windows program. Pausing it can freeze the PC, so only alerts are possible")
	}
	switch q.Op {
	case "any", "read", "change", "delete":
	default:
		return fmt.Errorf("Unknown kind of access")
	}
	return nil
}

func (q *Rule) hints() []string {
	h := []string{}
	if q.Pause {
		h = append(h, "The program freezes right after the access, not before it. The first files may already be read or changed.")
		h = append(h, "A paused program does not respond until you resume or end it. Windows programs are never paused.")
	}
	l := strings.ToLower(q.Path)
	if q.App == "" && (len(l) <= 3 || strings.HasSuffix(l, `\appdata`) || under(l, `c:\windows`) || under(l, `c:\program files`)) && q.Op != "delete" {
		h = append(h, "Many programs work here all the time. Expect a lot of alerts, or choose a smaller folder.")
	}
	if q.App == "" && q.Op != "change" && q.Op != "delete" && q.Except == "none" {
		h = append(h, "Windows search, the virus scanner and Explorer previews also read files. The exception for Windows programs avoids those alerts.")
	}
	return h
}

func (q *Rule) matches(a *App, r *Row, x *Access, trusted bool) bool {
	if !q.On || q.App != "" && !strings.EqualFold(q.App, a.Path) {
		return false
	}
	if q.Except != "none" && q.App == "" && ownWindows(a) || q.Except == "trusted" && trusted {
		return false
	}
	switch q.Op {
	case "read":
		if !x.reads() {
			return false
		}
	case "change":
		if !x.changes() {
			return false
		}
	case "delete":
		if x.Flags&fDelete == 0 {
			return false
		}
	default:
		if !x.reads() && !x.changes() {
			return false
		}
	}
	return q.Path == "" || under(r.low, strings.ToLower(q.Path)) || x.From != "" && under(strings.ToLower(x.From), strings.ToLower(q.Path))
}

func verb(x *Access) string {
	switch {
	case x.Flags&fDelete != 0:
		return "deleted"
	case x.Flags&fRename != 0:
		return "renamed"
	case x.Flags&fCreate != 0:
		return "created"
	case x.changes():
		return "changed"
	}
	return "read"
}

func (e *Engine) checkRules(a *App, r *Row, x *Access, now time.Time) (out []pauseReq) {
	m := e.st.Apps[a.Key]
	for _, q := range e.st.Rules {
		if !q.matches(a, r, x, m != nil && m.Trusted) {
			continue
		}
		q.Hits++
		q.Last = now.Unix()
		_, stopped := e.st.Paused[x.PID]
		if q.Pause && !protected(a.Path) && !stopped && x.PID > 4 {
			out = append(out, pauseReq{x.PID, a.Path, r.Path, q.Name})
		}
		e.alert(Alert{Sev: 2, Kind: "rule", App: a.Name, Key: a.Key, File: r.Path, Dedup: fmt.Sprintf("rule|%d|%s", q.ID, a.Key),
			Title: a.Name + " " + verb(x) + " a file you are watching", Text: r.Path + ". Rule: " + q.Name + ".",
			Advice: "The Activity list shows everything else this program did."})
	}
	return
}

func (e *Engine) autoPause(p pauseReq) {
	if err := e.setPaused(p.pid, p.app, true); err != nil {
		e.mu.Lock()
		e.alert(Alert{Sev: 2, Kind: "pause", App: baseName(p.app), Key: strings.ToLower(p.app), File: p.path, Dedup: "pausefail|" + strings.ToLower(p.app),
			Title: baseName(p.app) + " could not be paused", Text: err.Error() + ". Rule: " + p.name + ".", Advice: "End the program yourself if you do not trust it."})
		e.mu.Unlock()
	}
}

func (e *Engine) setPaused(pid uint32, path string, on bool) error {
	if on {
		if pid <= 4 || protected(path) || path == "" {
			return fmt.Errorf("Windows programs cannot be paused, because that can freeze the PC")
		}
		if int(pid) == os.Getpid() || strings.EqualFold(path, e.exeLow) {
			return fmt.Errorf("This is File Watch itself")
		}
		if !strings.EqualFold(e.plat.Proc(pid).Path, path) {
			return fmt.Errorf("The process has already ended")
		}
	}
	if err := e.plat.Suspend(pid, on); err != nil {
		return err
	}
	e.mu.Lock()
	if on {
		e.st.Paused[pid] = path
	} else {
		delete(e.st.Paused, pid)
	}
	e.mu.Unlock()
	return nil
}

// pauseApp hält alle bekannten Prozesse eines Programms an oder setzt sie fort.
func (e *Engine) pauseApp(key string, on bool) error {
	e.mu.Lock()
	a := e.apps[key]
	var pids []uint32
	path := ""
	if a != nil {
		path = a.Path
		for p := range a.PIDs {
			_, stopped := e.st.Paused[p]
			if stopped != on {
				pids = append(pids, p)
			}
		}
	}
	e.mu.Unlock()
	if path == "" {
		return fmt.Errorf("This program is no longer running")
	}
	done, last := 0, error(nil)
	for _, p := range pids {
		if err := e.setPaused(p, path, on); err != nil {
			last = err
			if !on { // Prozess gibt es nicht mehr
				e.mu.Lock()
				delete(e.st.Paused, p)
				e.mu.Unlock()
			}
		} else {
			done++
		}
	}
	e.Save()
	if done == 0 && last != nil {
		return last
	}
	if done == 0 && on {
		return fmt.Errorf("This program has no running process")
	}
	return nil
}

func (e *Engine) expireRules(now time.Time) {
	l := e.st.Rules[:0]
	for _, r := range e.st.Rules {
		if r.Expires > 0 && r.Expires <= now.Unix() {
			e.ruleRev++
			continue
		}
		l = append(l, r)
	}
	e.st.Rules = l
}
