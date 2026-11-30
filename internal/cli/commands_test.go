package cli

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/aaronshaf/jk/internal/apperr"
	"github.com/aaronshaf/jk/internal/fakejenkins"
)

const projMain10 = "pipelines/Proj/main/10"

func TestBuildHuman(t *testing.T) {
	newServer(t)
	r := jk(t, "", "build", projMain10)
	r.wantCode(t, 0)
	r.wantOut(t, "Build Information:", "\u2713 Build - SUCCESS", "\u2717 Tests & <Lint> - FAILURE", "\u26A0 Flaky - UNSTABLE", "\u25CB Deploy - RUNNING",
		"Total nodes: 4", "Successful: 1", "Failed: 1")
	r.noOut(t, "ID:")
}

func TestBuildVerbose(t *testing.T) {
	newServer(t)
	r := jk(t, "", "build", "--verbose", projMain10)
	r.wantCode(t, 0)
	r.wantOut(t, "ID: 5", "State: FINISHED", "Duration: 1m 5s", "Duration: 1h 2m 5s")
}

func TestBuildJSONAndXML(t *testing.T) {
	newServer(t)
	r := jk(t, "", "build", "--json", projMain10)
	r.wantCode(t, 0)
	var nodes []map[string]any
	if err := json.Unmarshal([]byte(r.stdout), &nodes); err != nil {
		t.Fatalf("invalid JSON: %v\n%s", err, r.stdout)
	}
	if len(nodes) != 4 || nodes[3]["result"] != nil || nodes[3]["startTime"] != nil || nodes[3]["durationInMillis"] != nil {
		t.Errorf("unexpected nodes: %v", nodes)
	}
	if !strings.Contains(r.stdout, `"displayName": "Tests & <Lint>"`) {
		t.Errorf("HTML must not be escaped in JSON:\n%s", r.stdout)
	}

	x := jk(t, "", "build", "--xml", projMain10)
	x.wantCode(t, 0)
	x.wantOut(t, `<nodes count="4">`, "<displayName>Tests &amp; &lt;Lint&gt;</displayName>", "<durationInMillis>65000</durationInMillis>")
	// A node without a duration must not render "null".
	x.noOut(t, "null")
}

func TestBuildErrors(t *testing.T) {
	newServer(t)
	cases := []struct {
		name string
		args []string
		code int
		msg  string
	}{
		{"not found", []string{"build", "pipelines/Proj/nope/1"}, apperr.ExitNotFound, "Build not found: pipelines/Proj/nope/1"},
		{"bad locator", []string{"build", "garbage"}, apperr.ExitUsage, "Invalid locator format"},
		{"traversal", []string{"build", "pipelines/../x/1"}, apperr.ExitUsage, "invalid characters"},
		{"server error", []string{"build", "pipelines/Proj/boom/5"}, apperr.ExitNetwork, "HTTP 500"},
		{"json and xml", []string{"build", "--json", "--xml", projMain10}, apperr.ExitUsage, "none of the others can be"},
		{"unknown flag", []string{"build", "--bogus", projMain10}, apperr.ExitUsage, "unknown flag"},
		{"missing arg", []string{"build"}, apperr.ExitUsage, "Missing required argument <build>"},
		{"too many args", []string{"build", "a", "b"}, apperr.ExitUsage, "accepts at most 1 arg"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r := jk(t, "", c.args...)
			r.wantCode(t, c.code)
			r.wantErr(t, c.msg)
			if r.stdout != "" {
				t.Errorf("stdout should be empty on error, got %q", r.stdout)
			}
		})
	}
}

func TestCodyJobWithSpaceInFolder(t *testing.T) {
	newServer(t)
	r := jk(t, "", "build", "https://jenkins.inst-ci.net/job/App%20Fundamentals/job/sentry-inst_jobs/43/")
	r.wantCode(t, 0)
	r.wantOut(t, "Spaced Failure")

	f := jk(t, "", "failures", "https://jenkins.inst-ci.net/job/App%20Fundamentals/job/sentry-inst_jobs/43/")
	f.wantCode(t, apperr.ExitFailures)
	f.wantOut(t, "For build sentry-inst_jobs/43:", "/blue/organizations/jenkins/pipelines/App%20Fundamentals/sentry-inst_jobs/detail/sentry-inst_jobs/43/pipeline/3")
}

func TestStdinLocator(t *testing.T) {
	newServer(t)
	r := jk(t, "  "+projMain10+"\n\n", "build")
	r.wantCode(t, 0)
	r.wantOut(t, "Total nodes: 4")

	// A positional argument wins over stdin.
	r = jk(t, "pipelines/Proj/nope/1", "build", projMain10)
	r.wantCode(t, 0)

	r = jk(t, "   \n", "build")
	r.wantCode(t, apperr.ExitUsage)
}

func TestBuilds(t *testing.T) {
	srv := newServer(t)
	var gotLimit string
	srv.Runs = func(_, limit string) (int, string) { gotLimit = limit; return 200, `[]` }

	r := jk(t, "", "builds", "https://j.example.com/job/Proj/job/main/", "--limit", "7")
	r.wantCode(t, 0)
	r.wantOut(t, "No builds found.")
	if gotLimit != "7" {
		t.Errorf("limit = %q, want 7", gotLimit)
	}

	r = jk(t, "", "builds", "pipelines/Proj/main", "--limit", "500")
	r.wantCode(t, 0)
	r.wantErr(t, "Limit capped at 100")
	if gotLimit != "100" {
		t.Errorf("limit = %q, want 100", gotLimit)
	}
}

func TestBuildsOutputs(t *testing.T) {
	newServer(t)
	r := jk(t, "", "builds", "pipelines/Proj/main")
	r.wantCode(t, 0)
	r.wantOut(t, "Recent Builds:", "\u2717 #12  FAILURE  2m 5s", "\u2713 #11  SUCCESS  -", "\u25CB #10  RUNNING  -", "\u2192 /blue/rest/organizations/jenkins/pipelines/Proj/pipelines/main/runs/12/")
	r.noOut(t, "abcdef1")

	v := jk(t, "", "builds", "pipelines/Proj/main", "-v")
	v.wantOut(t, "abcdef1 Fix the thing & more <b>")

	u := jk(t, "", "builds", "pipelines/Proj/main", "--urls")
	u.wantCode(t, 0)
	if lines := strings.Split(strings.TrimSpace(u.stdout), "\n"); len(lines) != 3 {
		t.Errorf("--urls lines = %d, want 3:\n%s", len(lines), u.stdout)
	}

	j := jk(t, "", "builds", "pipelines/Proj/main", "--json")
	var got []map[string]any
	if err := json.Unmarshal([]byte(j.stdout), &got); err != nil {
		t.Fatal(err)
	}
	if got[0]["url"] == "" || got[2]["changeSet"] == nil || len(got[0]["causes"].([]any)) != 1 {
		t.Errorf("unexpected builds JSON: %v", got)
	}

	f := jk(t, "", "builds", "pipelines/Proj/main", "--format", "json")
	if f.stdout != j.stdout {
		t.Error("--format json should equal --json")
	}
	x := jk(t, "", "builds", "pipelines/Proj/main", "--xml")
	x.wantOut(t, "<id>12</id>", "<message><![CDATA[Fix the thing & more <b>]]></message>", "<durationInMillis>125000</durationInMillis>")
	x.noOut(t, "<durationInMillis>0")

	bad := jk(t, "", "builds", "pipelines/Proj/main", "--format", "yaml")
	bad.wantCode(t, apperr.ExitUsage)
	bad.wantErr(t, "Invalid --format")

	zero := jk(t, "", "builds", "pipelines/Proj/main", "--limit", "0")
	zero.wantCode(t, apperr.ExitUsage)
}

func TestBuildsEmptyFormats(t *testing.T) {
	newServer(t)
	r := jk(t, "", "builds", "pipelines/Proj/empty", "--json")
	r.wantCode(t, 0)
	if strings.TrimSpace(r.stdout) != "[]" {
		t.Errorf("empty JSON = %q", r.stdout)
	}
	if u := jk(t, "", "builds", "pipelines/Proj/empty", "--urls"); u.stdout != "" || u.code != 0 {
		t.Errorf("--urls on empty should print nothing: %q (%d)", u.stdout, u.code)
	}
	bad := jk(t, "", "builds", "pipelines/Proj/badjson")
	bad.wantCode(t, apperr.ExitInternal)
	bad.wantErr(t, "Failed to validate Jenkins API response")
}

func TestFailuresRecursiveDefault(t *testing.T) {
	newServer(t)
	r := jk(t, "", "failures", projMain10)
	r.wantCode(t, apperr.ExitFailures)
	r.wantOut(t, "For build main/10:", "Tests & <Lint> (FAILURE)", "For build sub/3:", "Sub Failure (FAILURE)", "/pipeline/6", "/pipeline/9")
	// The sub-build links back to main/10: the visited set must stop the loop.
	if n := strings.Count(r.stdout, "Tests & <Lint> (FAILURE)"); n != 1 {
		t.Errorf("main failure printed %d times, want 1", n)
	}
}

func TestFailuresShallowAndGreen(t *testing.T) {
	newServer(t)
	r := jk(t, "", "failures", "--shallow", projMain10)
	r.wantCode(t, apperr.ExitFailures)
	r.noOut(t, "Sub Failure")

	g := jk(t, "", "failures", "pipelines/Proj/green/1")
	g.wantCode(t, 0)
	g.wantOut(t, "No failures found!")

	gj := jk(t, "", "failures", "--json", "pipelines/Proj/green/1")
	gj.wantCode(t, 0)
	if strings.TrimSpace(gj.stdout) != "[]" {
		t.Errorf("green JSON = %q", gj.stdout)
	}
}

func TestFailuresConsoleModes(t *testing.T) {
	newServer(t)
	path := "pipelines/Proj/main/10"

	tail := jk(t, "", "failures", "--shallow", "--tail", "2", "--json", path)
	tail.wantCode(t, apperr.ExitFailures)
	var reports []map[string]any
	if err := json.Unmarshal([]byte(tail.stdout), &reports); err != nil {
		t.Fatal(err)
	}
	if reports[0]["consoleOutput"] != "ERROR: widget exploded\ndone" {
		t.Errorf("tail output = %q", reports[0]["consoleOutput"])
	}

	full := jk(t, "", "failures", "--shallow", "--full", "--json", path)
	if !strings.Contains(full.stdout, "Started by user tester") {
		t.Errorf("--full should include the whole log:\n%s", full.stdout)
	}

	grep := jk(t, "", "failures", "--shallow", "--grep", "fatal|started", "--json", path)
	json.Unmarshal([]byte(grep.stdout), &reports)
	if reports[0]["consoleOutput"] != "Started by user tester\nFatal: cannot continue" {
		t.Errorf("grep output = %q (case-insensitive match expected)", reports[0]["consoleOutput"])
	}

	smart := jk(t, "", "failures", "--shallow", "--smart", "--json", path)
	json.Unmarshal([]byte(smart.stdout), &reports)
	// Error lines first (deduplicated), then the tail not already present.
	want := "ERROR: widget exploded\nFatal: cannot continue\nStarted by user tester\ncompiling\ndoing things\nfinishing\ndone"
	if reports[0]["consoleOutput"] != want {
		t.Errorf("smart output = %q\nwant %q", reports[0]["consoleOutput"], want)
	}

	human := jk(t, "", "failures", "--shallow", "--tail", "1", path)
	human.wantOut(t, "--- Console Output ---", "     done", "--- End Output ---")

	none := jk(t, "", "failures", "--shallow", "--json", path)
	if strings.Contains(none.stdout, "consoleOutput") {
		t.Error("console output must be omitted unless requested")
	}
}

func TestFailuresXML(t *testing.T) {
	newServer(t)
	r := jk(t, "", "failures", "--shallow", "--smart", "--xml", projMain10)
	r.wantCode(t, apperr.ExitFailures)
	r.wantOut(t, `<failures mode="smart">`, "<totalFailures>1</totalFailures>", "<smartMode>true</smartMode>", "<pipeline>main</pipeline>",
		"<buildNumber>10</buildNumber>", "<consoleOutput><![CDATA[", "]]></consoleOutput>")

	g := jk(t, "", "failures", "--shallow", "--grep", `a&b<c`, "--xml", projMain10)
	g.wantOut(t, "<grepPattern>a&amp;b&lt;c</grepPattern>", `mode="grep"`)

	tl := jk(t, "", "failures", "--shallow", "--tail", "3", "--format", "xml", projMain10)
	tl.wantOut(t, `mode="tail"`, "<tailLines>3</tailLines>")
}

func TestFailuresArgumentErrors(t *testing.T) {
	newServer(t)
	for _, args := range [][]string{
		{"failures", "--grep", "(", projMain10},
		{"failures", "--grep", strings.Repeat("a", 201), projMain10},
		{"failures", "--tail", "0", projMain10},
		{"failures", "--tail", "abc", projMain10},
	} {
		r := jk(t, "", args...)
		r.wantCode(t, apperr.ExitUsage)
	}
}

func TestFailuresNoBackrefReDoS(t *testing.T) {
	newServer(t)
	// A classic catastrophic pattern runs in linear time under RE2.
	r := jk(t, "", "failures", "--shallow", "--grep", "(a+)+$", "--json", projMain10)
	r.wantCode(t, apperr.ExitFailures)
}

func TestConsole(t *testing.T) {
	newServer(t)
	r := jk(t, "", "console", projMain10, "6")
	r.wantCode(t, 0)
	if r.stdout != fakejenkins.Console+"\n" {
		t.Errorf("console output = %q", r.stdout)
	}

	u := jk(t, "", "console", "https://j.example.com/blue/organizations/jenkins/pipelines/Proj/pipelines/sub/detail/sub/3/pipeline/9")
	u.wantCode(t, 0)
	u.wantOut(t, "sub build log")

	p := jk(t, "https://j.example.com/blue/organizations/jenkins/pipelines/Proj/pipelines/sub/detail/sub/3/pipeline/9\n", "console")
	p.wantCode(t, 0)

	nf := jk(t, "", "console", projMain10, "999")
	nf.wantCode(t, apperr.ExitNotFound)
	nf.wantErr(t, "Node not found: 999")

	bad := jk(t, "", "console", "https://j.example.com/nothing")
	bad.wantCode(t, apperr.ExitUsage)
}

func TestStopAndRetrigger(t *testing.T) {
	srv := newServer(t)
	loc := "https://j.example.com/job/Proj/job/main/10/"

	r := jk(t, "", "stop", loc)
	r.wantCode(t, 0)
	r.wantOut(t, "\u2713 Build stopped")

	j := jk(t, "", "stop", "--json", loc)
	j.wantCode(t, 0)
	if strings.TrimSpace(j.stdout) != "{\n  \"status\": \"ok\",\n  \"action\": \"stop\"\n}" {
		t.Errorf("stop JSON = %q", j.stdout)
	}
	x := jk(t, "", "stop", "--xml", loc)
	if x.stdout != "<?xml version=\"1.0\" encoding=\"UTF-8\"?>\n<result status=\"ok\" action=\"stop\"/>\n" {
		t.Errorf("stop XML = %q", x.stdout)
	}

	rt := jk(t, "", "retrigger", loc)
	rt.wantCode(t, 0)
	rt.wantOut(t, "\u2713 Retrigger queued")
	st := jk(t, "", "retrigger", "--stage", "JavaScript Tests", "--json", loc)
	st.wantCode(t, 0)

	posts := srv.Posts()
	want := []string{
		"/job/Proj/job/main/10/stop",
		"/job/Proj/job/main/10/stop",
		"/job/Proj/job/main/10/stop",
		"/blue/rest/organizations/jenkins/pipelines/Proj/main/runs/10/replay/",
		"/job/Proj/job/main/10/restart/restartPipeline",
	}
	if len(posts) != len(want) {
		t.Fatalf("posts = %v", posts)
	}
	for i := range want {
		if posts[i] != want[i] {
			t.Errorf("post %d = %q, want %q", i, posts[i], want[i])
		}
	}
}

func TestStopAndRetriggerErrors(t *testing.T) {
	newServer(t)
	cases := []struct {
		name string
		args []string
		code int
		msg  string
	}{
		{"login redirect", []string{"stop", "https://j/job/Proj/job/loginwall/1/"}, apperr.ExitAuth, "redirected to login page"},
		{"forbidden", []string{"stop", "https://j/job/Proj/job/readonly/1/"}, apperr.ExitAuth, "may not have write access"},
		{"not found", []string{"retrigger", "https://j/job/Proj/job/ghost/1/"}, apperr.ExitNotFound, "Build not found"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r := jk(t, "", c.args...)
			r.wantCode(t, c.code)
			r.wantErr(t, c.msg)
		})
	}

	j := jk(t, "", "stop", "--json", "-v", "https://j/job/Proj/job/readonly/1/")
	j.wantCode(t, apperr.ExitAuth)
	var payload map[string]string
	if err := json.Unmarshal([]byte(j.stderr), &payload); err != nil {
		t.Fatalf("stderr is not JSON: %v\n%s", err, j.stderr)
	}
	if payload["status"] != "error" || payload["action"] != "stop" || payload["url"] == "" {
		t.Errorf("payload = %v", payload)
	}
	if strings.Count(j.stderr, "may not have write access") != 1 {
		t.Errorf("error must be printed once:\n%s", j.stderr)
	}

	x := jk(t, "", "retrigger", "--xml", "https://j/job/Proj/job/ghost/1/")
	x.wantCode(t, apperr.ExitNotFound)
	x.wantErr(t, `<result status="error" action="retrigger">`, "<message>Build not found")
}

func TestAuthAndNetworkExitCodes(t *testing.T) {
	srv := newServer(t)

	// Wrong token.
	t.Setenv("JENKINS_URL", "")
	bad := strings.Replace(srv.ConfigJSON(), fakejenkinsToken(), "wrong", 1)
	writeConfig(t, bad)
	r := jk(t, "", "build", projMain10)
	r.wantCode(t, apperr.ExitAuth)
	r.wantErr(t, "Authentication failed")

	// Unreachable server.
	srv.Close()
	writeConfig(t, srv.ConfigJSON())
	n := jk(t, "", "build", projMain10, "-v")
	n.wantCode(t, apperr.ExitNetwork)
	n.wantErr(t, "Failed to fetch from Jenkins", "URL: ", "Cause: ")
}

func TestConfigErrors(t *testing.T) {
	setupHome(t, nil)
	r := jk(t, "", "build", projMain10)
	r.wantCode(t, apperr.ExitConfig)
	r.wantErr(t, "Config file not found", "jk setup")

	writeConfig(t, "{not json")
	jk(t, "", "build", projMain10).wantCode(t, apperr.ExitConfig)

	writeConfig(t, `{"jenkinsUrl":"ftp://x","auth":{"type":"env"}}`)
	jk(t, "", "build", projMain10).wantCode(t, apperr.ExitConfig)

	writeConfig(t, `{"auth":{"type":"direct","username":"","apiToken":"x"}}`)
	jk(t, "", "build", projMain10).wantCode(t, apperr.ExitConfig)

	writeConfig(t, `{"auth":{"type":"env"}}`)
	jk(t, "", "build", projMain10).wantErr(t, "Jenkins URL not configured")

	t.Setenv("JENKINS_URL", "http://127.0.0.1:1/")
	e := jk(t, "", "build", projMain10)
	e.wantCode(t, apperr.ExitConfig)
	e.wantErr(t, "JENKINS_USERNAME or JENKINS_API_TOKEN not set")
}

func TestEnvAuth(t *testing.T) {
	srv := fakejenkins.New()
	t.Cleanup(srv.Close)
	setupHome(t, nil)
	writeConfig(t, `{"auth":{"type":"env"}}`)
	t.Setenv("JENKINS_URL", srv.URL+"/")
	t.Setenv("JENKINS_USERNAME", fakejenkins.Username)
	t.Setenv("JENKINS_API_TOKEN", fakejenkins.Token)
	jk(t, "", "build", projMain10).wantCode(t, 0)
}

func TestMissingConfigDoesNotMaskUsageErrors(t *testing.T) {
	setupHome(t, nil)
	jk(t, "", "build").wantCode(t, apperr.ExitUsage)
}

func TestHelpVersionSchema(t *testing.T) {
	setupHome(t, nil)
	g := jk(t, "", "help")
	g.wantCode(t, 0)
	g.wantOut(t, "jk - Modern Jenkins CLI", "Exit Codes:", "--version")
	g.noOut(t, `echo "123"`, "«")

	for _, name := range []string{"setup", "build", "builds", "failures", "console", "watch", "stop", "retrigger", "schema"} {
		h := jk(t, "", "help", name)
		h.wantCode(t, 0)
		h.wantOut(t, "jk "+name)
		h.noOut(t, "«", "»")
		short := jk(t, "", name, "--help")
		short.wantCode(t, 0)
		if short.stdout != h.stdout {
			t.Errorf("%s --help differs from help %s", name, name)
		}
	}
	jk(t, "", "-h").wantOut(t, "Modern Jenkins CLI")
	jk(t, "", "").wantOut(t, "Modern Jenkins CLI")

	v := jk(t, "", "--version")
	v.wantCode(t, 0)
	v.wantOut(t, "jk ")

	s := jk(t, "", "schema")
	s.wantCode(t, 0)
	var schemas map[string]json.RawMessage
	if err := json.Unmarshal([]byte(s.stdout), &schemas); err != nil {
		t.Fatalf("schema is not JSON: %v", err)
	}
	for _, k := range []string{"build", "builds", "failures", "stop", "retrigger"} {
		if _, ok := schemas[k]; !ok {
			t.Errorf("schema missing %q", k)
		}
	}

	u := jk(t, "", "frobnicate")
	u.wantCode(t, apperr.ExitUsage)
	u.wantErr(t, "unknown command")
}
