package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"go.bug.st/serial"
)

// Status is what the recorder is doing right now.
type Status struct {
	State string `json:"state"` // waiting, busy, detecting, recording, free
	Port  string `json:"port"`
	Board string `json:"board"`
	Baud  int    `json:"baud"`
	Run   string `json:"run"` // file name of the current run
	Demo  bool   `json:"demo"`
	Error string `json:"error"`
}

// Update goes to everyone who is watching.
type Update struct {
	Status *Status
	NewRun bool
	Lines  []Line
}

// Recorder finds the board, keeps the connection alive and writes everything down.
type Recorder struct {
	mu       sync.Mutex
	dir      string
	wantPort string // "" = find it
	wantBaud int    // 0 = find it
	paused   bool   // the port is free for another program
	demo     bool
	redo     bool // settings changed: reconnect
	st       Status
	run      *RunFile
	lines    []Line // the current run
	parser   Parser
	port     Port
	lastBaud map[string]int
	watchers map[chan Update]bool
}

const keepLines = 400000 // lines of the current run kept in memory; the file keeps all

func newRecorder(dir, port string, baud int, demo bool) *Recorder {
	r := &Recorder{dir: dir, wantPort: port, wantBaud: baud, lastBaud: map[string]int{}, watchers: map[chan Update]bool{}}
	r.st.State = "waiting"
	if demo {
		r.useDemo()
	}
	return r
}

// useDemo switches to the pretend board. Its runs go to a temporary folder, away from the real ones.
func (r *Recorder) useDemo() {
	r.demo, r.dir = true, filepath.Join(os.TempDir(), "boardlog-demo")
	os.RemoveAll(r.dir)
	writeDemoRun(r.dir)
}

func (r *Recorder) StartDemo() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.closeRun()
	r.useDemo()
	r.redo, r.paused = true, false
}

// Watch returns everything so far and a channel with what comes next.
func (r *Recorder) Watch() (Status, []Line, chan Update) {
	r.mu.Lock()
	defer r.mu.Unlock()
	ch := make(chan Update, 4096)
	r.watchers[ch] = true
	return r.st, append([]Line(nil), r.lines...), ch
}

func (r *Recorder) Unwatch(ch chan Update) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.watchers[ch] {
		delete(r.watchers, ch)
		close(ch)
	}
}

func (r *Recorder) tell(u Update) {
	for ch := range r.watchers {
		select {
		case ch <- u:
		default: // too slow to keep up: drop it, it will reconnect and get everything again
			delete(r.watchers, ch)
			close(ch)
		}
	}
}

func (r *Recorder) set(f func(*Status)) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.setLocked(f)
}
func (r *Recorder) setLocked(f func(*Status)) {
	old := r.st
	f(&r.st)
	r.st.Demo = r.demo
	if r.st != old {
		st := r.st
		r.tell(Update{Status: &st})
	}
}

func (r *Recorder) add(kind byte, text string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	now := time.Now()
	if r.run == nil {
		if kind == '#' {
			return // nothing recorded yet, so there is nothing to note
		}
		run, err := createRun(r.dir, r.st.Board+" "+r.st.Port+" "+fmt.Sprint(r.st.Baud), now)
		if err != nil {
			r.setLocked(func(s *Status) { s.Error = err.Error() })
			return
		}
		r.run, r.lines, r.parser = run, nil, Parser{}
		r.tell(Update{NewRun: true})
		r.setLocked(func(s *Status) { s.Run, s.Error = filepath.Base(run.Path), "" })
	}
	l := Line{T: now.Sub(r.run.Start).Milliseconds(), Kind: kind, Text: text}
	if kind == 0 {
		l.Vals = r.parser.Parse(text)
	}
	if err := r.run.Write(l); err != nil {
		r.setLocked(func(s *Status) { s.Error = err.Error() })
	}
	if len(r.lines) >= keepLines {
		r.lines = append(r.lines[:0:0], r.lines[keepLines/4:]...)
	}
	r.lines = append(r.lines, l)
	r.tell(Update{Lines: []Line{l}})
}

func (r *Recorder) closeRun() {
	if r.run != nil {
		r.run.Close()
		r.run = nil
	}
	r.setLocked(func(s *Status) { s.Run = "" })
}

// NewRun ends the current run. The next line starts a new one.
func (r *Recorder) NewRun() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.closeRun()
}

func (r *Recorder) Rename(name, label string) (string, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	live := r.run != nil && filepath.Base(r.run.Path) == name
	if live { // Windows will not rename an open file
		r.run.Close()
	}
	to, err := renameRun(r.dir, name, label)
	if live {
		if err == nil {
			r.run.Path = filepath.Join(r.dir, to)
		}
		f, e := os.OpenFile(r.run.Path, os.O_APPEND|os.O_WRONLY, 0o644)
		if e != nil {
			r.run = nil
			return to, errors.Join(err, e)
		}
		r.run.f = f
		r.run.w.Reset(f)
		r.setLocked(func(s *Status) { s.Run = filepath.Base(r.run.Path) })
	}
	return to, err
}

func (r *Recorder) Dir() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.dir
}

func (r *Recorder) Connect(port string, baud int) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.wantPort, r.wantBaud, r.redo, r.paused = port, baud, true, false
}

// Free lets go of the port, so that another program can upload to the board.
func (r *Recorder) Free(free bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.paused = free
}

func (r *Recorder) Send(text string) error {
	r.mu.Lock()
	p := r.port
	r.mu.Unlock()
	if p == nil {
		return errors.New("no board connected")
	}
	if _, err := p.Write([]byte(text + "\n")); err != nil {
		return err
	}
	r.add('<', text)
	return nil
}

// Flush writes what is still in memory to the file.
func (r *Recorder) Flush() {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.run != nil {
		r.run.w.Flush()
	}
}

func (r *Recorder) Stop() {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.run != nil {
		r.run.Close()
		r.run = nil
	}
}

func (r *Recorder) interrupted() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.paused || r.redo
}

// Run connects, records, and connects again when the board comes back. It never returns.
func (r *Recorder) Run() {
	go func() {
		for range time.Tick(time.Second) {
			r.Flush()
		}
	}()
	for {
		r.mu.Lock()
		paused, want, wantBaud, demo := r.paused, r.wantPort, r.wantBaud, r.demo
		r.redo = false
		r.mu.Unlock()
		if paused {
			r.set(func(s *Status) { s.State = "free" })
			time.Sleep(200 * time.Millisecond)
			continue
		}
		var info *PortInfo
		if demo {
			info = &PortInfo{Name: "demo", Board: "Pretend board"}
		} else {
			ports := listPorts()
			info = bestPort(ports)
			if want != "" {
				info = &PortInfo{Name: want} // try it even if the system does not list it
				for i := range ports {
					if strings.EqualFold(ports[i].Name, want) {
						info = &ports[i]
					}
				}
			}
		}
		if info == nil {
			r.set(func(s *Status) { *s = Status{State: "waiting", Run: s.Run, Port: want} })
			time.Sleep(700 * time.Millisecond)
			continue
		}
		if err := r.session(*info, wantBaud, demo); err != nil {
			state := "waiting"
			var pe *serial.PortError
			if errors.As(err, &pe) && (pe.Code() == serial.PortBusy || pe.Code() == serial.PermissionDenied) {
				state = "busy"
			}
			r.set(func(s *Status) { *s = Status{State: state, Run: s.Run, Port: info.Name, Board: info.Board} })
			time.Sleep(700 * time.Millisecond)
		}
	}
}

// session records from one connection until it breaks or the settings change.
func (r *Recorder) session(info PortInfo, baud int, demo bool) error {
	var p Port
	if demo {
		p = newDemoBoard()
	} else {
		first := baud
		if first == 0 {
			first = bauds[0]
		}
		sp, err := serial.Open(info.Name, &serial.Mode{BaudRate: first})
		if err != nil {
			return err
		}
		sp.SetReadTimeout(100 * time.Millisecond)
		p = sp
	}
	defer p.Close()

	var early []byte
	auto := baud == 0 && !demo
	if demo {
		baud = 115200
	}
	for {
		if auto {
			r.mu.Lock()
			guess := r.lastBaud[info.Name]
			r.mu.Unlock()
			var err error
			baud, early, err = findBaud(p, guess, r.interrupted, func(b int) {
				r.set(func(s *Status) {
					*s = Status{State: "detecting", Port: info.Name, Board: info.Board, Baud: b, Run: s.Run}
				})
			})
			if err != nil || baud == 0 {
				return err
			}
		}
		r.mu.Lock()
		r.port = p
		r.lastBaud[info.Name] = baud
		r.mu.Unlock()
		r.set(func(s *Status) {
			*s = Status{State: "recording", Port: info.Name, Board: info.Board, Baud: baud, Run: s.Run}
		})
		r.add('#', fmt.Sprintf("connected to %s at %d", info.Name, baud))
		garbled, err := r.read(p, early, auto)
		r.mu.Lock()
		r.port = nil
		r.mu.Unlock()
		if !garbled {
			if !demo || err != nil {
				r.add('#', "disconnected")
			}
			return err
		}
		r.add('#', "the text turned to garbage, looking for the new speed")
		early = nil
	}
}

// read turns bytes into lines. garbled=true means that the board now talks at another speed.
func (r *Recorder) read(p Port, buf []byte, auto bool) (garbled bool, err error) {
	chunk := make([]byte, 256) // small, because some drivers wait until it is full
	var recent []byte
	last := time.Now()
	for {
		for {
			i := indexBreak(buf)
			if i < 0 && len(buf) < 4096 {
				break
			}
			if i < 0 {
				i = len(buf)
			}
			r.line(buf[:i])
			if i < len(buf) {
				i++
			}
			buf = buf[i:]
		}
		// a prompt without a line end, such as "Enter a number: "
		if len(buf) > 0 && time.Since(last) > time.Second {
			r.line(buf)
			buf = nil
		}
		if r.interrupted() {
			r.line(buf)
			return false, nil
		}
		n, err := p.Read(chunk)
		if err != nil {
			r.line(buf)
			return false, err
		}
		if n == 0 {
			continue
		}
		last = time.Now()
		buf = append(buf, chunk[:n]...)
		if auto {
			recent = append(recent, chunk[:n]...)
			if len(recent) >= 600 {
				if readable(recent) < 0.7 {
					return true, nil
				}
				recent = recent[:0]
			}
		}
	}
}

func indexBreak(b []byte) int {
	for i, c := range b {
		if c == '\n' {
			return i
		}
	}
	return -1
}

func (r *Recorder) line(b []byte) {
	s := strings.ToValidUTF8(string(b), "\uFFFD")
	s = ansi.ReplaceAllString(s, "")
	s = strings.Map(func(c rune) rune {
		if c < ' ' && c != '\t' {
			return -1
		}
		return c
	}, s)
	if s = strings.TrimRight(s, " \t"); s != "" {
		r.add(0, s)
	}
}
