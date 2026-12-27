//go:build windows

package main

import (
	"encoding/binary"
	"fmt"
	"runtime"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Echtzeit-Ereignisse aus Windows (ETW): Dateizugriffe und Prozessstarts.

// Dateinamen 0x10, Ergebnis 0x40, Öffnen 0x80, Lesen 0x100, Schreiben 0x200,
// Löschen 0x400, Umbenennen 0x800. Bewusst ohne 0x20, das jede Ordnerabfrage meldet.
const fileKeywords = 0x10 | 0x40 | 0x80 | 0x100 | 0x200 | 0x400 | 0x800

var (
	advapi        = windows.NewLazySystemDLL("advapi32.dll")
	pStartTrace   = advapi.NewProc("StartTraceW")
	pControlTrace = advapi.NewProc("ControlTraceW")
	pEnableTrace  = advapi.NewProc("EnableTraceEx2")
	pOpenTrace    = advapi.NewProc("OpenTraceW")
	pProcessTrace = advapi.NewProc("ProcessTrace")
	pCloseTrace   = advapi.NewProc("CloseTrace")

	guidKernelFile = windows.GUID{Data1: 0xEDD08927, Data2: 0x9CC4, Data3: 0x4E65, Data4: [8]byte{0xB9, 0x70, 0xC2, 0x56, 0x0F, 0xB5, 0xC2, 0x89}}
	guidKernelProc = windows.GUID{Data1: 0x22FB2CD6, Data2: 0x0E7B, Data3: 0x422B, Data4: [8]byte{0xA0, 0xC7, 0x2F, 0xAD, 0x1F, 0xD0, 0xE7, 0x16}}
)

const etwName = "FileWatch-Monitor"

type traceProps struct {
	// WNODE_HEADER
	BufferSize        uint32
	ProviderID        uint32
	HistoricalContext uint64
	TimeStamp         int64
	Guid              windows.GUID
	ClientContext     uint32
	Flags             uint32
	// EVENT_TRACE_PROPERTIES
	BufSizeKB           uint32
	MinimumBuffers      uint32
	MaximumBuffers      uint32
	MaximumFileSize     uint32
	LogFileMode         uint32
	FlushTimer          uint32
	EnableFlags         uint32
	AgeLimit            int32
	NumberOfBuffers     uint32
	FreeBuffers         uint32
	EventsLost          uint32
	BuffersWritten      uint32
	LogBuffersLost      uint32
	RealTimeBuffersLost uint32
	LoggerThreadID      uintptr
	LogFileNameOffset   uint32
	LoggerNameOffset    uint32
	name                [128]uint16
}

type traceLogfile struct { // EVENT_TRACE_LOGFILEW, 448 Byte auf x64
	LogFileName         *uint16
	LoggerName          *uint16
	CurrentTime         int64
	BuffersRead         uint32
	ProcessTraceMode    uint32
	currentEvent        [88]byte
	logfileHeader       [280]byte
	BufferCallback      uintptr
	BufferSize          uint32
	Filled              uint32
	EventsLost          uint32
	_                   uint32
	EventRecordCallback uintptr
	IsKernelTrace       uint32
	_                   uint32
	Context             uintptr
}

type eventRecord struct {
	Size, HeaderType, Flags, Property uint16
	ThreadID, ProcessID               uint32
	TimeStamp                         int64
	ProviderID                        windows.GUID
	ID                                uint16
	Version, Channel, Level, Opcode   uint8
	Task                              uint16
	Keyword                           uint64
	Time                              uint64
	ActivityID                        windows.GUID
	BufferContext                     uint32
	ExtendedCount                     uint16
	UserLen                           uint16
	Extended                          uintptr
	UserData                          unsafe.Pointer
	UserContext                       uintptr
}

type etwSession struct {
	handle, trace uint64
}

func newProps() *traceProps {
	p := &traceProps{Flags: 0x00020000 /* WNODE_FLAG_TRACED_GUID */, ClientContext: 1, BufSizeKB: 256, MinimumBuffers: 32, MaximumBuffers: 256, LogFileMode: 0x100 /* REAL_TIME */, FlushTimer: 1}
	p.BufferSize = uint32(unsafe.Sizeof(*p))
	p.LoggerNameOffset = uint32(unsafe.Offsetof(p.name))
	return p
}

func startETW(w *winPlatform) (*etwSession, error) {
	name, _ := windows.UTF16PtrFromString(etwName)
	// Rest einer abgestürzten Sitzung aufräumen
	pControlTrace.Call(0, uintptr(unsafe.Pointer(name)), uintptr(unsafe.Pointer(newProps())), 1)
	s := &etwSession{}
	if r, _, _ := pStartTrace.Call(uintptr(unsafe.Pointer(&s.handle)), uintptr(unsafe.Pointer(name)), uintptr(unsafe.Pointer(newProps()))); r != 0 {
		return nil, fmt.Errorf("Windows event tracing did not start (%v)", windows.Errno(r))
	}
	pEnableTrace.Call(uintptr(s.handle), uintptr(unsafe.Pointer(&guidKernelProc)), 1, 4, 0x10, 0, 0, 0)
	if r, _, _ := pEnableTrace.Call(uintptr(s.handle), uintptr(unsafe.Pointer(&guidKernelFile)), 1, 4, fileKeywords, 0, 0, 0); r != 0 {
		s.stop()
		return nil, fmt.Errorf("file events are not available (%v)", windows.Errno(r))
	}

	lf := &traceLogfile{LoggerName: name, ProcessTraceMode: 0x100 | 0x10000000}
	lf.EventRecordCallback = windows.NewCallback(func(r *eventRecord) uintptr {
		w.onEvent(r)
		return 0
	})
	h, _, e := pOpenTrace.Call(uintptr(unsafe.Pointer(lf)))
	if h == ^uintptr(0) {
		s.stop()
		return nil, fmt.Errorf("events cannot be read (%v)", e)
	}
	s.trace = uint64(h)
	go func() {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		hs := [1]uint64{s.trace}
		pProcessTrace.Call(uintptr(unsafe.Pointer(&hs[0])), 1, 0, 0) // blockiert bis zum Ende
		runtime.KeepAlive(lf)
	}()
	return s, nil
}

func (s *etwSession) stop() {
	name, _ := windows.UTF16PtrFromString(etwName)
	pControlTrace.Call(uintptr(s.handle), uintptr(unsafe.Pointer(name)), uintptr(unsafe.Pointer(newProps())), 1)
	if s.trace != 0 {
		pCloseTrace.Call(uintptr(s.trace))
	}
}

// lost fragt, wie viele Ereignisse Windows verworfen hat, weil zu viel los war.
func (s *etwSession) lost() uint64 {
	name, _ := windows.UTF16PtrFromString(etwName)
	p := newProps()
	if r, _, _ := pControlTrace.Call(uintptr(s.handle), uintptr(unsafe.Pointer(name)), uintptr(unsafe.Pointer(p)), 0); r != 0 {
		return 0
	}
	return uint64(p.EventsLost) + uint64(p.RealTimeBuffersLost)
}

func (w *winPlatform) onEvent(r *eventRecord) {
	if r.UserData == nil || r.UserLen == 0 {
		return
	}
	d := unsafe.Slice((*byte)(r.UserData), int(r.UserLen))
	switch r.ProviderID {
	case guidKernelFile:
		w.tr.Event(r.ID, r.Version, r.ProcessID, d)
	case guidKernelProc:
		if len(d) < 4 {
			return
		}
		pid := binary.LittleEndian.Uint32(d)
		switch r.ID {
		case 1:
			if img := imageName(d); img != "" {
				w.procStart(pid, img)
			}
		case 2:
			w.procStop(pid)
		}
	}
}
