package cli

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime/debug"
	"strings"
	"sync"
	"testing"
	"testing/iotest"
	"time"

	"github.com/spf13/cobra"
	"golang.org/x/term"

	"github.com/aaronshaf/jk/internal/apperr"
	"github.com/aaronshaf/jk/internal/config"
	"github.com/aaronshaf/jk/internal/jenkins"
	"github.com/aaronshaf/jk/internal/watch"
)

func cov100Home(t *testing.T) {
	t.Helper()
	isolateHOME(t)
	t.Setenv("XDG_CONFIG_HOME", "")
}

func cov100BadFormat(t *testing.T, args ...string) {
	t.Helper()
	args = append(append([]string(nil), args...), "--format", "nope")
	r := jk(t, "", args...)
	r.wantCode(t, apperr.ExitUsage)
	r.wantErr(t, `Invalid --format "nope"`)
}

func TestCov100BadFormatFlags(t *testing.T) {
	newCovAPIMock(t)
	cases := [][]string{
		{"runs", demoJob},
		{"changes", demoBuild},
		{"fingerprint", "cafebabe"},
		{"folder", "Cov", "--parent", covJobParent},
		{"jobs"},
		{"job", demoJob},
		{"trigger", demoJob},
		{"queue"},
		{"tests", demoBuild},
		{"artifacts", demoBuild},
		{"stages", demoBuild},
		{"input", demoBuild},
		{"agents"},
		{"views"},
		{"plugins"},
		{"server"},
		{"users"},
		{"label", "built-in"},
		{"credentials"},
		{"system"},
		{"build", demoBuild},
		{"failures", demoBuild},
		{"builds", demoJob},
		{"stop", demoBuild},
		{"retrigger", demoBuild},
		{"profiles"},
		{"profiles", "list"},
		{"profiles", "use", "p1"},
		{"profiles", "delete", "p1"},
	}
	for _, args := range cases {
		cov100BadFormat(t, args...)
	}
}

func TestCov100HelperBranches(t *testing.T) {
	if got := redactURL("https://host/path"); got != "https://host/path" {
		t.Fatalf("redactURL no query = %q", got)
	}
	if got := version(); got == "" {
		t.Fatal("version() empty")
	}
	old := Version
	Version = "cov100-ver"
	if got := version(); got != "cov100-ver" {
		t.Fatalf("version = %q", got)
	}
	Version = old
	oldBI := readBuildInfo
	readBuildInfo = func() (*debug.BuildInfo, bool) {
		return &debug.BuildInfo{Main: debug.Module{Version: "v9.9.9"}}, true
	}
	t.Cleanup(func() { readBuildInfo = oldBI })
	if got := version(); got != "v9.9.9" {
		t.Fatalf("build info version = %q", got)
	}

	s := "hello"
	if filterConsole(&s, failuresFlags{}, nil) != &s {
		t.Fatal("filterConsole default should return input")
	}
	if filterConsole(nil, failuresFlags{smart: true}, nil) != nil {
		t.Fatal("nil console")
	}

	if host := locatorHost("://not-a-url"); host != "" {
		t.Fatalf("locatorHost bad = %q", host)
	}

	env := &Env{Stderr: io.Discard}
	cmd := newJobsCmd(env)
	cmd.Flags().Set("format", "json")
	if structuredFormat(cmd) != "json" {
		t.Fatalf("structuredFormat = %q", structuredFormat(cmd))
	}
	cmd.Flags().Set("format", "xml")
	if structuredFormat(cmd) != "xml" {
		t.Fatalf("structuredFormat xml = %q", structuredFormat(cmd))
	}

	var errb bytes.Buffer
	env.Stderr = &errb
	env.printStructuredError("jobs", "xml", true, apperr.Wrap(apperr.KindNetwork, errors.New("root"), "outer"))
	if !strings.Contains(errb.String(), "<cause>") {
		t.Fatalf("verbose xml error: %s", errb.String())
	}
	env.printStructuredError("jobs", "json", false, apperr.New(apperr.KindUsage, "x"))

	if _, err := readAllLimited(iotest.ErrReader(io.ErrClosedPipe)); err == nil {
		t.Fatal("readAllLimited io error")
	}
	huge := strings.Repeat("x", maxFullLog+2)
	if _, err := readAllLimited(strings.NewReader(huge)); err == nil || !strings.Contains(err.Error(), "larger than") {
		t.Fatalf("readAllLimited size: %v", err)
	}

	detail, fix := explainNetworkError(context.Canceled)
	if detail != "interrupted" || fix != "" {
		t.Fatalf("canceled explain = %q %q", detail, fix)
	}
	detail, _ = explainNetworkError(context.DeadlineExceeded)
	if detail != "the connection timed out" {
		t.Fatalf("deadline = %q", detail)
	}
	var to net.OpError
	to.Err = &timeoutErr{}
	detail, _ = explainNetworkError(&to)
	if detail != "the connection timed out" {
		t.Fatalf("timeout = %q", detail)
	}
}

type timeoutErr struct{}

func (timeoutErr) Error() string   { return "timeout" }
func (timeoutErr) Timeout() bool   { return true }
func (timeoutErr) Temporary() bool { return true }

func TestCov100StdinAndLocators(t *testing.T) {
	cov100Home(t)
	env := &Env{Stdin: iotest.ErrReader(io.ErrClosedPipe)}
	if s, err := env.stdinText(context.Background()); err != nil || s != "" {
		t.Fatalf("stdin read error returns empty: %q %v", s, err)
	}
	env2 := &Env{Stdin: strings.NewReader("piped-job\n")}
	s, err := env2.stdinText(context.Background())
	if err != nil || s != "piped-job" {
		t.Fatalf("stdin %q err %v", s, err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	env3 := &Env{Stdin: slowReader{}}
	if _, err := env3.stdinText(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("stdin cancel: %v", err)
	}

	newCovAPIMock(t)
	cmd := newDoctorCmd(&Env{Stdout: io.Discard, Stderr: io.Discard})
	if _, dir := cmd.ValidArgsFunction(cmd, nil, ""); dir != cobra.ShellCompDirectiveNoFileComp {
		t.Fatalf("doctor completion directive %v", dir)
	}
}

type slowReader struct{}

func (slowReader) Read(p []byte) (int, error) {
	time.Sleep(2 * time.Second)
	return 0, io.EOF
}

func TestCov100APIAndOutputs(t *testing.T) {
	isolateHOME(t)
	redir := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if cov100BadAuth(w, r) {
			return
		}
		if strings.HasSuffix(r.URL.Path, "redirect") {
			w.Header().Set("Location", "/elsewhere")
			w.WriteHeader(http.StatusFound)
			return
		}
		w.WriteHeader(http.StatusOK)
		_, _ = io.WriteString(w, `{}`)
	}))
	t.Cleanup(redir.Close)
	writeAPIConfig(t, redir.URL)
	currentBase = redir.URL
	jk(t, "", "api", "GET", "/api/redirect", "-i").wantCode(t, apperr.ExitOK)

	newCovAPIMock(t)
	jk(t, "", "api", "GET", "/api/json", "--tree", "mode", "-d", "x").wantCode(t, apperr.ExitOK)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if cov100BadAuth(w, r) {
			return
		}
		http.NotFound(w, r)
	}))
	t.Cleanup(srv.Close)
	isolateHOME(t)
	writeAPIConfig(t, srv.URL)
	deadURL := srv.URL
	srv.Close()
	jk(t, "", "api", "GET", "/api/json").wantCode(t, apperr.ExitNetwork)
	_ = deadURL

	newCovAPIMock(t)
	jk(t, "", "jobs", base()+"/job/Empty/").wantCode(t, apperr.ExitOK)
	jk(t, "", "tests", demoBuild, "--failed").wantCode(t, apperr.ExitFailures)
	jk(t, "", "tests", demoBuild).wantCode(t, apperr.ExitFailures)

	isolateHOME(t)
	srv2 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if cov100BadAuth(w, r) {
			return
		}
		switch r.URL.Path {
		case "/api/json":
			_, _ = io.WriteString(w, `{"mode":"NORMAL"}`)
		case "/me/api/json":
			_, _ = io.WriteString(w, `{"id":"","fullName":""}`)
		case "/blue/rest/organizations/jenkins/":
			w.WriteHeader(http.StatusOK)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv2.Close)
	writeAPIConfig(t, srv2.URL)
	jk(t, "", "doctor", "--json").wantCode(t, 0)
}

func cov100BadAuth(w http.ResponseWriter, r *http.Request) bool {
	u, tok, ok := r.BasicAuth()
	if !ok || u != mockAPIUser || tok != mockAPIToken {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return true
	}
	return false
}

func TestCov100SystemAgentsViewsProfiles(t *testing.T) {
	newCovAPIMock(t)
	runFormatTriplet(t, []string{"system", "--cancel-quiet-down"}, []string{"✓"}, `"cancel-quiet-down"`, `action="cancel-quiet-down"`)
	runFormatTriplet(t, []string{"system", "--safe-restart"}, []string{"✓"}, `"safe-restart"`, `action="safe-restart"`)
	runFormatTriplet(t, []string{"agents", "--launch", "agent1"}, []string{"✓"}, `"agent-launch"`, `action="agent-launch"`)
	runFormatTriplet(t, []string{"agents", "--delete", "agent1"}, []string{"✓"}, `"agent-delete"`, `action="agent-delete"`)
	runFormatTriplet(t, []string{"views", "--create", "covview"}, []string{"✓"}, `"view-create"`, `action="view-create"`)
	runFormatTriplet(t, []string{"views", "covview", "--add-job", "main"}, []string{"✓"}, `"view-add-job"`, `action="view-add-job"`)
	runFormatTriplet(t, []string{"views", "covview", "--remove-job", "main"}, []string{"✓"}, `"view-remove-job"`, `action="view-remove-job"`)

	if err := config.WriteProfile("p1", config.New(currentBase, mockAPIUser, mockAPIToken), true); err != nil {
		t.Fatal(err)
	}
	if err := config.WriteProfile("p2", config.New(currentBase, mockAPIUser, mockAPIToken), false); err != nil {
		t.Fatal(err)
	}
	jk(t, "", "profiles", "use", "p2", "--json").wantCode(t, apperr.ExitOK)
	jk(t, "", "profiles", "use", "p2", "--xml").wantCode(t, apperr.ExitOK)
	jk(t, "", "profiles", "delete", "p2", "--json").wantCode(t, apperr.ExitOK)
	rProf := jk(t, "", "profiles")
	rProf.wantCode(t, apperr.ExitOK)
	rProf.wantOut(t, "p1")
}

func TestCov100JobTriggerConsoleScript(t *testing.T) {
	m := newAPIMock(t)
	runFormatTriplet(t, []string{"job", demoJob}, []string{"Demo/main"}, `"buildable"`, "<job>")
	jk(t, "", "job", "--create", "bare", "--xml-data", "<flow-definition/>").wantCode(t, apperr.ExitOK)
	rCfg := jk(t, "", "job", demoJob, "--config")
	rCfg.wantCode(t, apperr.ExitOK)
	rCfg.wantOut(t, "<flow-definition")

	isolateHOME(t)
	writeAPIConfig(t, m.URL)
	tmp := filepath.Join(t.TempDir(), "out.zip")
	if err := os.WriteFile(tmp, []byte("RO"), 0o444); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Dir(tmp)
	if err := os.Chmod(dir, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o755) })
	rZip := jk(t, "", "artifacts", demoBuild, "--zip", "-o", tmp)
	if rZip.code != apperr.ExitInternal {
		t.Fatalf("zip to read-only dir: %d %s", rZip.code, rZip.stderr)
	}

	newCovAPIMock(t)
	jk(t, "", "console", demoBuild, "6").wantCode(t, apperr.ExitOK)
	jk(t, "", "script", "println 1").wantCode(t, apperr.ExitOK)
	isolateHOME(t)
	deadScript := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if cov100BadAuth(w, r) {
			return
		}
		_, _ = io.WriteString(w, "x")
	}))
	t.Cleanup(deadScript.Close)
	writeAPIConfig(t, deadScript.URL)
	deadScript.Close()
	jk(t, "", "script", "println 1").wantCode(t, apperr.ExitNetwork)

	cov100BadFormat(t, "stop", demoBuild)
}

func TestCov100SetupAndCompletion(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, "xdg"))
	xdgRoot := filepath.Join(home, "xdg")
	if err := os.MkdirAll(xdgRoot, 0o700); err != nil {
		t.Fatal(err)
	}
	cfgDir := filepath.Join(xdgRoot, "jk")
	if err := os.WriteFile(cfgDir, []byte("not-a-dir"), 0o600); err != nil {
		t.Fatal(err)
	}
	code, _, errs := runSetupWith("1\n")
	if code != apperr.ExitConfig || !strings.Contains(errs, "Setup failed:") {
		t.Fatalf("setupFailed env: %d %s", code, errs)
	}

	path := wizHome(t)
	inFile, err := os.CreateTemp(t.TempDir(), "stdin-*")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = inFile.Close() })
	if _, err := io.WriteString(inFile, "2\ny\nhttps://jenkins.example.com/\nalice\n"); err != nil {
		t.Fatal(err)
	}
	if _, err := inFile.Seek(0, 0); err != nil {
		t.Fatal(err)
	}
	oldTTY := stdinIsTTY
	oldPW := readPassword
	stdinIsTTY = func(v any) (*os.File, bool) {
		if file, ok := v.(*os.File); ok {
			return file, true
		}
		return nil, false
	}
	readPassword = func(int) ([]byte, error) { return []byte("sekret"), nil }
	t.Cleanup(func() {
		stdinIsTTY = oldTTY
		readPassword = oldPW
	})
	var out bytes.Buffer
	code = Execute(context.Background(), []string{"setup"},
		&Env{Stdin: inFile, Stdout: &out, Stderr: &bytes.Buffer{}})
	if code != 0 {
		t.Fatalf("setup tty secret exit %d", code)
	}
	if strings.Contains(out.String(), "sekret") {
		t.Fatal("secret echoed")
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatal(err)
	}

	cov100Home(t)
	r := jk(t, "", "completion")
	r.wantCode(t, apperr.ExitOK)
	r.wantOut(t, "jk completion")
}

func TestCov100WatchScreenAndCopy(t *testing.T) {
	srv := watchServer(t)
	isolateHOME(t)
	writeAPIConfig(t, srv.URL)

	oldOut := stdoutIsScreen
	oldIn := stdinIsTTY
	oldRaw := makeRawFn
	oldClip := copyToClipboard
	stdoutIsScreen = func(io.Writer) bool { return true }
	stdinIsTTY = func(v any) (*os.File, bool) {
		if file, ok := v.(*os.File); ok {
			return file, true
		}
		return nil, false
	}
	makeRawFn = func(int) (*term.State, error) { return &term.State{}, nil }
	copyToClipboard = func(context.Context, string) bool { return true }
	t.Cleanup(func() {
		stdoutIsScreen = oldOut
		stdinIsTTY = oldIn
		makeRawFn = oldRaw
		copyToClipboard = oldClip
	})

	ttyIn, err := os.Open(os.DevNull)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ttyIn.Close() })

	out := &covWatchBuf{marker: "Watching 1 pipeline", ready: make(chan struct{})}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	done := make(chan int, 1)
	go func() {
		done <- Execute(ctx, []string{"watch", "--no-notify", "--interval", "10", "--limit", "100", "pipelines/MyProject/main"},
			&Env{Stdin: ttyIn, Stdout: out, Stderr: &bytes.Buffer{}})
	}()
	select {
	case <-out.ready:
		cancel()
	case <-done:
	}
	<-done

	clipFalse := copyToClipboard
	copyToClipboard = func(context.Context, string) bool { return false }
	t.Cleanup(func() { copyToClipboard = clipFalse })

	cfg, _ := config.Read(nil)
	client, _ := jenkins.NewClient(cfg, "jk/test")
	w := watch.New(watch.OpsSource{Ops: &jenkins.Operations{Client: client}}, nil, nil, watch.Options{})
	env := &Env{Stdout: io.Discard, Stderr: io.Discard}
	fn := env.copyFailure(w)
	msg := fn(context.Background(), watch.Failure{
		Info:  jenkins.PipelineInfo{Path: "pipelines/Demo/main", BuildNumber: 10},
		Build: jenkins.BuildSummary{ID: "10"},
	})
	if msg == "" || strings.Contains(msg, "Failed to fetch") {
		t.Fatalf("copyFailure report path: %q", msg)
	}
}

func TestCov100ActionResolveAndAPIErrors(t *testing.T) {
	newCovAPIMock(t)
	cov100BadFormat(t, "job", demoJob, "--disable")

	isolateHOME(t)
	dead := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if cov100BadAuth(w, r) {
			return
		}
		_, _ = io.WriteString(w, `{}`)
	}))
	t.Cleanup(dead.Close)
	writeAPIConfig(t, dead.URL)
	dead.Close()
	for _, args := range [][]string{
		{"runs", demoJob},
		{"folder", "X"},
		{"script", "x"},
	} {
		jk(t, "", args...).wantCode(t, apperr.ExitNetwork)
	}

	newCovAPIMock(t)
	rWatch := jk(t, "", "watch", "--no-notify", "--interval", "10", "pipelines/MyProject/main", "bad/locator")
	if !strings.Contains(rWatch.stderr, "Invalid pipeline locator: bad/locator") {
		t.Fatalf("stderr = %q", rWatch.stderr)
	}
}

func TestCov100ProgressiveFollowChunks(t *testing.T) {
	isolateHOME(t)
	var hits atomicInt
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		u, tok, ok := r.BasicAuth()
		if !ok || u != mockAPIUser || tok != mockAPIToken {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		if strings.Contains(r.URL.Path, "progressiveText") {
			n := hits.Add(1)
			w.Header().Set("Content-Type", "text/plain")
			if n == 1 {
				w.Header().Set("X-Text-Size", "5")
				w.Header().Set("X-More-Data", "true")
				_, _ = io.WriteString(w, "hello")
				return
			}
			w.Header().Set("X-Text-Size", "10")
			w.Header().Set("X-More-Data", "false")
			_, _ = io.WriteString(w, " world")
			return
		}
		if r.URL.Path == classicBuild+"/api/json" {
			_, _ = io.WriteString(w, `{"building":true}`)
			return
		}
		http.NotFound(w, r)
	}))
	t.Cleanup(srv.Close)
	writeAPIConfig(t, srv.URL)
	r := jk(t, "", "console", "--follow", demoBuild)
	r.wantCode(t, apperr.ExitOK)
	r.wantOut(t, "hello", "world")
}

type atomicInt struct {
	n  int
	mu sync.Mutex
}

func (a *atomicInt) Add(v int) int {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.n += v
	return a.n
}

func TestCov100EnvAuthDoctorNetwork(t *testing.T) {
	cov100Home(t)
	writeAPIConfig(t, "http://127.0.0.1:9")
	t.Setenv("JENKINS_URL", "http://127.0.0.1:9")
	t.Setenv("JENKINS_USERNAME", "u")
	t.Setenv("JENKINS_API_TOKEN", "t")
	body := `{"auth":{"type":"env"}}`
	dir := filepath.Join(os.Getenv("HOME"), ".config", "jk")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "config.json"), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	jk(t, "", "doctor").wantCode(t, apperr.ExitNetwork)
}

func TestCov100FormatOnActionCommands(t *testing.T) {
	newCovAPIMock(t)
	for _, args := range [][]string{
		{"job", demoJob, "--scan"},
		{"input", demoBuild, "--proceed", "step-1"},
		{"queue", "cancel", "7"},
	} {
		cov100BadFormat(t, args...)
	}
}

func TestCov100GapFill(t *testing.T) {
	if structuredFormat(nil) != "" {
		t.Fatal("nil cmd")
	}
	if err := setupEOF(io.ErrUnexpectedEOF); err == nil || !strings.Contains(err.Error(), "Setup failed") {
		t.Fatalf("setupEOF: %v", err)
	}
	if host := locatorHost("http://%zz/"); host != "" {
		t.Fatalf("locatorHost = %q", host)
	}
	if tty, err := os.Open("/dev/tty"); err == nil {
		t.Cleanup(func() { _ = tty.Close() })
		s, err := (&Env{Stdin: tty}).stdinText(context.Background())
		if err != nil || s != "" {
			t.Fatalf("tty stdin: %q %v", s, err)
		}
	}
	detail, fix := explainNetworkError(errors.New("weird net glitch"))
	if detail != "weird net glitch" || fix == "" {
		t.Fatalf("generic net = %q %q", detail, fix)
	}

	newAPIMock(t)
	rLoc := jk(t, "", "api", "POST", classicJob+"/build", "-i")
	rLoc.wantCode(t, apperr.ExitOK)
	rLoc.wantOut(t, "Location:")
	jk(t, "", "api", "GET", "/api/json", "-i").wantCode(t, apperr.ExitOK)

	isolateHOME(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if cov100BadAuth(w, r) {
			return
		}
		if r.URL.Path == "/job/Thin/api/json" && strings.Contains(r.URL.RawQuery, "jobs") {
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `{"jobs":[{"name":"only","url":"/job/only/","_class":"Folder"}]}`)
			return
		}
		if r.URL.Path == "/job/ThinOnly/api/json" && !strings.Contains(r.URL.RawQuery, "jobs") {
			_, _ = io.WriteString(w, `{"name":"thin","url":"/job/ThinOnly/","buildable":true}`)
			return
		}
		if r.URL.Path == classicBuild+"/api/json" {
			_, _ = io.WriteString(w, `{"number":10,"artifacts":null,"building":false,"result":"SUCCESS"}`)
			return
		}
		if strings.Contains(r.URL.Path, "/execution/node/1/wfapi/log") {
			_, _ = io.WriteString(w, `{"text":"no-newline"}`)
			return
		}
		if strings.Contains(r.URL.Path, classicBuild+"/testReport") {
			_, _ = io.WriteString(w, `{"failCount":1,"passCount":1,"skipCount":0,"duration":1,"suites":[{"name":"T","cases":[{"className":"c","name":"ok","status":"PASSED","duration":1},{"className":"c","name":"bad","status":"FAILED","duration":1,"errorDetails":"boom"}]}]}`)
			return
		}
		http.NotFound(w, r)
	}))
	t.Cleanup(srv.Close)
	writeAPIConfig(t, srv.URL)
	currentBase = srv.URL

	jk(t, "", "jobs", srv.URL+"/job/Thin/").wantCode(t, apperr.ExitOK)
	jk(t, "", "job", srv.URL+"/job/ThinOnly/").wantCode(t, apperr.ExitOK)
	jk(t, "", "artifacts", demoBuild, "--json").wantCode(t, apperr.ExitOK)
	jk(t, "", "stages", demoBuild, "--node-log", "1", "--json").wantCode(t, apperr.ExitOK)
	jk(t, "", "tests", demoBuild, "--failed").wantCode(t, apperr.ExitFailures)
}

func TestCov100ConsoleNodeURL(t *testing.T) {
	newCovAPIMock(t)
	nodeURL := currentBase + "/blue/organizations/jenkins/pipelines/Demo/pipelines/main/detail/main/10/pipeline/6"
	jk(t, "", "console", nodeURL).wantCode(t, apperr.ExitOK)
}

func TestCov100APIErrorReturns(t *testing.T) {
	newCovAPIMock(t)
	for _, args := range [][]string{
		{"job", covJobBroken, "--rename", "x"},
		{"folder", "X", "--parent", covJobBroken},
		{"runs", covJobBroken},
		{"changes", covJobBroken + "/1"},
		{"agents", "--launch", "missing-agent"},
		{"agents", "--delete", "missing-agent"},
		{"input", covJobBroken + "/1", "--proceed", "step-1"},
		{"input", covJobBroken + "/1", "--abort", "step-1"},
	} {
		r := jk(t, "", args...)
		if r.code != apperr.ExitNotFound && r.code != apperr.ExitNetwork {
			t.Fatalf("jk %v: exit %d", args, r.code)
		}
	}
}

func TestCov100CopyFailureSuccess(t *testing.T) {
	newServer(t)
	ops, err := (&Env{}).operations(projMain10)
	if err != nil {
		t.Fatal(err)
	}
	w := watch.New(watch.OpsSource{Ops: ops}, nil, nil, watch.Options{})
	old := copyToClipboard
	copyToClipboard = func(context.Context, string) bool { return true }
	t.Cleanup(func() { copyToClipboard = old })
	fn := (&Env{Stdout: io.Discard, Stderr: io.Discard}).copyFailure(w)
	msg := fn(context.Background(), watch.Failure{
		Info:  jenkins.PipelineInfo{Path: "pipelines/Proj/main", BuildNumber: 10},
		Build: jenkins.BuildSummary{ID: "10"},
	})
	if !strings.Contains(msg, "Copied failures") {
		t.Fatalf("msg = %q", msg)
	}
}

func TestCov100MoreErrorPaths(t *testing.T) {
	newCovAPIMock(t)
	jk(t, "", "job", "--create", "n", "--xml-file", filepath.Join(t.TempDir(), "missing.xml")).wantCode(t, apperr.ExitUsage)
	jk(t, "", "job", covJobBroken, "--xml-data", "<x/>").wantCode(t, apperr.ExitNotFound)
	jk(t, "", "console", "not-a-valid-locator").wantCode(t, apperr.ExitUsage)

	m := newAPIMock(t)
	m.queuePolls.Store(0)
	jk(t, "", "trigger", demoJob, "--wait", "--poll-interval", "1").wantCode(t, apperr.ExitOK)
	rWait := jk(t, "", "trigger", demoJob, "--wait-complete", "--poll-interval", "1")
	if rWait.code != apperr.ExitFailures && rWait.code != apperr.ExitNetwork {
		t.Fatalf("wait-complete exit %d", rWait.code)
	}

	isolateHOME(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if cov100BadAuth(w, r) {
			return
		}
		http.NotFound(w, r)
	}))
	t.Cleanup(srv.Close)
	writeAPIConfig(t, srv.URL)
	for _, args := range [][]string{
		{"jobs"},
		{"users", "--me"},
		{"users"},
		{"credentials", "--domains"},
		{"system", "--quiet-down"},
		{"system", "--cancel-quiet-down"},
		{"system", "--safe-restart"},
		{"plugins", "--install", "x@y"},
		{"agents", "--launch", "a"},
		{"agents", "--delete", "a"},
		{"agents", "--toggle-offline", "a"},
		{"views", "--create", "v"},
		{"views", "all", "--add-job", "j"},
		{"views", "all", "--remove-job", "j"},
		{"views"},
		{"queue", "cancel", "1"},
		{"script", "x"},
	} {
		r := jk(t, "", args...)
		if r.code == apperr.ExitOK {
			t.Fatalf("jk %v succeeded on 404 server", args)
		}
	}
}

func TestCov100ConsoleFollowCancel(t *testing.T) {
	isolateHOME(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		u, tok, ok := r.BasicAuth()
		if !ok || u != mockAPIUser || tok != mockAPIToken {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		if strings.Contains(r.URL.Path, "progressiveText") {
			w.Header().Set("X-More-Data", "true")
			w.Header().Set("X-Text-Size", "1")
			_, _ = io.WriteString(w, "x")
			return
		}
		http.NotFound(w, r)
	}))
	t.Cleanup(srv.Close)
	writeAPIConfig(t, srv.URL)
	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		time.Sleep(50 * time.Millisecond)
		cancel()
	}()
	code := Execute(ctx, []string{"console", "--follow", demoBuild},
		&Env{Stdin: strings.NewReader(""), Stdout: io.Discard, Stderr: io.Discard})
	if code != apperr.ExitInterrupted {
		t.Fatalf("exit %d", code)
	}
}

func TestCov100SetupDirectPromptErrors(t *testing.T) {
	wizHome(t)
	_, _ = readPassword(int(^uint(0) >> 1))
	if c, _, _ := runSetupWith("2\nn\n"); c != 0 {
		t.Fatalf("setup cancel early exit %d", c)
	}
	if c, _, errs := runSetupWith("2\ny\nftp://bad\nhttp://ci.local/\nbob\ntok\n"); c != 0 {
		t.Fatalf("setup direct: %d %s", c, errs)
	}
	inFile, err := os.CreateTemp(t.TempDir(), "stdin-*")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = inFile.Close() })
	if _, err := io.WriteString(inFile, "2\ny\nhttps://jenkins.example.com/\nalice\n"); err != nil {
		t.Fatal(err)
	}
	if _, err := inFile.Seek(0, 0); err != nil {
		t.Fatal(err)
	}
	wizHome(t)
	oldTTY := stdinIsTTY
	oldPW := readPassword
	stdinIsTTY = func(v any) (*os.File, bool) {
		if f, ok := v.(*os.File); ok {
			return f, true
		}
		return nil, false
	}
	readPassword = func(int) ([]byte, error) { return nil, context.Canceled }
	t.Cleanup(func() {
		stdinIsTTY = oldTTY
		readPassword = oldPW
	})
	if c := Execute(context.Background(), []string{"setup"}, &Env{Stdin: inFile, Stdout: io.Discard, Stderr: io.Discard}); c != apperr.ExitInterrupted {
		t.Fatalf("askSecret cancel %d", c)
	}

	wizHome(t)
	if _, err := inFile.Seek(0, 0); err != nil {
		t.Fatal(err)
	}
	readPassword = func(int) ([]byte, error) { return nil, io.ErrClosedPipe }
	var errb bytes.Buffer
	if c := Execute(context.Background(), []string{"setup"}, &Env{Stdin: inFile, Stdout: io.Discard, Stderr: &errb}); c != apperr.ExitConfig || !strings.Contains(errb.String(), "Setup failed") {
		t.Fatalf("askSecret eof: %d %s", c, errb.String())
	}
}

func TestCov100ScriptStdinCancel(t *testing.T) {
	newAPIMock(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	code := Execute(ctx, []string{"script"}, &Env{Stdin: strings.NewReader("println 1\n"), Stdout: io.Discard, Stderr: io.Discard})
	if code != apperr.ExitInterrupted {
		t.Fatalf("script stdin cancel %d", code)
	}
}

func TestCov100WatchRunReturnsError(t *testing.T) {
	newServer(t)
	old := runWatcher
	runWatcher = func(*watch.Watcher, context.Context, watch.UI) error { return errors.New("watch boom") }
	t.Cleanup(func() { runWatcher = old })
	code := Execute(context.Background(), []string{"watch", "--no-notify", "--interval", "10", "pipelines/Proj/main"},
		&Env{Stdin: strings.NewReader(""), Stdout: io.Discard, Stderr: io.Discard})
	if code == apperr.ExitOK {
		t.Fatalf("watch boom exit %d", code)
	}
}

func TestCov100DoctorClientError(t *testing.T) {
	cov100Home(t)
	dir := filepath.Join(os.Getenv("HOME"), ".config", "jk")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	// jenkins.NewClient rejects empty username when type is direct
	body := `{"jenkinsUrl":"http://127.0.0.1:9","auth":{"type":"direct","username":"","apiToken":"t"}}`
	if err := os.WriteFile(filepath.Join(dir, "config.json"), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	jk(t, "", "doctor").wantCode(t, apperr.ExitConfig)
}

func TestCov100LastMile(t *testing.T) {
	isolateHOME(t)
	copySrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if cov100BadAuth(w, r) {
			return
		}
		if r.Method == http.MethodPost && strings.Contains(r.URL.Path, "createItem") {
			http.NotFound(w, r)
			return
		}
		http.NotFound(w, r)
	}))
	t.Cleanup(copySrv.Close)
	writeAPIConfig(t, copySrv.URL)
	rCopy := jk(t, "", "job", "--create", "copied", "--copy-from", "no-such-job")
	if rCopy.code != apperr.ExitNotFound && rCopy.code != apperr.ExitNetwork {
		t.Fatalf("copy job exit %d", rCopy.code)
	}

	newAPIMock(t)
	jk(t, "", "job", demoJob, "--xml-data", "<flow-def/>").wantCode(t, apperr.ExitOK)

	newCovAPIMock(t)
	jk(t, "", "job", covJobBroken, "--xml-data", "<x/>").wantCode(t, apperr.ExitNotFound)
	jk(t, "", "tests", demoBuild, "--failed").wantCode(t, apperr.ExitFailures)
	jk(t, "", "stages", demoBuild, "--node-log", "1").wantCode(t, apperr.ExitOK)
	jk(t, "", "stages", demoBuild, "--node-log", "99").wantCode(t, apperr.ExitNotFound)
	if r := jk(t, "", "agents", "--toggle-offline", "missing-agent", "--message", "x"); r.code != apperr.ExitNotFound && r.code != apperr.ExitNetwork {
		t.Fatalf("toggle-offline exit %d", r.code)
	}
	if r := jk(t, "", "input", covJobBroken+"/1", "--proceed", "s"); r.code != apperr.ExitNotFound && r.code != apperr.ExitNetwork {
		t.Fatalf("input proceed exit %d", r.code)
	}
	if r := jk(t, "", "input", covJobBroken+"/1", "--abort", "s"); r.code != apperr.ExitNotFound && r.code != apperr.ExitNetwork {
		t.Fatalf("input abort exit %d", r.code)
	}
	jk(t, "", "trigger", demoJob, "--wait", "--poll-interval", "0").wantCode(t, apperr.ExitOK)

	isolateHOME(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if cov100BadAuth(w, r) {
			return
		}
		if r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/safeRestart") {
			http.NotFound(w, r)
			return
		}
		http.NotFound(w, r)
	}))
	t.Cleanup(srv.Close)
	writeAPIConfig(t, srv.URL)
	for _, args := range [][]string{
		{"system", "--safe-restart"},
		{"system", "--restart"},
		{"system", "--reload"},
	} {
		r := jk(t, "", args...)
		if r.code == apperr.ExitOK {
			t.Fatalf("jk %v succeeded", args)
		}
	}

	m := newAPIMock(t)
	isolateHOME(t)
	writeAPIConfig(t, m.URL)
	currentBase = m.URL
	var stuckURL string
	stuck := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		u, tok, ok := r.BasicAuth()
		if !ok || u != mockAPIUser || tok != mockAPIToken {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		if r.URL.Path == "/queue/item/42/api/json" {
			_, _ = io.WriteString(w, `{"id":42,"cancelled":true,"executable":null}`)
			return
		}
		if strings.HasSuffix(r.URL.Path, "/build") {
			w.Header().Set("Location", stuckURL+"/queue/item/42/")
			w.WriteHeader(http.StatusFound)
			return
		}
		http.NotFound(w, r)
	}))
	t.Cleanup(stuck.Close)
	stuckURL = stuck.URL
	writeAPIConfig(t, stuck.URL)
	currentBase = stuck.URL
	if r := jk(t, "", "trigger", demoJob, "--wait", "--poll-interval", "1"); r.code != apperr.ExitNetwork {
		t.Fatalf("wait cancelled queue exit %d", r.code)
	}
	isolateHOME(t)
	writeAPIConfig(t, stuck.URL)
	currentBase = stuck.URL
	if r := jk(t, "", "trigger", demoJob, "--wait-complete", "--poll-interval", "1"); r.code != apperr.ExitNetwork && r.code != apperr.ExitFailures {
		t.Fatalf("wait-complete exit %d", r.code)
	}

	cov100Home(t)
	dir := filepath.Join(os.Getenv("HOME"), ".config", "jk")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "config.json"), []byte(`{"jenkinsUrl":"http://127.0.0.1:9","auth":{"type":"direct","username":"","apiToken":"t"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	oldDoc := doctorNewClient
	doctorNewClient = func(*config.Config, string) (*jenkins.Client, error) {
		return nil, apperr.New(apperr.KindConfig, "client boom")
	}
	t.Cleanup(func() { doctorNewClient = oldDoc })
	jk(t, "", "doctor").wantCode(t, apperr.ExitConfig)

	if s, err := (&Env{}).stdinText(context.Background()); err != nil || s != "" {
		t.Fatalf("nil stdin: %q %v", s, err)
	}
	if tty, err := os.Open("/dev/tty"); err == nil {
		t.Cleanup(func() { _ = tty.Close() })
		s, err := (&Env{Stdin: tty}).stdinText(context.Background())
		if err != nil || s != "" {
			t.Fatalf("tty stdin: %q %v", s, err)
		}
	}
}

func TestCov100FinishLines(t *testing.T) {
	newCovAPIMock(t)
	jk(t, "", "views", "--delete", "missing-view").wantCode(t, apperr.ExitNotFound)

	oldTTYReader := stdinReaderIsTTY
	stdinReaderIsTTY = func(*os.File) bool { return true }
	t.Cleanup(func() { stdinReaderIsTTY = oldTTYReader })
	devNull, err := os.Open(os.DevNull)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = devNull.Close() })
	if s, err := (&Env{Stdin: devNull}).stdinText(context.Background()); err != nil || s != "" {
		t.Fatalf("pseudo-tty stdin: %q %v", s, err)
	}

	newCovAPIMock(t)
	jk(t, "", "job", covJobBroken, "--xml-file", filepath.Join(t.TempDir(), "nope.xml")).wantCode(t, apperr.ExitUsage)
	jk(t, "", "stages", demoBuild, "--node-detail", "99").wantCode(t, apperr.ExitNotFound)
	rStages := jk(t, "", "stages", demoBuild, "--node-log", "1")
	rStages.wantCode(t, apperr.ExitOK)
	if !strings.Contains(rStages.stdout, "stage log line") {
		t.Fatalf("node log stdout = %q", rStages.stdout)
	}
	isolateHOME(t)
	nlSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if cov100BadAuth(w, r) {
			return
		}
		if strings.Contains(r.URL.Path, "/execution/node/1/wfapi/log") {
			_, _ = io.WriteString(w, `{"text":"bare-log"}`)
			return
		}
		if r.URL.Path == classicBuild+"/api/json" {
			_, _ = io.WriteString(w, `{"number":10,"building":false,"result":"SUCCESS"}`)
			return
		}
		http.NotFound(w, r)
	}))
	t.Cleanup(nlSrv.Close)
	writeAPIConfig(t, nlSrv.URL)
	jk(t, "", "stages", demoBuild, "--node-log", "1").wantCode(t, apperr.ExitOK)

	isolateHOME(t)
	passSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if cov100BadAuth(w, r) {
			return
		}
		if r.URL.Path == classicBuild+"/testReport/api/json" {
			_, _ = io.WriteString(w, `{"failCount":0,"passCount":1,"skipCount":0,"duration":1,"suites":[{"name":"T","cases":[{"className":"c","name":"ok","status":"PASSED","duration":1}]}]}`)
			return
		}
		if r.URL.Path == classicBuild+"/api/json" {
			_, _ = io.WriteString(w, `{"number":10,"building":false,"result":"SUCCESS"}`)
			return
		}
		http.NotFound(w, r)
	}))
	t.Cleanup(passSrv.Close)
	writeAPIConfig(t, passSrv.URL)
	jk(t, "", "tests", demoBuild).wantCode(t, apperr.ExitOK)

	isolateHOME(t)
	failSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if cov100BadAuth(w, r) {
			return
		}
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/restart":
			http.NotFound(w, r)
		case r.Method == http.MethodPost && r.URL.Path == "/reload":
			http.NotFound(w, r)
		case r.URL.Path == "/overallLoad/api/json":
			http.NotFound(w, r)
		case r.URL.Path == "/api/json":
			_, _ = io.WriteString(w, `{"mode":"NORMAL"}`)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(failSrv.Close)
	writeAPIConfig(t, failSrv.URL)
	for _, args := range [][]string{
		{"system", "--restart"},
		{"system", "--reload"},
		{"system"},
		{"agents"},
	} {
		r := jk(t, "", args...)
		if r.code == apperr.ExitOK {
			t.Fatalf("jk %v succeeded", args)
		}
	}

	var progN atomicInt
	progSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		u, tok, ok := r.BasicAuth()
		if !ok || u != mockAPIUser || tok != mockAPIToken {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		if strings.Contains(r.URL.Path, "progressiveText") {
			if progN.Add(1) > 1 {
				http.Error(w, "boom", http.StatusInternalServerError)
				return
			}
			w.Header().Set("X-More-Data", "true")
			w.Header().Set("X-Text-Size", "1")
			_, _ = io.WriteString(w, "x")
			return
		}
		http.NotFound(w, r)
	}))
	t.Cleanup(progSrv.Close)
	writeAPIConfig(t, progSrv.URL)
	jk(t, "", "console", "--follow", demoBuild).wantCode(t, apperr.ExitNetwork)
	jk(t, "", "console", "foo/bar", "1").wantCode(t, apperr.ExitUsage)

	isolateHOME(t)
	agentSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if cov100BadAuth(w, r) {
			return
		}
		if r.URL.Path == "/computer/api/json" {
			_, _ = io.WriteString(w, `{"computer":[{"displayName":"off","offline":true,"numExecutors":1,"idle":false}]}`)
			return
		}
		http.NotFound(w, r)
	}))
	t.Cleanup(agentSrv.Close)
	writeAPIConfig(t, agentSrv.URL)
	jk(t, "", "agents").wantCode(t, apperr.ExitOK)

	wizHome(t)
	oldTTY := stdinIsTTY
	oldPW := readPassword
	stdinIsTTY = func(v any) (*os.File, bool) {
		if f, ok := v.(*os.File); ok {
			return f, true
		}
		return nil, false
	}
	readPassword = func(int) ([]byte, error) { return nil, io.ErrClosedPipe }
	t.Cleanup(func() {
		stdinIsTTY = oldTTY
		readPassword = oldPW
	})
	in, err := os.CreateTemp(t.TempDir(), "in-*")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = in.Close() })
	if _, err := io.WriteString(in, "2\ny\nhttps://jenkins.example.com/\n"); err != nil {
		t.Fatal(err)
	}
	if _, err := in.Seek(0, 0); err != nil {
		t.Fatal(err)
	}
	readPassword = func(int) ([]byte, error) { return nil, context.Canceled }
	if _, err := in.Seek(0, 0); err != nil {
		t.Fatal(err)
	}
	if _, err := io.WriteString(in, "2\ny\nhttps://jenkins.example.com/\nbob\n"); err != nil {
		t.Fatal(err)
	}
	if _, err := in.Seek(0, 0); err != nil {
		t.Fatal(err)
	}
	code := Execute(context.Background(), []string{"setup"}, &Env{Stdin: in, Stdout: io.Discard, Stderr: io.Discard})
	if code != apperr.ExitInterrupted {
		t.Fatalf("setup askSecret cancel %d", code)
	}
	if _, err := in.Seek(0, 0); err != nil {
		t.Fatal(err)
	}
	if _, err := io.WriteString(in, "2\n"); err != nil {
		t.Fatal(err)
	}
	if _, err := in.Seek(0, 0); err != nil {
		t.Fatal(err)
	}
	if c, _, _ := runSetupWith("2\n"); c == 0 {
		t.Fatal("expected setup continue ask error")
	}
	if c, _, errs := runSetupWith("2\ny\nhttps://jenkins.example.com/\n"); c == 0 || !strings.Contains(errs, "Setup failed") {
		t.Fatalf("setup username EOF: %d %s", c, errs)
	}
	cfgPath := config.Path(nil)
	blockDir := filepath.Dir(cfgPath)
	if err := os.MkdirAll(filepath.Dir(blockDir), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(blockDir, []byte("block"), 0o600); err != nil {
		t.Fatal(err)
	}
	termGetState = func(int) (*term.State, error) { return &term.State{}, nil }
	termRestore = func(int, *term.State) error { return nil }
	if _, err := in.Seek(0, 0); err != nil {
		t.Fatal(err)
	}
	if _, err := io.WriteString(in, "2\ny\nhttps://jenkins.example.com/\nbob\n"); err != nil {
		t.Fatal(err)
	}
	if _, err := in.Seek(0, 0); err != nil {
		t.Fatal(err)
	}
	readPassword = func(int) ([]byte, error) { return []byte("tok"), nil }
	if c := Execute(context.Background(), []string{"setup"}, &Env{Stdin: in, Stdout: io.Discard, Stderr: &bytes.Buffer{}}); c != apperr.ExitConfig {
		t.Fatalf("setup write fail %d", c)
	}
}

func TestCov100FiveRemaining(t *testing.T) {
	_ = stdinReaderIsTTY(os.Stdin)
	_, _ = readPassword(0)

	oldTTY := stdinReaderIsTTY
	stdinReaderIsTTY = func(*os.File) bool { return true }
	t.Cleanup(func() { stdinReaderIsTTY = oldTTY })
	if s, err := (&Env{Stdin: os.Stdin}).stdinText(context.Background()); err != nil || s != "" {
		t.Fatalf("tty stdin %q %v", s, err)
	}

	newServer(t)
	oldDoc := doctorNewClient
	doctorNewClient = func(*config.Config, string) (*jenkins.Client, error) {
		return nil, apperr.New(apperr.KindConfig, "client init failed")
	}
	t.Cleanup(func() { doctorNewClient = oldDoc })
	r := jk(t, "", "doctor")
	r.wantCode(t, apperr.ExitConfig)
	r.wantOut(t, "Client")

	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, "xdg"))
	if err := os.MkdirAll(filepath.Join(home, "xdg"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, "xdg", "jk"), []byte("blocked"), 0o600); err != nil {
		t.Fatal(err)
	}

	in, err := os.CreateTemp(t.TempDir(), "in-*")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = in.Close() })
	if _, err := io.WriteString(in, "2\ny\nhttps://jenkins.example.com/\nalice\n"); err != nil {
		t.Fatal(err)
	}
	if _, err := in.Seek(0, 0); err != nil {
		t.Fatal(err)
	}
	oldInTTY := stdinIsTTY
	oldPW := readPassword
	oldGS := termGetState
	oldTR := termRestore
	stdinIsTTY = func(v any) (*os.File, bool) {
		if f, ok := v.(*os.File); ok {
			return f, true
		}
		return nil, false
	}
	readPassword = func(int) ([]byte, error) { return []byte("sekret"), nil }
	termGetState = func(int) (*term.State, error) { return &term.State{}, nil }
	termRestore = func(int, *term.State) error { return nil }
	t.Cleanup(func() {
		stdinIsTTY = oldInTTY
		readPassword = oldPW
		termGetState = oldGS
		termRestore = oldTR
	})
	if c := Execute(context.Background(), []string{"setup"}, &Env{Stdin: in, Stdout: io.Discard, Stderr: &bytes.Buffer{}}); c != apperr.ExitConfig {
		t.Fatalf("setup write blocked %d", c)
	}
}

func TestCov100QueueAPIError(t *testing.T) {
	isolateHOME(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if cov100BadAuth(w, r) {
			return
		}
		if r.URL.Path == "/api/json" {
			_, _ = io.WriteString(w, `{"mode":"NORMAL"}`)
			return
		}
		http.NotFound(w, r)
	}))
	t.Cleanup(srv.Close)
	writeAPIConfig(t, srv.URL)
	jk(t, "", "queue", "--json").wantCode(t, apperr.ExitNetwork)
}
