package main

import (
	"bufio"
	"encoding/json"
	"log"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

// Das Protokoll hält auf der Platte fest, welches Programm welche Datei
// gelesen oder geändert hat: persönliche Dateien vollständig, bei allem
// anderen nur Änderungen.
const journalCap = 150 << 20 // je Tag

type jline struct {
	T int64  `json:"t"`
	A string `json:"a"`
	N string `json:"n"`
	P string `json:"p"`
	F string `json:"f,omitempty"`
	O string `json:"o"` // r w c d n x
	R uint64 `json:"r,omitempty"`
	W uint64 `json:"w,omitempty"`
}

type journal struct {
	dir string
	mu  sync.Mutex
	buf []jline
}

func (j *journal) add(l jline) {
	j.mu.Lock()
	j.buf = append(j.buf, l)
	j.mu.Unlock()
}

func (j *journal) file(t time.Time) string {
	return filepath.Join(j.dir, "files-"+t.Format("2006-01-02")+".jsonl")
}

func (j *journal) flush(now time.Time) {
	j.mu.Lock()
	defer j.mu.Unlock()
	if len(j.buf) == 0 {
		return
	}
	l := j.buf
	j.buf = nil
	_ = os.MkdirAll(j.dir, 0o755)
	f, err := os.OpenFile(j.file(now), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		log.Println("File log:", err)
		return
	}
	defer f.Close()
	if fi, err := f.Stat(); err == nil && fi.Size() > journalCap {
		return
	}
	w := bufio.NewWriter(f)
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	for _, x := range l {
		_ = enc.Encode(x)
	}
	_ = w.Flush()
}

func (j *journal) files() []string {
	l, _ := filepath.Glob(filepath.Join(j.dir, "files-*.jsonl"))
	sort.Sort(sort.Reverse(sort.StringSlice(l)))
	return l
}

func (j *journal) clean(days int, now time.Time) {
	cut := j.file(now.AddDate(0, 0, -max(0, days)))
	for _, f := range j.files() {
		if f < cut {
			_ = os.Remove(f)
		}
	}
}

func (j *journal) size() (n int64) {
	for _, f := range j.files() {
		if fi, err := os.Stat(f); err == nil {
			n += fi.Size()
		}
	}
	return
}

// search liefert die neuesten Treffer zuerst. Alle Wörter müssen vorkommen.
func (j *journal) search(q, op string, limit int) (out []jline, more bool) {
	words := strings.Fields(strings.ToLower(strings.Trim(q, `" `)))
	if strings.ContainsAny(q, `\:`) { // Pfad mit Leerzeichen als Ganzes suchen
		words = []string{strings.ToLower(strings.Trim(q, `" `))}
	}
	for _, name := range j.files() {
		f, err := os.Open(name)
		if err != nil {
			continue
		}
		var day []jline
		s := bufio.NewScanner(f)
		s.Buffer(make([]byte, 64<<10), 1<<20)
	next:
		for s.Scan() {
			var l jline
			if json.Unmarshal(s.Bytes(), &l) != nil {
				continue
			}
			if op == "r" && !strings.Contains(l.O, "r") || op == "c" && !strings.ContainsAny(l.O, "wcn") || op == "d" && !strings.Contains(l.O, "d") || op == "x" && !strings.Contains(l.O, "x") {
				continue
			}
			hay := strings.ToLower(l.N + "\n" + l.A + "\n" + l.P + "\n" + l.F)
			for _, w := range words {
				if !strings.Contains(hay, w) {
					continue next
				}
			}
			day = append(day, l)
			if len(day) > 4*limit { // nur das Ende des Tages wird gebraucht
				day = append(day[:0], day[len(day)-limit:]...)
				more = true
			}
		}
		_ = f.Close()
		for i := len(day) - 1; i >= 0; i-- {
			if len(out) == limit {
				return out, true
			}
			out = append(out, day[i])
		}
	}
	return out, more && len(out) >= limit
}

func opsOf(rd, wr bool, f uint16) string {
	s := ""
	for _, x := range []struct {
		on bool
		c  string
	}{{f&fCreate != 0, "c"}, {rd, "r"}, {wr || f&fReplace != 0, "w"}, {f&fRename != 0, "n"}, {f&fDelete != 0, "d"}, {f&fDenied != 0, "x"}} {
		if x.on {
			s += x.c
		}
	}
	return s
}

// pending: gibt es an der Zeile etwas, das ins Protokoll gehört?
func (r *Row) pending() bool {
	chg := r.jwr || r.jops&(fCreate|fDelete|fRename|fReplace) != 0
	if isPersonal(r.Place) {
		return chg || r.jrd || r.jops&fDenied != 0
	}
	return r.Secret != "" && r.jrd || chg && r.Place.Name != "Temporary files"
}

func (e *Engine) line(r *Row, now time.Time) jline {
	n := baseName(r.App)
	if a := e.apps[r.App]; a != nil {
		n = a.Name
	}
	l := jline{T: r.Last.Unix(), A: r.App, N: n, P: r.Path, O: opsOf(r.jrd, r.jwr, r.jops), R: r.jr, W: r.jw}
	if r.jops&fRename != 0 {
		l.F = r.From
	}
	r.jr, r.jw, r.jops, r.jrd, r.jwr = 0, 0, 0, false, false
	return l
}

func (e *Engine) flushJournal(now time.Time) {
	e.mu.Lock()
	on, days := e.st.Settings.Journal, e.st.Settings.JournalDays
	var l []jline
	for _, r := range e.rows {
		if r.pending() {
			l = append(l, e.line(r, now))
		}
	}
	e.mu.Unlock()
	if !on {
		e.jour.mu.Lock()
		e.jour.buf = nil
		e.jour.mu.Unlock()
		return
	}
	sort.Slice(l, func(i, j int) bool { return l[i].T < l[j].T })
	for _, x := range l {
		e.jour.add(x)
	}
	e.jour.flush(now)
	e.jour.clean(days, now)
}
