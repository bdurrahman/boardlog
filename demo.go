package main

import (
	"fmt"
	"math"
	"math/rand"
	"strconv"
	"strings"
	"sync"
	"time"

	"go.bug.st/serial"
)

// motor is a small DC motor with a speed controller, so that there is something to look at without a board.
type motor struct {
	t, rpm, integral, current, temp, kp float64
}

const demoStep = 0.05 // seconds between lines

func newMotor(kp float64) *motor { return &motor{kp: kp, temp: 24} }

func (m *motor) line() string {
	m.t += demoStep
	target := 900.0
	if math.Mod(m.t, 16) > 8 {
		target = 1800
	}
	for i := 0; i < 5; i++ {
		dt := demoStep / 5
		e := target - m.rpm
		m.integral = math.Max(-3000, math.Min(3000, m.integral+e*dt))
		volts := math.Max(0, math.Min(12, 0.0035*m.kp*e+0.011*m.kp*m.integral))
		m.current += ((volts-m.rpm*0.0052)/1.1 - m.current) * dt * 14
		m.rpm += (m.current*900 - m.rpm*0.35) * dt
		m.temp += (math.Abs(m.current)*0.9 - (m.temp-24)*0.06) * dt
	}
	n := func(a float64) float64 { return rand.NormFloat64() * a }
	return fmt.Sprintf("target:%.0f rpm:%.1f current:%.2f A temp:%.1f C", target, m.rpm+n(6), m.current+n(0.02), m.temp+n(0.08))
}

type demoBoard struct {
	mu     sync.Mutex
	m      *motor
	out    []byte
	next   time.Time
	silent time.Time
	closed bool
}

func newDemoBoard() *demoBoard {
	b := &demoBoard{m: newMotor(2.5), next: time.Now()}
	b.say("Motor test ready. Send \"kp 1\" to \"kp 6\" to change the controller, \"crash\" to crash.")
	return b
}

func (b *demoBoard) say(s string) { b.out = append(b.out, s+"\r\n"...) }

func (b *demoBoard) Read(p []byte) (int, error) {
	time.Sleep(20 * time.Millisecond)
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.closed {
		return 0, fmt.Errorf("closed")
	}
	for now := time.Now(); b.next.Before(now) && b.silent.Before(now); b.next = b.next.Add(demoStep * 1000 * time.Millisecond) {
		b.say(b.m.line())
	}
	n := copy(p, b.out)
	b.out = b.out[n:]
	return n, nil
}

func (b *demoBoard) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	cmd := strings.Fields(strings.ToLower(string(p)))
	switch {
	case len(cmd) == 2 && cmd[0] == "kp":
		if v, err := strconv.ParseFloat(cmd[1], 64); err == nil && v > 0 && v <= 20 {
			b.m.kp = v
			b.say(fmt.Sprintf("ok, controller gain is now %g", v))
			return len(p), nil
		}
		b.say("kp needs a number between 0 and 20")
	case len(cmd) == 1 && cmd[0] == "crash":
		b.say("Brownout detector was triggered")
		b.say("")
		b.say("rst:0xf (BROWNOUT_RST),boot:0x13 (SPI_FAST_FLASH_BOOT)")
		b.m = newMotor(b.m.kp)
		b.silent = time.Now().Add(1500 * time.Millisecond)
		b.next = b.silent
	default:
		b.say("unknown command")
	}
	return len(p), nil
}

func (b *demoBoard) Close() error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.closed = true
	return nil
}
func (b *demoBoard) SetMode(*serial.Mode) error { return nil }
func (b *demoBoard) ResetInputBuffer() error    { return nil }

// writeDemoRun leaves one finished run behind, so that there is something to compare with.
func writeDemoRun(dir string) {
	r, err := createRun(dir, "Pretend board demo 115200", time.Now().Add(-10*time.Minute))
	if err != nil {
		return
	}
	m := newMotor(1)
	for i := 0; i < 1200; i++ {
		r.Write(Line{T: int64(float64(i) * demoStep * 1000), Text: m.line()})
	}
	r.Close()
	info := listRuns(dir)
	if len(info) > 0 {
		renameRun(dir, info[0].Name, "kp 1")
	}
}
