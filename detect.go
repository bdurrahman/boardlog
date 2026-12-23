package main

import (
	"io"
	"time"
	"unicode/utf8"

	"go.bug.st/serial"
	"go.bug.st/serial/enumerator"
)

// Speeds in the order they are tried: the common ones first.
var bauds = []int{115200, 9600, 57600, 38400, 19200, 230400, 460800, 921600, 74880, 250000, 500000, 1000000, 2000000, 1500000, 4800, 2400, 1200}

// Port is what the recorder needs from a serial port. The demo board implements it too.
type Port interface {
	io.ReadWriteCloser
	SetMode(*serial.Mode) error
	ResetInputBuffer() error
}

// readable returns the share of bytes that look like text a person would print.
func readable(b []byte) float64 {
	if len(b) == 0 {
		return 0
	}
	good := 0
	for i := 0; i < len(b); {
		c := b[i]
		switch {
		case c >= 0x20 && c < 0x7f, c == '\n', c == '\r', c == '\t', c == 0x1b:
			good++
			i++
		case c >= 0xc2:
			if r, n := utf8.DecodeRune(b[i:]); r != utf8.RuneError {
				good += n
				i += n
			} else {
				i++
			}
		default:
			i++
		}
	}
	return float64(good) / float64(len(b))
}

// hasLines reports whether there are line ends with something between them.
func hasLines(b []byte) bool {
	ends, blank := 0, 0
	for _, c := range b {
		if c == '\n' || c == '\r' {
			ends++
		}
		if c <= ' ' {
			blank++
		}
	}
	return ends > 0 && blank*4 <= len(b)*3
}

// whole cuts off characters that are only half there at either end.
func whole(b []byte) []byte {
	for i := 0; i < 3 && len(b) > 0 && b[0]&0xc0 == 0x80; i++ {
		b = b[1:]
	}
	for i := 1; i <= 3 && i <= len(b); i++ {
		if c := b[len(b)-i]; c >= 0xc2 {
			if !utf8.FullRune(b[len(b)-i:]) {
				b = b[:len(b)-i]
			}
			break
		}
	}
	return b
}

// These speeds are so close that text sent at the second still looks like text at the first,
// only with the wrong letters. The other way round it does not, so the second decides.
var twin = map[int]int{250000: 230400, 500000: 460800, 1000000: 921600}

// verdict judges what arrived at one speed: 1 it is text, -1 it is not, 0 more is needed.
func verdict(b []byte) int {
	if len(b) > 2 {
		b = b[2:] // reading may have started in the middle of a byte
	}
	b = whole(b)
	s := readable(b)
	switch {
	case len(b) >= 6 && s < 0.6, len(b) >= 16 && s < 0.93:
		return -1
	case len(b) >= 24 && s >= 0.97 && hasLines(b):
		return 1
	case len(b) >= 400:
		return -1
	}
	return 0
}

// findBaud tries speeds until the bytes turn into text. It waits as long as the board is silent.
// It returns 0 when told to stop, and the bytes already read so that nothing is lost.
func findBaud(p Port, first int, stop func() bool, tell func(baud int)) (int, []byte, error) {
	order := bauds
	if first > 0 {
		order = append([]int{first}, bauds...)
	}
	var held []byte
	accepted := 0 // waiting for its twin to be ruled out
	for i := 0; ; i++ {
		baud := order[i%len(order)]
		if accepted > 0 {
			baud = twin[accepted]
		}
		if err := p.SetMode(&serial.Mode{BaudRate: baud}); err != nil {
			if i >= len(order) {
				return 0, nil, err // not one speed works: the port is gone
			}
			continue
		}
		p.ResetInputBuffer()
		tell(baud)
		var got []byte
		buf := make([]byte, 64)
		var started time.Time
		for {
			if stop() {
				return 0, nil, nil
			}
			n, err := p.Read(buf)
			if err != nil {
				return 0, nil, err
			}
			if n > 0 && started.IsZero() {
				started = time.Now()
			}
			got = append(got, buf[:n]...)
			v := verdict(got)
			if v > 0 && accepted == 0 && twin[baud] > 0 {
				accepted, held = baud, got
				break
			}
			if v > 0 {
				return baud, got, nil
			}
			if v < 0 && accepted > 0 {
				if err := p.SetMode(&serial.Mode{BaudRate: accepted}); err != nil {
					return 0, nil, err
				}
				p.ResetInputBuffer()
				return accepted, held, nil
			}
			// a slow trickle that is neither text nor clearly garbage: move on after a while
			if v < 0 || (!started.IsZero() && time.Since(started) > 12*time.Second) {
				break
			}
		}
	}
}

// PortInfo describes a port in words.
type PortInfo struct {
	Name  string `json:"name"`
	Board string `json:"board"`
	USB   bool   `json:"usb"`
	known bool
}

var makers = map[string]string{
	"2341": "Arduino", "2A03": "Arduino", "1A86": "USB serial (CH340)", "10C4": "USB serial (CP210x)", "0403": "USB serial (FTDI)",
	"303A": "ESP32 (USB)", "2E8A": "Raspberry Pi Pico", "0483": "STM32", "16C0": "Teensy", "239A": "Adafruit", "1366": "J-Link", "0D28": "micro:bit", "067B": "USB serial (PL2303)",
}

func listPorts() []PortInfo {
	list, err := enumerator.GetDetailedPortsList()
	if err != nil {
		return nil
	}
	var out []PortInfo
	for _, p := range list {
		board, ok := makers[upper(p.VID)]
		if !ok {
			board = p.Product
		}
		out = append(out, PortInfo{Name: p.Name, Board: board, USB: p.IsUSB, known: ok})
	}
	return out
}

func upper(s string) string {
	b := []byte(s)
	for i, c := range b {
		if c >= 'a' && c <= 'z' {
			b[i] = c - 32
		}
	}
	return string(b)
}

// bestPort picks the port that is most likely a board. Built-in and Bluetooth ports are never picked.
func bestPort(ports []PortInfo) *PortInfo {
	var usb *PortInfo
	for i := range ports {
		if ports[i].known {
			return &ports[i]
		}
		if ports[i].USB && usb == nil {
			usb = &ports[i]
		}
	}
	return usb
}
