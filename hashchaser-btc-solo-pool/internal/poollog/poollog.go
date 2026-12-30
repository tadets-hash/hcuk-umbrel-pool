// Package poollog retains a bounded copy of recent process log lines in memory.
package poollog

import (
	"io"
	"log"
	"strings"
	"sync"
)

const Limit = 500
const maxLine = 4096

type buffer struct {
	mu    sync.Mutex
	lines [Limit]string
	next  int
	count int
}

var global buffer

type tee struct{ original io.Writer }

func (t tee) Write(p []byte) (int, error) {
	Capture(p)
	return t.original.Write(p)
}

// Install preserves the existing log output while also retaining recent lines.
func Install() {
	log.SetOutput(tee{original: log.Writer()})
}

func Capture(p []byte) {
	line := strings.TrimSpace(string(p))
	if len(line) > maxLine {
		line = strings.ToValidUTF8(line[:maxLine], "") + " [truncated]"
	}
	global.mu.Lock()
	defer global.mu.Unlock()
	global.lines[global.next] = line
	global.next = (global.next + 1) % Limit
	if global.count < Limit {
		global.count++
	}
}

// Recent returns retained lines oldest first.
func Recent() []string {
	global.mu.Lock()
	defer global.mu.Unlock()
	out := make([]string, 0, global.count)
	start := (global.next - global.count + Limit) % Limit
	for i := 0; i < global.count; i++ {
		out = append(out, global.lines[(start+i)%Limit])
	}
	return out
}
