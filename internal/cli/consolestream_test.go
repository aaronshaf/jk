package cli

import (
	"io"
	"math/rand"
	"regexp"
	"runtime"
	"strings"
	"testing"
	"testing/iotest"
)

// The streaming filters must give exactly the text the in-memory filter gives.
func TestFilterStreamMatchesFilterConsole(t *testing.T) {
	rng := rand.New(rand.NewSource(1))
	words := []string{"ok", "ERROR boom", "Failed to x", "", "plain line", "Exception in thread", "fatal: no", "tail", "ok"}
	grepRe := regexp.MustCompile(`(?i)error|^ok$`)
	flagSets := []struct {
		name string
		f    failuresFlags
		grep *regexp.Regexp
	}{
		{"smart", failuresFlags{smart: true}, nil},
		{"tail1", failuresFlags{tail: 1}, nil},
		{"tail7", failuresFlags{tail: 7}, nil},
		{"tail500", failuresFlags{tail: 500}, nil},
		{"grep", failuresFlags{}, grepRe},
	}
	for i := 0; i < 400; i++ {
		var b strings.Builder
		lines := rng.Intn(260)
		for j := 0; j < lines; j++ {
			b.WriteString(words[rng.Intn(len(words))])
			if j < lines-1 || rng.Intn(2) == 0 {
				b.WriteByte('\n')
			}
		}
		log := b.String()
		for _, fs := range flagSets {
			if log == "" {
				continue // the in-memory filter returns an empty log untouched
			}
			want := *filterConsole(&log, fs.f, fs.grep)
			got, err := filterStream(strings.NewReader(log), fs.f, fs.grep)
			if err != nil || got != want {
				t.Fatalf("%s on %d-line log %q:\n got %q\nwant %q (err %v)", fs.name, lines, truncateStr(log, 80), truncateStr(got, 120), truncateStr(want, 120), err)
			}
		}
	}
}

func truncateStr(s string, n int) string {
	if len(s) > n {
		return s[:n] + "..."
	}
	return s
}

func TestFilterStreamHandlesOneByteReadsAndEmptyLogs(t *testing.T) {
	log := "a\nERROR b\nc\n"
	got, err := filterStream(iotest.OneByteReader(strings.NewReader(log)), failuresFlags{tail: 2}, nil)
	if err != nil || got != "ERROR b\nc" {
		t.Errorf("got %q err %v", got, err)
	}
	for _, f := range []failuresFlags{{smart: true}, {tail: 3}} {
		if got, err := filterStream(strings.NewReader(""), f, nil); err != nil || got != "" {
			t.Errorf("empty log: got %q err %v", got, err)
		}
	}
	if _, err := filterStream(iotest.ErrReader(io.ErrClosedPipe), failuresFlags{tail: 1}, nil); err == nil {
		t.Error("read errors must surface")
	}
}

func TestRingKeepsTheLastLinesInOrder(t *testing.T) {
	r := newRing(3)
	var evicted []string
	for _, l := range []string{"a", "b", "c", "d", "e"} {
		if old, ok := r.push(l); ok {
			evicted = append(evicted, old)
		}
	}
	if strings.Join(r.lines(), ",") != "c,d,e" || strings.Join(evicted, ",") != "a,b" {
		t.Errorf("lines=%v evicted=%v", r.lines(), evicted)
	}
	short := newRing(5)
	short.push("x")
	if strings.Join(short.lines(), ",") != "x" {
		t.Errorf("short ring = %v", short.lines())
	}
}

// countingReader produces a very large log without storing it.
type countingReader struct {
	lines, i int
	buf      []byte
}

func (c *countingReader) Read(p []byte) (int, error) {
	if len(c.buf) == 0 {
		if c.i >= c.lines {
			return 0, io.EOF
		}
		c.buf = []byte(strings.Repeat("x", 90) + " line\n")
		if c.i == c.lines-1 {
			c.buf = []byte("LAST LINE\n")
		}
		c.i++
	}
	n := copy(p, c.buf)
	c.buf = c.buf[n:]
	return n, nil
}

func TestFilterStreamUsesBoundedMemoryOnHugeLogs(t *testing.T) {
	const lines = 1_500_000 // about 145 MB of log text
	runtime.GC()
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	var peak uint64
	got, err := filterStream(&sampling{countingReader{lines: lines}, &peak}, failuresFlags{tail: 3}, nil)
	runtime.ReadMemStats(&after)
	if err != nil || !strings.HasSuffix(got, "LAST LINE") || strings.Count(got, "\n") != 2 {
		t.Fatalf("got %q err %v", truncateStr(got, 80), err)
	}
	if peak > before.HeapAlloc+32<<20 {
		t.Errorf("heap peaked at %d MB while streaming a 145 MB log", peak>>20)
	}
}

// sampling records the highest heap size seen while reading.
type sampling struct {
	countingReader
	peak *uint64
}

func (s *sampling) Read(p []byte) (int, error) {
	if s.i%100_000 == 0 {
		var m runtime.MemStats
		runtime.ReadMemStats(&m)
		if m.HeapAlloc > *s.peak {
			*s.peak = m.HeapAlloc
		}
	}
	return s.countingReader.Read(p)
}

func TestConsoleFilterSelection(t *testing.T) {
	if consoleFilter(failuresFlags{}, nil) != nil {
		t.Error("no console flags: no filter")
	}
	for _, f := range []failuresFlags{{full: true}, {smart: true}, {tail: 3}} {
		if consoleFilter(f, nil) == nil {
			t.Errorf("%+v should fetch console output", f)
		}
	}
	if consoleFilter(failuresFlags{}, regexp.MustCompile("x")) == nil {
		t.Error("--grep should fetch console output")
	}
	out, err := consoleFilter(failuresFlags{full: true}, nil)(strings.NewReader("whole\nlog\n"))
	if err != nil || out != "whole\nlog\n" {
		t.Errorf("--full = %q, %v", out, err)
	}
}
