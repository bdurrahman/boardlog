package main

import (
	"crypto/rand"
	"embed"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io/fs"
	"net"
	"net/http"
	"strings"
	"sync/atomic"
	"time"
)

//go:embed web
var web embed.FS

// serve starts the window's server on this computer only. Every request for data needs the key,
// so another web page open in the browser cannot read the board or send to it.
func serve(r *Recorder) (url string, gone <-chan struct{}, err error) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return "", nil, err
	}
	b := make([]byte, 16)
	rand.Read(b)
	key := hex.EncodeToString(b)

	mux := http.NewServeMux()
	files, _ := fs.Sub(web, "web")
	mux.Handle("/", http.FileServerFS(files))

	api := func(path string, h func(w http.ResponseWriter, q *http.Request) (any, error)) {
		mux.HandleFunc(path, func(w http.ResponseWriter, q *http.Request) {
			if q.URL.Query().Get("key") != key {
				http.Error(w, "wrong key", http.StatusForbidden)
				return
			}
			out, err := h(w, q)
			if err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
			} else if out != nil {
				w.Header().Set("Content-Type", "application/json")
				json.NewEncoder(w).Encode(out)
			}
		})
	}
	type ask struct {
		Port, Text, Run, Label string
		Baud                   int
		Free                   bool
	}
	post := func(path string, h func(a ask) (any, error)) {
		api("POST "+path, func(_ http.ResponseWriter, q *http.Request) (any, error) {
			var a ask
			if err := json.NewDecoder(q.Body).Decode(&a); err != nil {
				return nil, err
			}
			out, err := h(a)
			if out == nil {
				out = true
			}
			return out, err
		})
	}
	var open atomic.Int32
	left := make(chan struct{}, 1)
	api("GET /api/live", func(w http.ResponseWriter, q *http.Request) (any, error) {
		open.Add(1)
		defer func() {
			if open.Add(-1) == 0 {
				time.AfterFunc(4*time.Second, func() { // a reload comes back within this time
					if open.Load() == 0 {
						select {
						case left <- struct{}{}:
						default:
						}
					}
				})
			}
		}()
		live(w, q, r)
		return nil, nil
	})
	api("GET /api/ports", func(http.ResponseWriter, *http.Request) (any, error) {
		p := listPorts()
		if p == nil {
			p = []PortInfo{}
		}
		return p, nil
	})
	api("GET /api/runs", func(http.ResponseWriter, *http.Request) (any, error) { r.Flush(); return listRuns(r.Dir()), nil })
	api("GET /api/run", func(_ http.ResponseWriter, q *http.Request) (any, error) {
		r.Flush()
		lines, err := loadRun(r.Dir(), q.URL.Query().Get("name"))
		return pack(lines), err
	})
	api("GET /api/csv", func(w http.ResponseWriter, q *http.Request) (any, error) {
		r.Flush()
		name := q.URL.Query().Get("name")
		lines, err := loadRun(r.Dir(), name)
		if err != nil {
			return nil, err
		}
		w.Header().Set("Content-Type", "text/csv; charset=utf-8")
		w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s.csv"`, asciiOnly(strings.TrimSuffix(name, ".log"))))
		return nil, writeCSV(w, lines)
	})
	post("/api/connect", func(a ask) (any, error) { r.Connect(a.Port, a.Baud); return nil, nil })
	post("/api/free", func(a ask) (any, error) { r.Free(a.Free); return nil, nil })
	post("/api/new", func(ask) (any, error) { r.NewRun(); return nil, nil })
	post("/api/demo", func(ask) (any, error) { r.StartDemo(); return nil, nil })
	post("/api/send", func(a ask) (any, error) { return nil, r.Send(a.Text) })
	post("/api/rename", func(a ask) (any, error) { return r.Rename(a.Run, a.Label) })

	host := ln.Addr().String()
	go http.Serve(ln, http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		if q.Host != host { // a page that points its own address at this computer
			http.Error(w, "wrong host", http.StatusForbidden)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		mux.ServeHTTP(w, q)
	}))
	return "http://" + host + "/?key=" + key, left, nil
}

func asciiOnly(s string) string {
	return strings.Map(func(c rune) rune {
		if c < ' ' || c > '~' || c == '"' {
			return '_'
		}
		return c
	}, s)
}

// pack makes lines small: [ms, kind, text, [[name, value]...], event]
func pack(lines []Line) [][]any {
	out := make([][]any, 0, len(lines))
	for _, l := range lines {
		vals := make([][2]any, len(l.Vals))
		for i, v := range l.Vals {
			vals[i] = [2]any{v.Name, v.V}
		}
		kind := ""
		if l.Kind != 0 {
			kind = string(rune(l.Kind))
		}
		row := []any{l.T, kind, l.Text, vals}
		if l.Kind == 0 {
			if e := findEvent(l.Text); e != nil {
				row = append(row, e)
			}
		}
		out = append(out, row)
	}
	return out
}

// live streams the status and the lines, in batches, for as long as the window is open.
func live(w http.ResponseWriter, q *http.Request, r *Recorder) {
	w.Header().Set("Content-Type", "text/event-stream")
	flush := w.(http.Flusher)
	send := func(kind string, v any) {
		b, _ := json.Marshal(v)
		fmt.Fprintf(w, "event: %s\ndata: %s\n\n", kind, b)
	}
	st, lines, ch := r.Watch()
	defer r.Unwatch(ch)
	send("newrun", true)
	send("status", st)
	for len(lines) > 0 {
		n := min(len(lines), 5000)
		send("lines", pack(lines[:n]))
		lines = lines[n:]
	}
	flush.Flush()
	tick := time.NewTicker(50 * time.Millisecond)
	defer tick.Stop()
	beat := time.Now()
	var batch []Line
	for {
		select {
		case <-q.Context().Done():
			return
		case u, ok := <-ch:
			if !ok {
				return
			}
			if (u.NewRun || u.Status != nil) && len(batch) > 0 {
				send("lines", pack(batch))
				batch = nil
			}
			if u.NewRun {
				send("newrun", true)
			}
			if u.Status != nil {
				send("status", u.Status)
			}
			if u.NewRun || u.Status != nil {
				flush.Flush()
			}
			batch = append(batch, u.Lines...)
		case <-tick.C:
			if len(batch) > 0 {
				send("lines", pack(batch))
				batch = batch[:0]
			} else if time.Since(beat) > 2*time.Second {
				fmt.Fprint(w, ": still here\n\n") // notices a closed window
			} else {
				continue
			}
			beat = time.Now()
			flush.Flush()
		}
	}
}
