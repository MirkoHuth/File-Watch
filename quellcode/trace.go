package main

import (
	"bytes"
	"encoding/binary"
	"strings"
	"sync"
	"unicode/utf16"
)

// Auswertung der Ereignisse von „Microsoft-Windows-Kernel-File“. Bewusst ohne
// Windows-Aufrufe, damit sich die Logik überall testen lässt.

const (
	evNameCreate = 10
	evNameDelete = 11
	evCreate     = 12
	evRead       = 15
	evWrite      = 16
	evOpEnd      = 24
	evDeletePath = 26
	evRenamePath = 27

	stReparse = 0x104
	stDenied  = 0xC0000022
	stSharing = 0xC0000043
)

type fobj struct {
	path string
	dir  bool
}

type pendOp struct {
	kind uint16
	pid  uint32
	obj  uint64
	f    fobj
	size uint32
	opts uint32
	age  uint8
}

type accKey struct {
	pid  uint32
	path string
}

// twoGen vergisst alte Einträge, ohne dass Schließ-Ereignisse nötig sind.
type twoGen struct{ cur, old map[uint64]fobj }

func (g *twoGen) get(k uint64) (fobj, bool) {
	if v, ok := g.cur[k]; ok {
		return v, true
	}
	v, ok := g.old[k]
	if ok {
		g.put(k, v)
	}
	return v, ok
}

func (g *twoGen) put(k uint64, v fobj) {
	if g.cur == nil {
		g.cur = map[uint64]fobj{}
	}
	g.cur[k] = v
	if len(g.cur) > 150000 {
		g.old, g.cur = g.cur, map[uint64]fobj{}
	}
}

func (g *twoGen) del(k uint64) { delete(g.cur, k); delete(g.old, k) }

type tracker struct {
	mu      sync.Mutex
	objs    twoGen // FileObject → Name
	keys    twoGen // FileKey → Name
	pend    map[uint64]pendOp
	acc     map[accKey]*Access
	unknown map[uint64]uint32 // FileObject ohne Namen → Prozess
	events  uint64
	noName  uint64
}

func newTracker() *tracker {
	return &tracker{pend: map[uint64]pendOp{}, acc: map[accKey]*Access{}, unknown: map[uint64]uint32{}}
}

func wstr(b []byte) string {
	u := make([]uint16, 0, len(b)/2)
	for i := 0; i+1 < len(b); i += 2 {
		c := binary.LittleEndian.Uint16(b[i:])
		if c == 0 {
			break
		}
		u = append(u, c)
	}
	return string(utf16.Decode(u))
}

func skipDevice(p string) bool {
	return !strings.HasPrefix(p, `\Device\HarddiskVolume`) && !strings.HasPrefix(p, `\Device\Mup`) && !strings.HasPrefix(p, `\Device\LanmanRedirector`) && !strings.HasPrefix(p, `\Device\CdRom`)
}

func (t *tracker) at(pid uint32, path string) *Access {
	k := accKey{pid, path}
	a := t.acc[k]
	if a == nil {
		a = &Access{PID: pid, Path: path}
		t.acc[k] = a
	}
	return a
}

// Event wertet ein einzelnes Ereignis aus. pid stammt aus dem Ereigniskopf.
func (t *tracker) Event(id uint16, ver uint8, pid uint32, d []byte) {
	le := binary.LittleEndian
	t.mu.Lock()
	defer t.mu.Unlock()
	t.events++
	switch id {
	case evNameCreate:
		if len(d) > 10 {
			if n := wstr(d[8:]); !skipDevice(n) {
				t.keys.put(le.Uint64(d), fobj{path: n})
			}
		}
	case evNameDelete:
		if len(d) >= 8 {
			t.keys.del(le.Uint64(d))
		}
	case evCreate:
		obj, opt, name := 8, 20, 32
		if ver == 0 {
			obj, opt, name = 16, 24, 36
		}
		if len(d) < name+2 {
			return
		}
		irp, o, opts := le.Uint64(d), le.Uint64(d[obj:]), le.Uint32(d[opt:])
		n := wstr(d[name:])
		if skipDevice(n) {
			t.objs.put(o, fobj{}) // bekannt, aber uninteressant (Pipes, Geräte)
			return
		}
		f := fobj{path: strings.TrimRight(n, `\`), dir: opts&1 != 0 || strings.HasSuffix(n, `\`)}
		t.objs.put(o, f)
		delete(t.unknown, o)
		op := pendOp{kind: evCreate, pid: pid, obj: o, f: f, opts: opts}
		if irp == 0 {
			t.finish(op, 0, 1)
			return
		}
		t.start(irp, op)
	case evRead, evWrite:
		// v0: Offset, Irp, Thread(8), Object, Key, Size, Flags
		// v1: Offset, Irp, Object, Key, Thread(4), Size, Flags
		obj, key, size := 16, 24, 36
		if ver == 0 {
			obj, key, size = 24, 32, 40
		}
		if len(d) < size+8 {
			return
		}
		irp, o, flags := le.Uint64(d[8:]), le.Uint64(d[obj:]), le.Uint32(d[size+4:])
		paging := flags&(0x2|0x40) != 0
		if paging && (id == evWrite || pid <= 4) {
			return // verzögertes Schreiben des Dateicaches, wurde schon beim Programm gezählt
		}
		f, ok := t.objs.get(o)
		if !ok {
			if f, ok = t.keys.get(le.Uint64(d[key:])); !ok {
				t.noName++
				if len(t.unknown) < 4096 {
					t.unknown[o] = pid
				}
				return
			}
		}
		if f.path == "" || f.dir {
			return
		}
		if paging {
			t.at(pid, f.path).Flags |= fMapped
			return
		}
		op := pendOp{kind: id, pid: pid, obj: o, f: f, size: le.Uint32(d[size:])}
		if irp == 0 {
			t.finish(op, 0, uint64(op.size))
			return
		}
		t.start(irp, op)
	case evOpEnd:
		if len(d) < 20 {
			return
		}
		irp := le.Uint64(d)
		if op, ok := t.pend[irp]; ok {
			delete(t.pend, irp)
			t.finish(op, le.Uint32(d[16:]), le.Uint64(d[8:]))
		}
	case evDeletePath, evRenamePath:
		obj, name := 8, 40
		if ver == 0 {
			obj, name = 16, 44
		}
		if len(d) < name+2 {
			return
		}
		n := strings.TrimRight(wstr(d[name:]), `\`)
		o := le.Uint64(d[obj:])
		f, ok := t.objs.get(o)
		if n == "" {
			n = f.path
		}
		if n == "" || skipDevice(n) {
			return
		}
		a := t.at(pid, n)
		if f.dir {
			a.Flags |= fDir
		}
		if id == evDeletePath {
			a.Flags |= fDelete
			return
		}
		a.Flags |= fRename
		if ok && f.path != n {
			a.From = f.path
		}
		t.objs.put(o, fobj{path: n, dir: f.dir})
	}
}

func (t *tracker) start(irp uint64, op pendOp) {
	if old, ok := t.pend[irp]; ok { // Ende verpasst: mit den Angaben vom Start zählen
		t.finish(old, 0, uint64(old.size))
	}
	if len(t.pend) < 200000 {
		t.pend[irp] = op
	}
}

func (t *tracker) finish(op pendOp, status uint32, info uint64) {
	if op.kind == evCreate {
		if status == stDenied || status == stSharing {
			a := t.at(op.pid, op.f.path)
			if status == stDenied {
				a.Flags |= fDenied
			} else {
				a.Flags |= fBusy
			}
			if op.f.dir {
				a.Flags |= fDir
			}
			return
		}
		if status == stReparse || int32(status) < 0 {
			return
		}
		if op.f.dir && info != 2 {
			return
		}
		a := t.at(op.pid, op.f.path)
		a.Opens++
		if op.f.dir {
			a.Flags |= fDir
		}
		switch info {
		case 2:
			a.Flags |= fCreate
		case 0, 3:
			if x := op.opts >> 24; x == 0 || x == 4 || x == 5 { // nur diese Öffnungsarten ersetzen den Inhalt
				a.Flags |= fReplace
			}
		}
		if op.opts&0x1000 != 0 { // löschen beim Schließen
			a.Flags |= fDelete
		}
		return
	}
	if int32(status) < 0 {
		return
	}
	n := min(info, uint64(op.size))
	a := t.at(op.pid, op.f.path)
	if op.kind == evRead {
		a.Reads++
		a.RB += n
	} else {
		a.Writes++
		a.WB += n
	}
}

func (t *tracker) named(obj uint64, path string) {
	t.mu.Lock()
	delete(t.unknown, obj)
	if _, ok := t.objs.get(obj); !ok {
		if skipDevice(path) {
			path = ""
		}
		t.objs.put(obj, fobj{path: path})
	}
	t.mu.Unlock()
}

func (t *tracker) drain() map[accKey]*Access {
	t.mu.Lock()
	defer t.mu.Unlock()
	for irp, op := range t.pend {
		if op.age++; op.age > 5 {
			delete(t.pend, irp)
			if op.kind != evCreate { // z. B. langsame Netzlaufwerke
				t.finish(op, 0, uint64(op.size))
			}
			continue
		}
		t.pend[irp] = op
	}
	m := t.acc
	t.acc = make(map[accKey]*Access, len(m))
	return m
}

func cutPrefixFold(p, pre string) (string, bool) {
	if len(p) >= len(pre) && strings.EqualFold(p[:len(pre)], pre) && (len(p) == len(pre) || p[len(pre)] == '\\') {
		return p[len(pre):], true
	}
	return "", false
}

// dosPath übersetzt Kernel-Pfade in das, was im Explorer steht.
func dosPath(p string, drives map[string]string) string {
	for _, pre := range []string{`\Device\Mup`, `\Device\LanmanRedirector`} {
		if r, ok := cutPrefixFold(p, pre); ok {
			var keep []string
			for _, s := range strings.Split(r, `\`) {
				if s != "" && !strings.HasPrefix(s, ";") {
					keep = append(keep, s)
				}
			}
			if len(keep) < 2 {
				return ""
			}
			return `\\` + cutStream(strings.Join(keep, `\`))
		}
	}
	for dev, d := range drives {
		if r, ok := cutPrefixFold(p, dev); ok {
			return d + cutStream(r)
		}
	}
	if r, ok := strings.CutPrefix(p, `\Device\HarddiskVolume`); ok {
		return `Volume ` + cutStream(r) // Partition ohne Laufwerksbuchstaben
	}
	return cutStream(strings.TrimPrefix(p, `\??\`))
}

// cutStream entfernt Zusatzdatenströme wie „:Zone.Identifier“.
func cutStream(p string) string {
	b := strings.LastIndexByte(p, '\\')
	if i := strings.IndexByte(p[b+1:], ':'); i >= 0 {
		return p[:b+1+i]
	}
	return p
}

// metaFile: interne Buchhaltung des Dateisystems, keine echten Dateien.
func metaFile(p string) bool {
	i := strings.Index(p, `\$`)
	return i >= 0 && !strings.HasPrefix(strings.ToLower(p[i:]), `\$recycle.bin`) && i <= 10 && !strings.HasPrefix(p, `\\`)
}

// imageName sucht den Programmpfad in einem Prozessstart-Ereignis. Der Aufbau
// unterscheidet sich je Windows-Version, der Pfad beginnt aber immer gleich.
func imageName(d []byte) string {
	mark := []byte{'\\', 0, 'D', 0, 'e', 0, 'v', 0, 'i', 0, 'c', 0, 'e', 0, '\\', 0}
	if i := bytes.Index(d, mark); i >= 0 {
		return wstr(d[i:])
	}
	return ""
}
