// boardlog is a flight recorder for microcontroller boards.
package main

import (
	"bufio"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

var version = "dev"

const usage = `boardlog records everything your board prints, and shows it as a graph.

  boardlog                    open the window
  boardlog watch              record in the terminal; type a line to send it to the board
  boardlog ports              list the serial ports
  boardlog runs               list the recorded runs
  boardlog csv 1              print run 1 as CSV (1 is the newest); add "> file.csv" to save it
  boardlog compare 1 2        compare the numbers of two runs

Options for the window and for watch:
  --port COM3                 use this port instead of finding it
  --baud 115200               use this speed instead of finding it
  --demo                      use a pretend board
  --no-window                 only print the address of the window

Runs are plain text files in %s
`

func main() {
	home, _ := os.UserHomeDir()
	dir := filepath.Join(home, "boardlog")
	args := os.Args[1:]
	cmd := ""
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		cmd, args = args[0], args[1:]
	}
	fl := flag.NewFlagSet("boardlog", flag.ExitOnError)
	fl.Usage = func() { fmt.Printf(usage, dir) }
	port := fl.String("port", "", "")
	baud := fl.Int("baud", 0, "")
	demo := fl.Bool("demo", false, "")
	noWindow := fl.Bool("no-window", false, "")
	fl.StringVar(&dir, "dir", dir, "")
	showVersion := fl.Bool("version", false, "")
	var pos []string // options may come before or after the runs
	for fl.Parse(args); fl.NArg() > 0; fl.Parse(args) {
		pos, args = append(pos, fl.Arg(0)), fl.Args()[1:]
	}
	arg := func(i int) string {
		if i < len(pos) {
			return pos[i]
		}
		return ""
	}
	if *showVersion {
		fmt.Println("boardlog", version)
		return
	}
	var err error
	switch cmd {
	case "":
		err = window(newRecorder(dir, *port, *baud, *demo), *noWindow)
	case "watch":
		err = watch(newRecorder(dir, *port, *baud, *demo))
	case "ports":
		printPorts()
	case "runs":
		for i, r := range listRuns(dir) {
			fmt.Printf("%3d  %s  %8s  %s\n", i+1, r.Start.Format("2006-01-02 15:04"), time.Duration(r.Seconds)*time.Second, r.Label)
		}
	case "csv":
		var lines []Line
		if _, lines, err = pick(dir, arg(0)); err == nil {
			err = writeCSV(os.Stdout, lines)
		}
	case "compare":
		err = compare(dir, arg(0), arg(1))
	default:
		fl.Usage()
		if cmd != "help" {
			os.Exit(2)
		}
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "boardlog:", err)
		os.Exit(1)
	}
}

func window(r *Recorder, only bool) error {
	url, gone, err := serve(r)
	if err != nil {
		return err
	}
	go r.Run()
	defer r.Stop()
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt)
	fmt.Println("The window is at", url)
	if !only {
		if err := openWindow(url); err != nil {
			fmt.Println("Could not open it by itself. Open that address in a browser.")
		}
		fmt.Println("Recording stops when you close the window.")
	} else {
		gone = nil
	}
	select {
	case <-gone:
	case <-stop:
	}
	return nil
}

func watch(r *Recorder) error {
	_, _, ch := r.Watch()
	go r.Run()
	go func() {
		in := bufio.NewScanner(os.Stdin)
		for in.Scan() {
			if err := r.Send(in.Text()); err != nil {
				fmt.Fprintln(os.Stderr, "not sent:", err)
			}
		}
	}()
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt)
	var all []Line
	run, state := "", ""
	for {
		select {
		case u := <-ch:
			if s := u.Status; s != nil {
				if s.Run != "" {
					run = s.Run
				}
				if s.State != state {
					state = s.State
					switch state {
					case "waiting":
						fmt.Fprintln(os.Stderr, "Plug in a board.")
					case "busy":
						fmt.Fprintf(os.Stderr, "%s is in use by another program. Close it there.\n", s.Port)
					case "detecting":
						fmt.Fprintf(os.Stderr, "%s %s: finding the speed...\n", s.Port, s.Board)
					case "recording":
						fmt.Fprintf(os.Stderr, "Recording %s at %d. Ctrl+C stops.\n", s.Port, s.Baud)
					}
				}
				if s.Error != "" {
					fmt.Fprintln(os.Stderr, "Cannot save:", s.Error)
				}
			}
			for _, l := range u.Lines {
				if l.Kind == '#' {
					continue
				}
				all = append(all, l)
				mark := " "
				if l.Kind == '<' {
					mark = "<"
				}
				fmt.Printf("%9.3f %s %s\n", float64(l.T)/1000, mark, l.Text)
				if e := findEvent(l.Text); e != nil && l.Kind == 0 {
					fmt.Fprintln(os.Stderr, "          ! "+e.EN)
				}
			}
		case <-stop:
			dir := r.Dir()
			r.Stop()
			fmt.Fprintln(os.Stderr)
			for _, s := range stats(all) {
				fmt.Fprintf(os.Stderr, "  %-20s average %-10s lowest %-10s highest %s\n", s.Name, short(s.Avg()), short(s.Min), short(s.Max))
			}
			if run != "" {
				fmt.Fprintln(os.Stderr, "Saved in", filepath.Join(dir, run))
			}
			return nil
		}
	}
}

func printPorts() {
	ports := listPorts()
	best := bestPort(ports)
	for i := range ports {
		mark := " "
		if best == &ports[i] {
			mark = "*"
		}
		fmt.Printf("%s %-14s %s\n", mark, ports[i].Name, ports[i].Board)
	}
	if len(ports) == 0 {
		fmt.Println("No serial ports. If a board is plugged in, try another USB cable: some only charge.")
	}
}

func short(v float64) string { return strconv.FormatFloat(v, 'g', 5, 64) }

// pick finds a run by its number (1 is the newest) or by a part of its name.
func pick(dir, which string) (RunInfo, []Line, error) {
	runs := listRuns(dir)
	if which == "" {
		which = "1"
	}
	n, err := strconv.Atoi(which)
	for i, r := range runs {
		if (err == nil && i+1 == n) || (err != nil && strings.Contains(r.Name, which)) {
			lines, err := loadRun(dir, r.Name)
			return r, lines, err
		}
	}
	return RunInfo{}, nil, fmt.Errorf("no run %q in %s", which, dir)
}

func compare(dir, a, b string) error {
	if a == "" {
		a = "1"
	}
	if b == "" {
		b = "2"
	}
	ra, la, err := pick(dir, a)
	if err != nil {
		return err
	}
	rb, lb, err := pick(dir, b)
	if err != nil {
		return err
	}
	// a longer run would have other averages just because it is longer
	if len(la) > 0 && len(lb) > 0 {
		end := min(la[len(la)-1].T, lb[len(lb)-1].T)
		la, lb = upTo(la, end), upTo(lb, end)
		fmt.Printf("The first %.1f s, the length of the shorter run.\n\n", float64(end)/1000)
	}
	fmt.Printf("A  %s\nB  %s\n\n%-20s %12s %12s %9s   %-22s %s\n", ra.Name, rb.Name, "", "A average", "B average", "change", "A lowest..highest", "B lowest..highest")
	other := map[string]Stat{}
	for _, s := range stats(lb) {
		other[s.Name] = s
	}
	for _, s := range stats(la) {
		o, ok := other[s.Name]
		if !ok {
			fmt.Printf("%-20s %12s %12s\n", s.Name, short(s.Avg()), "-")
			continue
		}
		change := ""
		if s.Avg() != 0 {
			change = fmt.Sprintf("%+.1f%%", 100*(o.Avg()-s.Avg())/abs(s.Avg()))
		}
		fmt.Printf("%-20s %12s %12s %9s   %-22s %s\n", s.Name, short(s.Avg()), short(o.Avg()), change, short(s.Min)+".."+short(s.Max), short(o.Min)+".."+short(o.Max))
	}
	return nil
}

func upTo(lines []Line, end int64) []Line {
	for len(lines) > 0 && lines[len(lines)-1].T > end {
		lines = lines[:len(lines)-1]
	}
	return lines
}

func abs(f float64) float64 {
	if f < 0 {
		return -f
	}
	return f
}
