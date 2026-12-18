package api

import (
	"fmt"
	"strings"
	"sync"
)

const maxLogLines = 20000

// LogBuffer keeps a deployment's log in memory and fans new lines out to live subscribers.
type LogBuffer struct {
	mu      sync.Mutex
	partial string
	lines   []string
	subs    map[chan string]struct{}
	done    bool
}

func NewLogBuffer() *LogBuffer {
	return &LogBuffer{subs: map[chan string]struct{}{}}
}

func (l *LogBuffer) Write(p []byte) (int, error) {
	l.append(string(p))
	return len(p), nil
}

func (l *LogBuffer) Printf(format string, args ...any) {
	l.append(fmt.Sprintf(format, args...) + "\n")
}

func (l *LogBuffer) append(s string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.done {
		return
	}
	s = l.partial + s
	parts := strings.Split(s, "\n")
	l.partial = parts[len(parts)-1]
	if l.partial != "" {
		parts = parts[:len(parts)-1]
	}
	for _, line := range parts {
		if strings.TrimSpace(line) == "" {
			continue
		}
		l.push(line)
	}
}

func (l *LogBuffer) push(line string) {
	if len(l.lines) >= maxLogLines {
		l.lines = l.lines[1:]
	}
	l.lines = append(l.lines, line)
	for ch := range l.subs {
		select {
		case ch <- line:
		default:
		}
	}
}

func (l *LogBuffer) Lines() []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return append([]string(nil), l.lines...)
}

func (l *LogBuffer) Done() bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.done
}

// Subscribe returns a channel that replays the log so far and then streams new lines.
// The channel is closed when the buffer closes or cancel is called.
func (l *LogBuffer) Subscribe() (<-chan string, func()) {
	ch := make(chan string, 1024)
	l.mu.Lock()
	for _, line := range l.lines {
		ch <- line
	}
	if l.done {
		close(ch)
		l.mu.Unlock()
		return ch, func() {}
	}
	l.subs[ch] = struct{}{}
	l.mu.Unlock()
	return ch, func() {
		l.mu.Lock()
		defer l.mu.Unlock()
		if _, ok := l.subs[ch]; ok {
			delete(l.subs, ch)
			close(ch)
		}
	}
}

func (l *LogBuffer) Close() {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.done {
		return
	}
	if l.partial != "" {
		l.push(l.partial)
		l.partial = ""
	}
	l.done = true
	for ch := range l.subs {
		delete(l.subs, ch)
		close(ch)
	}
}
