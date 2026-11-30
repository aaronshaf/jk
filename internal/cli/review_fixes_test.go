package cli

import (
	"bytes"
	"context"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/aaronshaf/jk/internal/apperr"
	"github.com/aaronshaf/jk/internal/output"
)

// runCancelable runs jk with a context the test can cancel while the command
// is blocked, and fails if it does not return promptly.
func runCancelable(t *testing.T, stdin io.Reader, args ...string) (int, string) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	var out, errb bytes.Buffer
	done := make(chan int, 1)
	go func() { done <- Execute(ctx, args, &Env{Stdin: stdin, Stdout: &out, Stderr: &errb}) }()
	time.Sleep(100 * time.Millisecond)
	cancel()
	select {
	case code := <-done:
		return code, errb.String()
	case <-time.After(3 * time.Second):
		t.Fatal("command did not return after cancellation")
		return 0, ""
	}
}

func TestCancelWhileWaitingForStdin(t *testing.T) {
	newServer(t)
	pr, pw := io.Pipe()
	defer pw.Close()
	code, stderr := runCancelable(t, pr, "build")
	if code != apperr.ExitInterrupted || stderr != "" {
		t.Errorf("code=%d stderr=%q, want 130 and silent", code, stderr)
	}

	pr2, pw2 := io.Pipe()
	defer pw2.Close()
	code, _ = runCancelable(t, pr2, "watch")
	if code != apperr.ExitInterrupted {
		t.Errorf("watch code = %d, want 130", code)
	}
}

func TestCancelDuringSetupPrompt(t *testing.T) {
	setupHome(t, nil)
	pr, pw := io.Pipe()
	defer pw.Close()
	code, stderr := runCancelable(t, pr, "setup")
	if code != apperr.ExitInterrupted || stderr != "" {
		t.Errorf("code=%d stderr=%q, want 130 and silent", code, stderr)
	}
}

func TestCancelledActionIsQuietInEveryFormat(t *testing.T) {
	newServer(t)
	for _, format := range []string{"", "--json", "--xml"} {
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		var out, errb bytes.Buffer
		args := []string{"stop", "https://j/job/Proj/job/main/10/"}
		if format != "" {
			args = append(args, format)
		}
		code := Execute(ctx, args, &Env{Stdin: strings.NewReader(""), Stdout: &out, Stderr: &errb})
		if code != apperr.ExitInterrupted || errb.Len() != 0 || out.Len() != 0 {
			t.Errorf("format %q: code=%d stdout=%q stderr=%q", format, code, out.String(), errb.String())
		}
	}
}

func TestWatchIntervalBounds(t *testing.T) {
	newServer(t)
	r := jk(t, "", "watch", "--interval", "9223372037", "pipelines/Proj/main")
	r.wantCode(t, apperr.ExitUsage)
	r.wantErr(t, "--interval must be at most 86400")
}

func TestJSONKeepsLineSeparatorsRaw(t *testing.T) {
	ls, ps := string(rune(0x2028)), string(rune(0x2029))
	backslash := "\\"
	got := output.JSON(map[string]string{"a": "x" + ls + "y" + ps + "z", "b": "back" + backslash + "u2028slash"})
	if !strings.Contains(got, "x"+ls+"y"+ps+"z") {
		t.Errorf("U+2028/2029 should be raw: %q", got)
	}
	if !strings.Contains(got, "back"+backslash+backslash+"u2028slash") {
		t.Errorf("a literal backslash before u2028 must stay escaped: %q", got)
	}
}
