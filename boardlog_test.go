package main

import (
	"bytes"
	"errors"
	"fmt"
	"math/rand"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"go.bug.st/serial"
)

// ---- finding the speed

// misread puts text on a simulated wire at one speed and samples it at another, like a real UART:
// 1 start bit, 8 data bits (lowest first), 1 stop bit.
func misread(text string, sent, read int, gap float64) []byte {
	var edges []bool
	for range int(5 + rand.Float64()*20) {
		edges = append(edges, true)
	}
	for _, c := range []byte(text) {
		edges = append(edges, false)
		for i := range 8 {
			edges = append(edges, c>>i&1 == 1)
		}
		edges = append(edges, true)
		if c == '\n' {
			for range int(gap) {
				edges = append(edges, true)
			}
		}
	}
	at := func(t float64) bool { // t in seconds
		i := int(t * float64(sent))
		return i >= len(edges) || edges[i]
	}
	end, bit := float64(len(edges))/float64(sent), 1/float64(read)
	var out []byte
	for t := 0.0; t < end; {
		if at(t) { // idle: look for the start bit
			t += bit / 16
			continue
		}
		var c byte
		for i := range 8 {
			if at(t + bit*(1.5+float64(i))) {
				c |= 1 << i
			}
		}
		out = append(out, c)
		t += bit * 9.5
		for t < end && !at(t) && !at(t-bit/2) { // no stop bit: wait for the line to go idle
			t += bit / 16
		}
	}
	return out
}

var samples = map[string]string{
	"numbers":    strings.Repeat("23.51,40.2,1013\r\n", 40),
	"one number": strings.Repeat("512\r\n498\r\n530\r\n", 40),
	"names":      strings.Repeat("temp:23.5 hum:40.1\r\n", 40),
	"log":        strings.Repeat("I (1234) wifi: connected, rssi -61\r\n", 20),
	"turkish":    strings.Repeat("sıcaklık: 23.5 °C, nem: 40\r\n", 25),
}

func TestWrongSpeedNeverLooksLikeText(t *testing.T) {
	for name, text := range samples {
		for _, sent := range bauds {
			if got := misread(text, sent, sent, 10); !strings.HasSuffix(text, string(got[len(got)-30:])) {
				t.Fatalf("the simulated wire is broken at %d: %q", sent, got)
			}
			for _, read := range bauds {
				got := misread(text, sent, read, 10)
				ok := false
				for n := 1; n <= len(got); n++ { // bytes trickle in
					if v := verdict(got[:n]); v != 0 {
						ok = v > 0
						break
					}
				}
				if twin[read] == sent {
					continue // findBaud settles these, see TestFindBaud
				}
				if ok != (sent == read) {
					t.Errorf("%s sent at %d, read at %d: accepted=%v %q", name, sent, read, ok, got[:min(60, len(got))])
				}
			}
		}
	}
}

// wire is a board that prints at a fixed speed, whatever speed the computer listens at.
type wire struct {
	sent, read int
	text       string
}

func (w *wire) Read(p []byte) (int, error) {
	time.Sleep(time.Millisecond)
	return copy(p, misread(w.text, w.sent, w.read, 10)), nil
}
func (w *wire) Write(p []byte) (int, error)  { return len(p), nil }
func (w *wire) Close() error                 { return nil }
func (w *wire) ResetInputBuffer() error      { return nil }
func (w *wire) SetMode(m *serial.Mode) error { w.read = m.BaudRate; return nil }

func TestFindBaud(t *testing.T) {
	for _, sent := range bauds {
		for _, guess := range []int{0, 9600, 250000, 1000000} {
			if got, _, err := findBaud(&wire{sent: sent, text: samples["turkish"]}, guess, func() bool { return false }, func(int) {}); got != sent {
				t.Errorf("sent at %d, first guess %d: got %d, %v", sent, guess, got, err)
			}
		}
		got, early, err := findBaud(&wire{sent: sent, text: "temp:23.5 hum:40.1\r\ntemp:23.6 hum:40.0\r\n"}, 0, func() bool { return false }, func(int) {})
		if err != nil || got != sent || !bytes.Contains(early, []byte("temp:23.6")) {
			t.Errorf("sent at %d: got %d, %q, %v", sent, got, early, err)
		}
	}
}

// ---- reading numbers

func TestParse(t *testing.T) {
	v := func(a ...any) (out []Value) {
		for i := 0; i < len(a); i += 2 {
			out = append(out, Value{a[i].(string), a[i+1].(float64)})
		}
		return
	}
	for _, c := range []struct {
		lines string // only the last line is checked
		want  []Value
	}{
		{"23.5", v("value", 23.5)},
		{"-1e3", v("value", -1000.0)},
		{"1, 2.5,-3", v("value 1", 1.0, "value 2", 2.5, "value 3", -3.0)},
		{"1\t2", v("value 1", 1.0, "value 2", 2.0)},
		{"temp,hum\n23.5,40", v("temp", 23.5, "hum", 40.0)},
		{"# time ax ay\n1 2 3", v("time", 1.0, "ax", 2.0, "ay", 3.0)},
		{"temp:23.5 hum:40", v("temp", 23.5, "hum", 40.0)},
		{"temp=23.5,hum=40", v("temp", 23.5, "hum", 40.0)},
		{"Temperature: 23.5 C  Humidity: 40 %", v("Temperature", 23.5, "Humidity", 40.0)},
		{"Temp: 23.5°C, Nem: 40", v("Temp", 23.5, "Nem", 40.0)},
		{"sıcaklık: 23.5", v("sıcaklık", 23.5)},
		{">temp:1700000000:23.5|g", v("temp", 23.5)},
		{">temp:23.5", v("temp", 23.5)},
		{`{"t":1,"imu":{"x":0.5},"ok":true}`, v("imu.x", 0.5, "t", 1.0)},
		{"hello world", nil},
		{"IP: 192.168.1.5", nil},
		{"time: 12:30:45", nil},
		{"addr = 0x3fff", nil},
		{"", nil},
		{"nan", nil},
	} {
		var p Parser
		var got []Value
		for _, l := range strings.Split(c.lines, "\n") {
			got = p.Parse(l)
		}
		if len(got)+len(c.want) > 0 && !reflect.DeepEqual(got, c.want) {
			t.Errorf("%q: got %v, want %v", c.lines, got, c.want)
		}
	}
}

func TestEvents(t *testing.T) {
	for line, want := range map[string]string{
		"Brownout detector was triggered": "supply voltage",
		"Guru Meditation Error: Core  1 panic'ed (LoadProhibited). Exception was unhandled.": "address",
		"Guru Meditation Error: Core  0 panic'ed (IntegerDivideByZero).":                     "division",
		"rst:0x8 (TG1WDT_SYS_RESET),boot:0x13":                                               "Watchdog",
		"rst:0x1 (POWERON_RESET),boot:0x13":                                                  "restarted",
		"HardFault_Handler":                                                                  "crashed",
	} {
		if e := findEvent(line); e == nil || !strings.Contains(e.EN, want) {
			t.Errorf("%q: %v", line, e)
		}
	}
	if e := findEvent("temp:23.5 state:ok"); e != nil {
		t.Error("a normal line is not an event:", e)
	}
}

// ---- files

func TestRunFile(t *testing.T) {
	dir := t.TempDir()
	start := time.Date(2026, 12, 22, 13, 40, 0, 0, time.Local)
	for range 2 {
		r, err := createRun(dir, "Test COM3 115200", start)
		if err != nil {
			t.Fatal(err)
		}
		r.Write(Line{T: 0, Text: "x:1"})
		r.Write(Line{T: 500, Kind: '<', Text: "go"})
		r.Write(Line{T: 700, Kind: '#', Text: "disconnected"})
		r.Write(Line{T: 1000, Text: "x:2 # not a note"})
		r.Write(Line{T: 61000, Text: "x:3"})
		r.Close()
	}
	runs := listRuns(dir)
	if len(runs) != 2 || runs[0].Seconds != 61 {
		t.Fatal(runs)
	}
	name, err := renameRun(dir, runs[0].Name, ` new: "pid"/v2 `)
	if err != nil || !strings.HasSuffix(name, " new pid v2.log") {
		t.Fatal(name, err)
	}
	if name, err = renameRun(dir, name, "ölçüm"); err != nil || !strings.HasSuffix(name, "00 ölçüm.log") && !strings.HasSuffix(name, "-2 ölçüm.log") {
		t.Fatal(name, err)
	}
	lines, err := loadRun(dir, name)
	if err != nil || len(lines) != 5 || lines[1].Kind != '<' || lines[3].Text != "x:2 # not a note" {
		t.Fatal(lines, err)
	}
	var csv bytes.Buffer
	writeCSV(&csv, lines)
	if csv.String() != "time_s,x\n0.000,1\n1.000,2\n61.000,3\n" {
		t.Fatalf("%q", csv.String())
	}
	for _, bad := range []string{"../secret.log", "/etc/passwd", "2026-12-22_13-40-00/../../x.log"} {
		if _, err := loadRun(dir, bad); err == nil {
			t.Error("opened", bad)
		}
	}
}

// ---- the whole recorder, on a port that can be unplugged

type fakePort struct {
	mu   sync.Mutex
	data chan string
	gone bool
}

func (f *fakePort) Read(p []byte) (int, error) {
	select {
	case s, ok := <-f.data:
		if !ok {
			return 0, errors.New("unplugged")
		}
		return copy(p, s), nil
	case <-time.After(10 * time.Millisecond):
		return 0, nil
	}
}
func (f *fakePort) Write(p []byte) (int, error) { return len(p), nil }
func (f *fakePort) Close() error                { return nil }

func TestReadKeepsEveryLine(t *testing.T) {
	dir := t.TempDir()
	r := newRecorder(dir, "", 0, false)
	f := &fakePort{data: make(chan string, 10)}
	go func() {
		f.data <- "half a li"
		f.data <- "ne\r\nx:1\r\n\r\n\x1b[32mx:2\x1b[0m\n"
		f.data <- "bad \xff byte\n"
		f.data <- "last words"
		close(f.data)
	}()
	garbled, err := r.read(portWithModes{f}, nil, true)
	if garbled || err == nil {
		t.Fatal(garbled, err)
	}
	r.Stop()
	lines, _ := loadRun(dir, listRuns(dir)[0].Name)
	var got []string
	for _, l := range lines {
		got = append(got, l.Text)
	}
	want := []string{"half a line", "x:1", "x:2", "bad \uFFFD byte", "last words"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("%q", got)
	}
}

type portWithModes struct{ *fakePort }

func (portWithModes) SetMode(*serial.Mode) error { return nil }
func (portWithModes) ResetInputBuffer() error    { return nil }

func TestRenameWhileRecording(t *testing.T) {
	dir := t.TempDir()
	r := newRecorder(dir, "", 0, false)
	r.add(0, "x:1")
	name, err := r.Rename(filepath.Base(r.run.Path), "first try")
	if err != nil {
		t.Fatal(err)
	}
	r.add(0, "x:2")
	r.Stop()
	lines, err := loadRun(dir, name)
	if err != nil || len(lines) != 2 {
		t.Fatal(lines, err)
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 1 {
		t.Fatal(entries)
	}
}

func TestCutOffLineIsLeftOut(t *testing.T) {
	dir := t.TempDir()
	name := "2026-12-22_13-40-00.log"
	os.WriteFile(filepath.Join(dir, name), []byte("# boardlog run\n0\tx:1234\n50\tx:12"), 0o644)
	if lines, err := loadRun(dir, name); err != nil || len(lines) != 1 {
		t.Fatal(lines, err)
	}
}

func TestStrayNumbersAreNotSeries(t *testing.T) {
	var p Parser
	var lines []Line
	for i := range 10 {
		lines = append(lines, Line{Vals: p.Parse(fmt.Sprintf("x:%d", i))})
	}
	lines = append(lines, Line{Vals: p.Parse("free heap: 1234")})
	if s := stats(lines); len(s) != 1 || s[0].Avg() != 4.5 || s[0].Max != 9 {
		t.Fatal(s)
	}
}
