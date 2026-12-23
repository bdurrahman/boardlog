package main

import (
	"encoding/json"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// Value is one named number found in a line.
type Value struct {
	Name string
	V    float64
}

// Parser finds the numbers in whatever a board prints. It remembers the last header line, so that
// "temp,hum" followed by "23.5,40" gets proper names.
type Parser struct{ header []string }

const number = `[-+]?(?:\d+\.?\d*|\.\d+)(?:[eE][-+]?\d+)?`

var (
	ansi    = regexp.MustCompile(`\x1b\[[0-9;?]*[A-Za-z]`)
	pair    = regexp.MustCompile(`(\p{L}[\p{L}\d_ .%°/\-\[\]]*?)\s*[:=]\s*(` + number + `)`)
	onlyNum = regexp.MustCompile(`^` + number + `$`)
	fields  = regexp.MustCompile(`\s*[,;\t]\s*|\s+`)
	word    = regexp.MustCompile(`^[\p{L}_][\p{L}\d_.%°/()\[\]\-]*$`)
	units   = map[string]bool{"c": true, "f": true, "k": true, "v": true, "mv": true, "a": true, "ma": true, "ua": true, "w": true, "mw": true, "m": true, "cm": true, "mm": true, "km": true, "s": true, "ms": true, "us": true, "hz": true, "khz": true, "mhz": true, "pa": true, "hpa": true, "kpa": true, "bar": true, "rpm": true, "deg": true, "°c": true, "°f": true, "°": true, "g": true, "kg": true, "lux": true, "lx": true, "ppm": true, "db": true, "dbm": true, "%": true, "m/s": true, "rad/s": true, "deg/s": true, "dps": true}
)

func (p *Parser) Parse(line string) []Value {
	line = strings.TrimSpace(line)
	if line == "" || !strings.ContainsAny(line, "0123456789") {
		p.header = headerNames(line)
		return nil
	}
	if line[0] == '{' {
		if v := parseJSON(line); v != nil {
			return v
		}
	}
	// 1. nothing but numbers: "12, 34.5, 7"
	var parts []string
	var nums []Value
	if !strings.ContainsAny(line, ":=") {
		parts = fields.Split(strings.Trim(line, ",; \t"), -1)
	}
	for i, s := range parts {
		if !onlyNum.MatchString(s) {
			nums = nil
			break
		}
		f, err := strconv.ParseFloat(s, 64)
		if err != nil {
			nums = nil
			break
		}
		name := "value"
		if len(p.header) == len(parts) {
			name = p.header[i]
		} else if len(parts) > 1 {
			name = "value " + strconv.Itoa(i+1)
		}
		nums = append(nums, Value{name, f})
	}
	if nums != nil {
		return nums
	}
	// 2. named numbers: "temp: 23.5 C, hum=40", and Teleplot's ">temp:1700000000:23.5"
	if line[0] == '>' {
		if s := strings.Split(strings.SplitN(line[1:], "|", 2)[0], ":"); len(s) == 3 {
			line = s[0] + ":" + s[2]
		} else {
			line = line[1:]
		}
	}
	var out []Value
	seen := map[string]bool{}
	for _, m := range pair.FindAllStringSubmatchIndex(line, -1) {
		// "0x1F", "192.168.1.5", "12:30:45" and "1.2.3" are not measurements
		if rest := line[m[5]:]; rest != "" {
			if strings.ContainsRune("xX:", rune(rest[0])) || (rest[0] == '.' && len(rest) > 1 && rest[1] >= '0' && rest[1] <= '9') {
				continue
			}
		}
		name := cleanName(line[m[2]:m[3]])
		f, err := strconv.ParseFloat(line[m[4]:m[5]], 64)
		if err != nil || name == "" || seen[name] {
			continue
		}
		seen[name] = true
		out = append(out, Value{name, f})
	}
	return out
}

// "C Hum" -> "Hum": the unit of the previous value sticks to the next name
func cleanName(s string) string {
	w := strings.Fields(s)
	for len(w) > 1 && units[strings.ToLower(w[0])] {
		w = w[1:]
	}
	if len(w) > 3 {
		w = w[len(w)-3:]
	}
	return strings.Trim(strings.Join(w, " "), "-. ")
}

func headerNames(line string) []string {
	w := fields.Split(strings.Trim(line, "#,; \t"), -1)
	if len(w) < 2 || len(w) > 32 {
		return nil
	}
	for _, s := range w {
		if !word.MatchString(s) {
			return nil
		}
	}
	return w
}

func parseJSON(line string) []Value {
	var m map[string]any
	if json.Unmarshal([]byte(line), &m) != nil {
		return nil
	}
	out := []Value{}
	var walk func(prefix string, m map[string]any)
	walk = func(prefix string, m map[string]any) {
		keys := make([]string, 0, len(m))
		for k := range m {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			switch v := m[k].(type) {
			case float64:
				out = append(out, Value{prefix + k, v})
			case map[string]any:
				walk(prefix+k+".", v)
			}
		}
	}
	walk("", m)
	return out
}
