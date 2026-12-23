package main

import (
	"bufio"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

// A run is one text file: a few "#" lines, then "milliseconds<TAB>text".
// Lines that start with "<" were sent to the board, lines that start with "#" are notes by boardlog.

type Line struct {
	T    int64 // ms since the start of the run
	Kind byte  // 0 from the board, '<' sent to it, '#' note
	Text string
	Vals []Value
}

type RunInfo struct {
	Name    string    `json:"name"`
	Label   string    `json:"label"`
	Start   time.Time `json:"start"`
	Seconds int       `json:"seconds"`
}

const stamp = "2006-01-02_15-04-05"

var runName = regexp.MustCompile(`^(\d{4}-\d\d-\d\d_\d\d-\d\d-\d\d)(?:-\d+)?(?: (.*))?\.log$`)

var notInNames = regexp.MustCompile(`[<>:"/\\|?*\x00-\x1f]`)

type RunFile struct {
	f     *os.File
	w     *bufio.Writer
	Path  string
	Start time.Time
}

func createRun(dir, board string, start time.Time) (*RunFile, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	base := filepath.Join(dir, start.Format(stamp))
	path := base + ".log"
	for i := 2; ; i++ {
		f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
		if err == nil {
			r := &RunFile{f: f, w: bufio.NewWriter(f), Path: path, Start: start}
			fmt.Fprintf(r.w, "# boardlog run\n# start %s\n# board %s\n", start.Format(time.RFC3339), board)
			return r, nil
		}
		if !errors.Is(err, os.ErrExist) {
			return nil, err
		}
		path = fmt.Sprintf("%s-%d.log", base, i)
	}
}

func (r *RunFile) Write(l Line) error {
	kind := ""
	if l.Kind != 0 {
		kind = string(rune(l.Kind))
	}
	_, err := fmt.Fprintf(r.w, "%s%d\t%s\n", kind, l.T, l.Text)
	return err
}

func (r *RunFile) Close() error {
	return errors.Join(r.w.Flush(), r.f.Close())
}

// Rename gives a run a label. The label is part of the file name, so it shows in any file browser.
func renameRun(dir, name, label string) (string, error) {
	m := runName.FindStringSubmatch(name)
	if m == nil {
		return "", errors.New("no such run")
	}
	label = strings.Join(strings.Fields(notInNames.ReplaceAllString(label, " ")), " ")
	if r := []rune(label); len(r) > 60 {
		label = string(r[:60])
	}
	label = strings.TrimRight(label, ". ")
	base := strings.TrimSuffix(name, ".log")
	if m[2] != "" {
		base = strings.TrimSuffix(base, " "+m[2])
	}
	if label != "" {
		base += " " + label
	}
	to := base + ".log"
	if to == name {
		return name, nil
	}
	if _, err := os.Stat(filepath.Join(dir, to)); err == nil {
		return "", errors.New("that name is taken")
	}
	return to, os.Rename(filepath.Join(dir, name), filepath.Join(dir, to))
}

// listRuns returns the runs in a folder, newest first.
func listRuns(dir string) []RunInfo {
	out := []RunInfo{}
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		m := runName.FindStringSubmatch(e.Name())
		info, err := e.Info()
		if m == nil || err != nil {
			continue
		}
		start, err := time.ParseInLocation(stamp, m[1], time.Local)
		if err != nil {
			continue
		}
		out = append(out, RunInfo{Name: e.Name(), Label: m[2], Start: start, Seconds: lastMs(filepath.Join(dir, e.Name()), info.Size()) / 1000})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name > out[j].Name })
	return out
}

// lastMs reads the time of the last line without reading the whole file.
func lastMs(path string, size int64) int {
	f, err := os.Open(path)
	if err != nil {
		return 0
	}
	defer f.Close()
	from := max(0, size-8192)
	b, _ := io.ReadAll(io.NewSectionReader(f, from, size-from))
	lines := strings.Split(strings.TrimRight(string(b), "\n"), "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		if t, _, ok := strings.Cut(strings.TrimLeft(lines[i], "<#"), "\t"); ok {
			if n, err := strconv.Atoi(t); err == nil {
				return n
			}
		}
	}
	return 0
}

func loadRun(dir, name string) ([]Line, error) {
	if runName.FindString(name) == "" || filepath.Base(name) != name {
		return nil, errors.New("no such run")
	}
	f, err := os.Open(filepath.Join(dir, name))
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var out []Line
	var p Parser
	in := bufio.NewReader(f)
	for {
		s, err := in.ReadString('\n')
		if err == io.EOF {
			return out, nil // a last line without an end was cut off while writing: leave it out
		} else if err != nil {
			return out, err
		}
		s = strings.TrimRight(s, "\r\n")
		var l Line
		if s != "" && (s[0] == '<' || s[0] == '#') {
			l.Kind, s = s[0], s[1:]
		}
		ms, text, ok := strings.Cut(s, "\t")
		t, err := strconv.ParseInt(ms, 10, 64)
		if !ok || err != nil {
			continue // the "#" lines at the top
		}
		l.T, l.Text = t, text
		if l.Kind == 0 {
			l.Vals = p.Parse(text)
		}
		out = append(out, l)
	}
}

// ---- numbers of a run

type Stat struct {
	Name          string
	N             int
	Min, Max, Sum float64
}

func (s Stat) Avg() float64 { return s.Sum / float64(s.N) }

// A name seen only once or twice is a stray number in a message, not a measurement.
const minSamples = 3

func stats(lines []Line) []Stat {
	idx := map[string]int{}
	var all []Stat
	for _, l := range lines {
		for _, v := range l.Vals {
			i, ok := idx[v.Name]
			if !ok {
				i = len(all)
				idx[v.Name] = i
				all = append(all, Stat{Name: v.Name, Min: math.Inf(1), Max: math.Inf(-1)})
			}
			s := &all[i]
			s.N++
			s.Sum += v.V
			s.Min = math.Min(s.Min, v.V)
			s.Max = math.Max(s.Max, v.V)
		}
	}
	out := all[:0]
	for _, s := range all {
		if s.N >= minSamples {
			out = append(out, s)
		}
	}
	return out
}

func writeCSV(w io.Writer, lines []Line) error {
	st := stats(lines)
	col := map[string]int{}
	head := []string{"time_s"}
	for i, s := range st {
		col[s.Name] = i + 1
		head = append(head, s.Name)
	}
	c := csv.NewWriter(w)
	c.Write(head)
	for _, l := range lines {
		row := make([]string, len(head))
		any := false
		for _, v := range l.Vals {
			if i, ok := col[v.Name]; ok {
				row[i] = strconv.FormatFloat(v.V, 'g', -1, 64)
				any = true
			}
		}
		if any {
			row[0] = strconv.FormatFloat(float64(l.T)/1000, 'f', 3, 64)
			c.Write(row)
		}
	}
	c.Flush()
	return c.Error()
}
