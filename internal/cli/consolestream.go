package cli

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strings"
)

// maxFullLog bounds how much of one log --full will hold in memory.
const maxFullLog = 256 << 20

// consoleFilter returns the function that turns a streamed log into the
// console output of a failure report, or nil when no console output is wanted.
// --tail, --grep and --smart read line by line and keep only what they need;
// only --full alone holds a whole log.
func consoleFilter(f failuresFlags, grep *regexp.Regexp) func(io.Reader) (string, error) {
	switch {
	case f.smart || grep != nil || f.tail > 0:
		return func(r io.Reader) (string, error) { return filterStream(r, f, grep) }
	case f.full:
		return readAllLimited
	}
	return nil
}

func readAllLimited(r io.Reader) (string, error) {
	b, err := io.ReadAll(io.LimitReader(r, maxFullLog+1))
	if err != nil {
		return "", err
	}
	if len(b) > maxFullLog {
		return "", fmt.Errorf("log is larger than %d MB; use --tail, --grep or --smart", maxFullLog>>20)
	}
	return string(b), nil
}

// ring keeps the last n lines.
type ring struct {
	buf  []string
	next int
	full bool
}

func newRing(n int) *ring { return &ring{buf: make([]string, n)} }

// push adds a line and returns the line it displaced, if any.
func (r *ring) push(line string) (evicted string, ok bool) {
	if r.full {
		evicted, ok = r.buf[r.next], true
	}
	r.buf[r.next] = line
	r.next++
	if r.next == len(r.buf) {
		r.next, r.full = 0, true
	}
	return
}

func (r *ring) lines() []string {
	if !r.full {
		return append([]string(nil), r.buf[:r.next]...)
	}
	return append(append([]string(nil), r.buf[r.next:]...), r.buf[:r.next]...)
}

// filterStream is filterConsole for a log that is read as a stream. Both
// produce the same text for the same log; this one never holds more than the
// lines it returns plus a tail window.
func filterStream(r io.Reader, f failuresFlags, grep *regexp.Regexp) (string, error) {
	br := bufio.NewReaderSize(io.LimitReader(r, maxFullLog+1), 64<<10)

	var (
		tail  *ring
		early []string
		seen  map[string]bool
		kept  []string
	)
	switch {
	case f.smart:
		tail, seen = newRing(smartTailLines), map[string]bool{}
	case grep == nil && f.tail > 0:
		tail = newRing(f.tail)
	}

	for {
		line, err := br.ReadString('\n')
		if line != "" || err == nil {
			line = strings.TrimSuffix(line, "\n")
			switch {
			case f.smart:
				if old, ok := tail.push(line); ok && smartLine.MatchString(old) && !seen[old] {
					seen[old] = true
					early = append(early, old)
				}
			case grep != nil:
				if grep.MatchString(line) {
					kept = append(kept, line)
				}
			default:
				tail.push(line)
			}
		}
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return "", err
		}
	}
	switch {
	case f.smart:
		kept = append(early, tail.lines()...)
	case grep == nil:
		kept = tail.lines()
	}
	return strings.Join(kept, "\n"), nil
}
