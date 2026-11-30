package cli

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"testing"

	"github.com/aaronshaf/jk/internal/apperr"
	"github.com/aaronshaf/jk/internal/fakejenkins"
	"github.com/aaronshaf/jk/internal/watch"
)

func hostile(t *testing.T, h http.HandlerFunc) {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	setupHome(t, nil)
	cfg := `{"jenkinsUrl":"` + srv.URL + `","auth":{"type":"direct","username":"u","apiToken":"t"}}`
	writeConfig(t, cfg)
	currentBase = srv.URL
}

func TestHostileServerStringsNeverReachTheTerminalRaw(t *testing.T) {
	const evil = "\x1b]0;owned\x07\x1b[2Jfake\nsecond line\x1b[31m"
	hostile(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/nodes/"):
			_, _ = w.Write([]byte(`[{"id":"1","displayName":` + jsonString(evil) + `,"result":"FAILURE","state":"FINISHED","actions":[]}]`))
		case strings.HasSuffix(r.URL.Path, "/log/"):
			_, _ = w.Write([]byte("log " + evil))
		default:
			_, _ = w.Write([]byte(`[{"id":"7","result":"FAILURE","state":"FINISHED","_links":{"self":{"href":` + jsonString("/x"+evil) + `}},"changeSet":[{"commitId":"abc","msg":` + jsonString(evil) + `}]}]`))
		}
	})
	for _, args := range [][]string{
		{"build", "-v", "pipelines/P/a/1"},
		{"failures", "--full", "pipelines/P/a/1"},
		{"builds", "-v", "pipelines/P/a"},
		{"builds", "--urls", "pipelines/P/a"},
	} {
		r := jk(t, "", args...)
		if strings.ContainsAny(r.stdout, "\x1b\x07") {
			t.Errorf("%v leaked a control character: %q", args, r.stdout)
		}
		if !strings.Contains(r.stdout, "fake second line") && args[0] != "builds" {
			t.Errorf("%v lost the visible text: %q", args, r.stdout)
		}
	}
	// jk console is raw by design so it can be piped.
	raw := jk(t, "", "console", "pipelines/P/a/1", "1")
	if !strings.Contains(raw.stdout, "\x1b") {
		t.Errorf("console output should stay raw: %q", raw.stdout)
	}
}

func jsonString(s string) string {
	var b strings.Builder
	b.WriteByte('"')
	for _, r := range s {
		switch {
		case r == '"' || r == '\\':
			b.WriteByte('\\')
			b.WriteRune(r)
		case r < 0x20:
			b.WriteString(`\u00`)
			b.WriteString(string("0123456789abcdef"[r>>4]))
			b.WriteString(string("0123456789abcdef"[r&15]))
		default:
			b.WriteRune(r)
		}
	}
	b.WriteByte('"')
	return b.String()
}

func TestTailAndSmartCountRealLines(t *testing.T) {
	str := func(s string) *string { return &s }
	cases := []struct {
		name string
		in   string
		f    failuresFlags
		want string
	}{
		{"tail ignores the final newline", "a\nb\nc\n", failuresFlags{tail: 1}, "c"},
		{"tail two", "a\nb\nc\n", failuresFlags{tail: 2}, "b\nc"},
		{"tail longer than log", "a\nb\n", failuresFlags{tail: 9}, "a\nb"},
		{"tail without final newline", "a\nb\nc", failuresFlags{tail: 1}, "c"},
		{"smart keeps repeated lines in the tail", "x\n\n\nok\n\n\nok\n", failuresFlags{smart: true}, "x\n\n\nok\n\n\nok"},
	}
	for _, c := range cases {
		if got := filterConsole(str(c.in), c.f, nil); *got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, *got, c.want)
		}
	}

	var lines []string
	for i := 1; i <= 250; i++ {
		l := "line"
		if i == 10 || i == 20 || i == 20+1 {
			l = "ERROR early"
		}
		if i == 200 {
			l = "ERROR late"
		}
		lines = append(lines, l+" "+string(rune('a'+i%26)))
	}
	lines[9], lines[19], lines[20] = "ERROR early", "ERROR early", "ERROR early" // duplicates collapse
	got := *filterConsole(str(strings.Join(lines, "\n")+"\n"), failuresFlags{smart: true}, nil)
	out := strings.Split(got, "\n")
	if out[0] != "ERROR early" || out[1] == "ERROR early" {
		t.Errorf("early error lines should come first, once: %q", out[:3])
	}
	if len(out) != 1+100 || out[len(out)-1] != lines[249] || out[1] != lines[150] {
		t.Errorf("want 1 early error + the last 100 lines in order, got %d lines", len(out))
	}
}

func TestUTF8BOMIsAccepted(t *testing.T) {
	newServer(t)
	if r := jk(t, "\xef\xbb\xbf"+projMain10+"\n", "build"); r.code != 0 {
		t.Errorf("BOM on stdin: code=%d stderr=%s", r.code, r.stderr)
	}
	body := fakeConfig(t)
	writeConfig(t, "\xef\xbb\xbf"+body)
	if r := jk(t, "", "build", projMain10); r.code != 0 {
		t.Errorf("BOM in config: code=%d stderr=%s", r.code, r.stderr)
	}
}

func TestUrlsConflictsWithStructuredFormats(t *testing.T) {
	newServer(t)
	for _, f := range []string{"--json", "--xml", "--format=json"} {
		r := jk(t, "", "builds", "--urls", f, "pipelines/Proj/main")
		r.wantCode(t, apperr.ExitUsage)
	}
}

type failingWriter struct{ err error }

func (f failingWriter) Write([]byte) (int, error) { return 0, f.err }

func TestWriteErrorsAreNotReportedAsSuccess(t *testing.T) {
	newServer(t)
	var errb bytes.Buffer
	code := Execute(context.Background(), []string{"build", projMain10}, &Env{Stdin: strings.NewReader(""), Stdout: failingWriter{os.ErrClosed}, Stderr: &errb})
	if code != apperr.ExitIO || !strings.Contains(errb.String(), "could not write output") {
		t.Errorf("code=%d stderr=%q", code, errb.String())
	}
	errb.Reset()
	code = Execute(context.Background(), []string{"build", projMain10}, &Env{Stdin: strings.NewReader(""), Stdout: failingWriter{syscall.EPIPE}, Stderr: &errb})
	if code != 0 || errb.Len() != 0 {
		t.Errorf("a closed pipe should be quiet: code=%d stderr=%q", code, errb.String())
	}
}

func TestMissingNodeLogDoesNotHideOtherFailures(t *testing.T) {
	hostile(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/nodes/"):
			_, _ = w.Write([]byte(`[{"id":"1","displayName":"No log","result":"FAILURE","state":"FINISHED","actions":[]},{"id":"2","displayName":"Has log","result":"FAILURE","state":"FINISHED","actions":[]}]`))
		case strings.HasSuffix(r.URL.Path, "/nodes/2/log/"):
			_, _ = w.Write([]byte("real failure\n"))
		default:
			http.NotFound(w, r)
		}
	})
	r := jk(t, "", "failures", "--shallow", "--tail", "5", "pipelines/P/a/1")
	r.wantCode(t, apperr.ExitFailures)
	r.wantOut(t, "No log", "Has log", "real failure")
}

func TestBuildsOnMissingJobIsNotFound(t *testing.T) {
	newServer(t)
	r := jk(t, "", "builds", "pipelines/Proj/nope")
	r.wantCode(t, apperr.ExitNotFound)
	r.wantErr(t, "Job not found")
}

func TestUnexpectedServerResponsesExitAsNetworkErrors(t *testing.T) {
	hostile(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("<html>SSO login</html>"))
	})
	r := jk(t, "", "build", "pipelines/P/a/1")
	r.wantCode(t, apperr.ExitNetwork)
}

func TestConfigFileThatIsADirectoryIsAConfigError(t *testing.T) {
	home := setupHome(t, nil)
	if err := os.MkdirAll(filepath.Join(home, ".config", "jk", "config.json"), 0o700); err != nil {
		t.Fatal(err)
	}
	jk(t, "", "build", projMain10).wantCode(t, apperr.ExitConfig)
}

var _ = fakejenkins.Username
var _ = regexp.MustCompile
var _ = errors.New

func TestReadKeysTranslatesBytesAndClosesOnEOF(t *testing.T) {
	var got []string
	for k := range readKeys(strings.NewReader("jkr\x03q")) {
		got = append(got, map[watch.Key]string{watch.KeyDown: "down", watch.KeyUp: "up", watch.KeyRefresh: "refresh", watch.KeyInterrupt: "interrupt", watch.KeyQuit: "quit"}[k])
	}
	if strings.Join(got, ",") != "down,up,refresh,interrupt,quit" {
		t.Errorf("keys = %v", got)
	}
}

func TestCRLFWriterNormalizesLineEndings(t *testing.T) {
	var b bytes.Buffer
	w := crlfWriter{&b}
	n, err := w.Write([]byte("a\nb\r\nc"))
	if err != nil || n != 6 || b.String() != "a\r\nb\r\nc" {
		t.Errorf("n=%d err=%v out=%q", n, err, b.String())
	}
	if _, err := (crlfWriter{failingWriter{os.ErrClosed}}).Write([]byte("x")); err == nil {
		t.Error("write errors must propagate")
	}
}
