package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"strings"
	"sync"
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
	blocked := make(chan struct{})
	var once sync.Once
	signaling := readerFunc(func(p []byte) (int, error) {
		once.Do(func() { close(blocked) })
		return stdin.Read(p)
	})
	go func() { done <- Execute(ctx, args, &Env{Stdin: signaling, Stdout: &out, Stderr: &errb}) }()
	select {
	case <-blocked:
	case <-time.After(3 * time.Second):
		t.Fatal("command never started reading stdin")
	}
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
		args := []string{"stop", base() + "/job/Proj/job/main/10/"}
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

type readerFunc func([]byte) (int, error)

func (f readerFunc) Read(p []byte) (int, error) { return f(p) }

func TestFilterFlagsAreMutuallyExclusive(t *testing.T) {
	newServer(t)
	for _, combo := range [][]string{{"--smart", "--grep", "x"}, {"--smart", "--tail", "5"}, {"--grep", "x", "--tail", "5"}} {
		r := jk(t, "", append([]string{"failures", projMain10}, combo...)...)
		r.wantCode(t, apperr.ExitUsage)
		r.wantErr(t, "none of the others can be")
	}
}

func TestHelpForUnknownCommandIsAUsageError(t *testing.T) {
	setupHome(t, nil)
	r := jk(t, "", "help", "nosuch")
	r.wantCode(t, apperr.ExitUsage)
	r.wantErr(t, "unknown command")
}

func TestRequestsIdentifyJK(t *testing.T) {
	srv := newServer(t)
	jk(t, "", "build", projMain10).wantCode(t, 0)
	agents := srv.UserAgents()
	if len(agents) == 0 || !strings.HasPrefix(agents[0], "jk/") {
		t.Errorf("User-Agent = %v", agents)
	}
}

func TestLocatorHostMismatchWarns(t *testing.T) {
	newServer(t)
	r := jk(t, "", "build", "https://other.example.com/job/Proj/job/main/10/")
	r.wantCode(t, 0)
	r.wantErr(t, "other.example.com", "querying")

	quiet := jk(t, "", "build", base()+"/job/Proj/job/main/10/")
	quiet.wantCode(t, 0)
	if quiet.stderr != "" {
		t.Errorf("matching host should not warn: %q", quiet.stderr)
	}
	if p := jk(t, "", "build", projMain10); p.stderr != "" {
		t.Errorf("path locators should not warn: %q", p.stderr)
	}
}

func TestWatchFailsFastOnBadCredentialsOrUnknownPipeline(t *testing.T) {
	newServer(t)
	r := jk(t, "", "watch", "--no-notify", "pipelines/Proj/typo")
	r.wantCode(t, apperr.ExitNotFound)
	r.wantErr(t, "Job not found")

	writeConfig(t, strings.Replace(fakeConfig(t), fakejenkinsToken(), "wrong", 1))
	a := jk(t, "", "watch", "--no-notify", "pipelines/Proj/main")
	a.wantCode(t, apperr.ExitAuth)
}

func TestInvalidJenkinsURLIsAConfigError(t *testing.T) {
	setupHome(t, nil)
	writeConfig(t, `{"jenkinsUrl":"https://bob:hunter2@host","auth":{"type":"direct","username":"u","apiToken":"t"}}`)
	r := jk(t, "", "build", projMain10)
	r.wantCode(t, apperr.ExitConfig)
	r.wantErr(t, "remove the credentials")
	if strings.Contains(r.stderr, "hunter2") {
		t.Errorf("password leaked: %s", r.stderr)
	}
}

func TestVerboseXMLActionErrorIncludesURL(t *testing.T) {
	newServer(t)
	r := jk(t, "", "stop", "--xml", "-v", base()+"/job/Proj/job/readonly/1/")
	r.wantCode(t, apperr.ExitAuth)
	r.wantErr(t, "<url>"+base()+"/job/Proj/job/readonly/1/stop</url>")
}

func TestWatchSplitsMultiLineStdinIntoLocators(t *testing.T) {
	env := &Env{Stdin: strings.NewReader("pipelines/A/main\n  https://ci.example.com/job/B/\n\n")}
	got, err := watchLocators(context.Background(), env, nil)
	if err != nil || len(got) != 2 || got[0] != "pipelines/A/main" || got[1] != "https://ci.example.com/job/B/" {
		t.Errorf("locators = %q, err %v", got, err)
	}
	arg, _ := watchLocators(context.Background(), env, []string{"pipelines/X/y"})
	if len(arg) != 1 || arg[0] != "pipelines/X/y" {
		t.Errorf("args should win over stdin: %q", arg)
	}
}

func TestEveryStructuredCommandReportsErrorsInItsFormat(t *testing.T) {
	newServer(t)
	cases := []struct {
		name string
		args []string
		code int
		msg  string
	}{
		{"build json", []string{"build", "--json", "pipelines/Proj/nope/1"}, apperr.ExitNotFound, "Build not found"},
		{"builds json", []string{"builds", "--json", "pipelines/Proj/nope"}, apperr.ExitNotFound, "Job not found"},
		{"builds format", []string{"builds", "--format", "json", "pipelines/Proj/nope"}, apperr.ExitNotFound, "Job not found"},
		{"failures json", []string{"failures", "--json", "pipelines/Proj/nope/1"}, apperr.ExitNotFound, "Build not found"},
		{"bad locator", []string{"failures", "--json", "garbage"}, apperr.ExitUsage, "Invalid locator format"},
		{"stop json", []string{"stop", "--json", "pipelines/Proj/nope/1"}, apperr.ExitNotFound, "Build not found"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r := jk(t, "", c.args...)
			r.wantCode(t, c.code)
			var payload map[string]string
			if err := json.Unmarshal([]byte(r.stderr), &payload); err != nil {
				t.Fatalf("stderr is not JSON: %v\n%s", err, r.stderr)
			}
			if payload["status"] != "error" || payload["action"] != c.args[0] || !strings.Contains(payload["message"], c.msg) {
				t.Errorf("payload = %v", payload)
			}
			if r.stdout != "" {
				t.Errorf("stdout should be empty, got %q", r.stdout)
			}
		})
	}

	x := jk(t, "", "failures", "--xml", "pipelines/Proj/nope/1")
	x.wantCode(t, apperr.ExitNotFound)
	x.wantErr(t, `<result status="error" action="failures">`, "<message>Build not found")

	// Plain text without a structured flag, and for commands that have none.
	if p := jk(t, "", "build", "pipelines/Proj/nope/1"); !strings.HasPrefix(p.stderr, "Error: Build not found") {
		t.Errorf("human mode stderr = %q", p.stderr)
	}
	if c := jk(t, "", "console", "pipelines/Proj/nope/1", "5"); !strings.HasPrefix(c.stderr, "Error:") {
		t.Errorf("console stderr = %q", c.stderr)
	}
}

func TestStructuredErrorsKeepVerboseDetailsAndExitCodes(t *testing.T) {
	newServer(t)
	r := jk(t, "", "build", "--json", "-v", "pipelines/Proj/boom/5")
	r.wantCode(t, apperr.ExitNetwork)
	var payload map[string]string
	if err := json.Unmarshal([]byte(r.stderr), &payload); err != nil {
		t.Fatal(err)
	}
	if payload["url"] == "" || !strings.Contains(payload["message"], "HTTP 500") {
		t.Errorf("payload = %v", payload)
	}

	// The error shape is part of `jk schema`.
	var schemas map[string]json.RawMessage
	if err := json.Unmarshal([]byte(jk(t, "", "schema").stdout), &schemas); err != nil {
		t.Fatal(err)
	}
	if _, ok := schemas["error"]; !ok {
		t.Error("schema is missing the error entry")
	}
}
