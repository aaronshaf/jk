package cli

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/aaronshaf/jk/internal/apperr"
	"github.com/aaronshaf/jk/internal/config"
)

const (
	covJobEmpty      = "pipelines/Demo/empty"
	covJobBroken     = "pipelines/Demo/broken"
	covJobParent     = "pipelines/Demo"
	covClassicEmpty  = "/job/Demo/job/empty"
	covClassicBroken = "/job/Demo/job/broken"
	covBuildEmpty    = covClassicEmpty + "/9"
)

func newCovAPIMock(t *testing.T) *apiMock {
	t.Helper()
	isolateHOME(t)
	m := &apiMock{}
	m.Server = httptest.NewServer(http.HandlerFunc(m.serveCov))
	t.Cleanup(m.Close)
	writeAPIConfig(t, m.URL)
	currentBase = m.URL
	return m
}

func (m *apiMock) serveCov(w http.ResponseWriter, r *http.Request) {
	if !m.authOK(r) {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	if covAPIRoute(m, w, r) {
		return
	}
	m.serve(w, r)
}

func covAPIRoute(m *apiMock, w http.ResponseWriter, r *http.Request) bool {
	p := r.URL.Path
	q := r.URL.RawQuery

	switch r.Method {
	case http.MethodPost:
		switch {
		case strings.HasPrefix(p, covClassicBroken), strings.Contains(p, "/computer/missing-agent/"), strings.Contains(p, "/view/missing-view/"):
			http.NotFound(w, r)
			return true
		case p == classicJob+"/description", p == covClassicEmpty+"/description":
			w.WriteHeader(http.StatusOK)
			return true
		case p == classicJob+"/doWipeOutWorkspace", p == covClassicEmpty+"/doWipeOutWorkspace":
			w.WriteHeader(http.StatusOK)
			return true
		case p == "/restart", p == "/reload":
			w.WriteHeader(http.StatusFound)
			return true
		case p == "/scriptText":
			w.Header().Set("Content-Type", "text/plain")
			_, _ = io.WriteString(w, "no-newline")
			return true
		case p == "/job/Demo/createItem":
			w.WriteHeader(http.StatusOK)
			return true
		case strings.HasSuffix(p, "/stop"):
			w.WriteHeader(http.StatusOK)
			return true
		case strings.Contains(p, "/replay/"):
			w.WriteHeader(http.StatusFound)
			return true
		}
	case http.MethodGet:
		switch {
		case p == classicJob+"/wfapi/runs":
			m.writeJSON(w, 200, `[{"id":"10","name":"#10","status":"SUCCESS","durationMillis":500}]`)
			return true
		case p == covClassicEmpty+"/wfapi/runs":
			m.writeJSON(w, 200, `[]`)
			return true
		case p == covClassicBroken+"/wfapi/runs":
			http.NotFound(w, r)
			return true
		case p == covClassicBroken+"/api/json":
			http.NotFound(w, r)
			return true
		case strings.Contains(p, "/Demo/main/runs/10/nodes/6/log"):
			w.Header().Set("Content-Type", "text/plain")
			_, _ = io.WriteString(w, "node log\n")
			return true
		case strings.Contains(p, "/Demo/main/runs/10/nodes/"):
			m.writeJSON(w, 200, `[{"id":"6","displayName":"Build","result":"FAILURE","state":"FINISHED","actions":[]}]`)
			return true
		case strings.Contains(p, "/Demo/main/runs/11/nodes/"):
			m.writeJSON(w, 200, `[]`)
			return true
		case strings.Contains(p, "/Demo/main/runs/") && strings.HasSuffix(strings.Split(p, "?")[0], "/"):
			m.writeJSON(w, 200, `[{"id":"10","result":"SUCCESS","state":"FINISHED","_links":{"self":{"href":"/runs/10"}}}]`)
			return true
		case strings.Contains(p, "/Demo/main/runs/10"):
			m.writeJSON(w, 200, `[{"id":"10","result":"FAILURE","state":"FINISHED","_links":{"self":{"href":"/runs/10"}},"changeSet":[{"commitId":"abc","msg":"wip"}]}]`)
			return true
		case p == "/blue/rest/organizations/jenkins/":
			w.WriteHeader(http.StatusOK)
			return true
		case p == "/api/boom":
			http.Error(w, "boom", http.StatusInternalServerError)
			return true
		case p == "/api/plain":
			w.Header().Set("Content-Type", "text/plain")
			_, _ = io.WriteString(w, "plain-text-no-nl")
			return true
		case p == "/api/unauth":
			http.Error(w, "no", http.StatusUnauthorized)
			return true
		case p == "/api/redirect":
			w.Header().Set("Location", "/somewhere")
			w.WriteHeader(http.StatusFound)
			return true
		case p == "/computer/missing-agent/api/json":
			http.NotFound(w, r)
			return true
		case p == "/view/missing-view/api/json":
			http.NotFound(w, r)
			return true
		case p == classicBuild+"/execution/node/1/wfapi/describe":
			m.writeJSON(w, 200, `{"id":"1","name":"Build","status":"SUCCESS","stageFlowNodes":[{"id":"2","name":"sh","status":"SUCCESS"}]}`)
			return true
		case p == classicBuild+"/api/json" && strings.Contains(q, "changeSets"):
			m.writeJSON(w, 200, `{"changeSets":[{"items":[{"commitId":"abcdef01","msg":"fix bug","author":{"fullName":"Bob"}}]}]}`)
			return true
		case p == covBuildEmpty+"/api/json" && strings.Contains(q, "changeSets"):
			m.writeJSON(w, 200, `{"changeSets":[{"items":[]}]}`)
			return true
		case p == covBuildEmpty+"/api/json":
			http.NotFound(w, r)
			return true
		case p == classicBuild+"/artifact/*zip*/archive.zip":
			w.Header().Set("Content-Type", "application/zip")
			_, _ = io.WriteString(w, "PK\x03\x04mockzip")
			return true
		case p == classicJob+"/lastBuild/buildNumber", p == classicJob+"/lastSuccessfulBuild/buildNumber":
			w.Header().Set("Content-Type", "text/plain")
			_, _ = io.WriteString(w, "10\n")
			return true
		case p == classicJob+"/lastFailedBuild/buildNumber":
			http.NotFound(w, r)
			return true
		case p == "/computer/(built-in)/logText/progressiveText":
			w.Header().Set("Content-Type", "text/plain")
			_, _ = io.WriteString(w, "agent log line\n")
			return true
		case p == "/view/all/config.xml":
			w.Header().Set("Content-Type", "application/xml")
			_, _ = io.WriteString(w, "<hudson.model.AllView/>")
			return true
		case p == "/fingerprint/cafebabe/api/json":
			m.writeJSON(w, 200, `{"fileName":"artifact.bin","hash":"cafebabe"}`)
			return true
		case p == "/fingerprint/missing/api/json":
			http.NotFound(w, r)
			return true
		case strings.HasPrefix(p, "/credentials/store/system/api/json"):
			m.writeJSON(w, 200, `{"domains":{"_":{"urlName":"_","displayName":"Global"},"other":{"urlName":"other","displayName":"Other"}}}`)
			return true
		case p == "/credentials/store/system/domain/_/api/json" && strings.Contains(q, "tree"):
			m.writeJSON(w, 200, `{"credentials":[]}`)
			return true
		case p == "/label/unknown/api/json":
			http.NotFound(w, r)
			return true
		case p == "/user/nobody/api/json":
			http.NotFound(w, r)
			return true
		case p == covClassicEmpty+"/api/json":
			m.writeJSON(w, 200, `{"name":"empty","fullName":"Demo/empty","url":"/job/Demo/job/empty/","buildable":true}`)
			return true
		case strings.HasPrefix(p, covClassicBroken+"/") && strings.HasSuffix(p, "/api/json"):
			http.NotFound(w, r)
			return true
		case p == classicJob+"/11/api/json":
			m.writeJSON(w, 200, `{"number":11,"displayName":"#11","fullDisplayName":"Demo/main #11","url":"`+m.URL+classicJob+`/11/","building":false,"result":"SUCCESS","duration":100,"artifacts":[],"actions":[]}`)
			return true
		case p == classicJob+"/11/wfapi/pendingInputActions":
			m.writeJSON(w, 200, `[]`)
			return true
		}
	}
	return false
}

func TestCovAPIBranches(t *testing.T) {
	newCovAPIMock(t)

	runFormatTriplet(t, []string{"agents", "--set-config", "Built-In Node", "--xml-data", "<slave/>"},
		[]string{"✓"}, `"status": "ok"`, `<result status="ok"`)

	viewXML := filepath.Join(t.TempDir(), "view.xml")
	if err := os.WriteFile(viewXML, []byte("<listView/>"), 0o600); err != nil {
		t.Fatal(err)
	}
	runFormatTriplet(t, []string{"agents", "--set-config", "Built-In Node", "--xml-file", viewXML},
		[]string{"✓"}, `"agent-set-config"`, `action="agent-set-config"`)

	rLog := jk(t, "", "agents", "--log", "Built-In Node")
	rLog.wantCode(t, apperr.ExitOK)
	rLog.wantOut(t, "agent log line")

	rViewCfg := jk(t, "", "views", "--config", "all")
	rViewCfg.wantCode(t, apperr.ExitOK)
	rViewCfg.wantOut(t, "<hudson.model.AllView")

	runFormatTriplet(t, []string{"views", "--set-config", "all", "--xml-data", "<listView/>"},
		[]string{"✓"}, `"view-set-config"`, `action="view-set-config"`)

	rZip := jk(t, "", "artifacts", demoBuild, "--zip")
	rZip.wantCode(t, apperr.ExitOK)
	rZip.wantOut(t, "PK")

	zipOut := filepath.Join(t.TempDir(), "all.zip")
	rZipFile := jk(t, "", "artifacts", demoBuild, "--zip", "-o", zipOut)
	rZipFile.wantCode(t, apperr.ExitOK)

	runFormatTriplet(t, []string{"stages", demoBuild, "--node-detail", "1"},
		[]string{"Stage Build", "flow nodes"}, `"stageFlowNodes"`, "<stageDetail>")

	runFormatTriplet(t, []string{"job", demoJob, "--last-number", "lastSuccessfulBuild"},
		[]string{"10"}, `"number": 10`, "<buildNumber>")

	runFormatTriplet(t, []string{"job", demoJob, "--description", "new-desc"},
		[]string{"✓"}, `"job-description"`, `action="job-description"`)

	runFormatTriplet(t, []string{"job", demoJob, "--wipe-workspace"},
		[]string{"✓"}, `"job-wipe-workspace"`, `action="job-wipe-workspace"`)

	runFormatTriplet(t, []string{"job", demoJob, "--scan"},
		[]string{"✓"}, `"job-scan"`, `action="job-scan"`)

	runFormatTriplet(t, []string{"runs", demoJob},
		[]string{"SUCCESS"}, `"durationMillis"`, "<runs count")
	rRunsEmpty := jk(t, "", "runs", covJobEmpty, "--json")
	rRunsEmpty.wantCode(t, apperr.ExitOK)
	rRunsEmpty.wantOut(t, "[]")
	rRunsHuman := jk(t, "", "runs", covJobEmpty)
	rRunsHuman.wantCode(t, apperr.ExitOK)
	rRunsHuman.wantOut(t, "No pipeline runs")

	rRunsErr := jk(t, "", "runs", covJobBroken)
	rRunsErr.wantCode(t, apperr.ExitNotFound)

	runFormatTriplet(t, []string{"changes", demoBuild},
		[]string{"fix bug", "Bob"}, `"commitId"`, "<changes count")
	rChEmpty := jk(t, "", "changes", covJobEmpty+"/9", "--json")
	rChEmpty.wantCode(t, apperr.ExitOK)
	rChEmpty.wantOut(t, "[]")
	rChHuman := jk(t, "", "changes", covJobEmpty+"/9")
	rChHuman.wantCode(t, apperr.ExitOK)
	rChHuman.wantOut(t, "No SCM changes")
	rChErr := jk(t, "", "changes", covJobBroken+"/1", "--json")
	rChErr.wantCode(t, apperr.ExitNotFound)

	runFormatTriplet(t, []string{"fingerprint", "cafebabe"},
		[]string{"artifact.bin"}, `"hash"`, "<fingerprint>")
	rFp404 := jk(t, "", "fingerprint", "missing")
	rFp404.wantCode(t, apperr.ExitNotFound)

	rScript := jk(t, "", "script", "println 1")
	rScript.wantCode(t, apperr.ExitOK)
	rScript.wantOut(t, "no-newline")

	scriptFile := filepath.Join(t.TempDir(), "x.groovy")
	if err := os.WriteFile(scriptFile, []byte("println 'file'"), 0o600); err != nil {
		t.Fatal(err)
	}
	jk(t, "", "script", "--file", scriptFile).wantCode(t, apperr.ExitOK)
	jk(t, "println 'stdin'\n", "script").wantCode(t, apperr.ExitOK)

	rScriptFile := jk(t, "", "script", "--file", filepath.Join(t.TempDir(), "missing.groovy"))
	rScriptFile.wantCode(t, apperr.ExitUsage)

	runFormatTriplet(t, []string{"folder", "Child", "--parent", covJobParent},
		[]string{"✓"}, `"folder-create"`, `action="folder-create"`)

	runFormatTriplet(t, []string{"credentials", "--domains"},
		[]string{"Global"}, `"displayName"`, "<domains count")

	runFormatTriplet(t, []string{"system", "--restart"},
		[]string{"✓"}, `"restart"`, `action="restart"`)
	runFormatTriplet(t, []string{"system", "--reload"},
		[]string{"✓"}, `"reload"`, `action="reload"`)

	rUsersXML := jk(t, "", "users", "alice", "--xml")
	rUsersXML.wantCode(t, apperr.ExitOK)
	rUsersXML.wantOut(t, "<user>")

	rLabelXML := jk(t, "", "label", "built-in", "--xml")
	rLabelXML.wantCode(t, apperr.ExitOK)
	rLabelXML.wantOut(t, "<label>")

	rLabel404 := jk(t, "", "label", "unknown")
	rLabel404.wantCode(t, apperr.ExitNotFound)

	rUser404 := jk(t, "", "users", "nobody")
	rUser404.wantCode(t, apperr.ExitNotFound)

	rEmptyCreds := jk(t, "", "credentials")
	rEmptyCreds.wantCode(t, apperr.ExitOK)
	rEmptyCreds.wantOut(t, "No system credentials")

	rLastBad := jk(t, "", "job", demoJob, "--last-number", "bogusAlias")
	rLastBad.wantCode(t, apperr.ExitUsage)

	rLast404 := jk(t, "", "job", demoJob, "--last-number", "lastFailedBuild")
	rLast404.wantCode(t, apperr.ExitNotFound)
}

func TestCovProfilesBranches(t *testing.T) {
	home := isolateHOME(t)
	writeAPIConfig(t, "http://127.0.0.1:9")

	rEmpty := jk(t, "", "profiles")
	rEmpty.wantCode(t, apperr.ExitOK)
	rEmpty.wantOut(t, "No named profiles configured")

	rXML := jk(t, "", "profiles", "list", "--xml")
	rXML.wantCode(t, apperr.ExitOK)
	rXML.wantOut(t, "<profiles count")

	m := newCovAPIMock(t)
	_ = home
	if err := config.WriteProfile("p1", config.New(m.URL, mockAPIUser, mockAPIToken), true); err != nil {
		t.Fatal(err)
	}

	rUseMissing := jk(t, "", "profiles", "use", "ghost")
	rUseMissing.wantCode(t, apperr.ExitConfig)

	rUseBad := jk(t, "", "profiles", "use", ".invalid")
	rUseBad.wantCode(t, apperr.ExitConfig)

	rDelMissing := jk(t, "", "profiles", "delete", "ghost")
	rDelMissing.wantCode(t, apperr.ExitConfig)

	rUseHuman := jk(t, "", "profiles", "use", "p1")
	rUseHuman.wantCode(t, apperr.ExitOK)
	rUseHuman.wantOut(t, "✓ Default profile set to p1")

	rDelHuman := jk(t, "", "profiles", "delete", "p1")
	rDelHuman.wantCode(t, apperr.ExitOK)
	rDelHuman.wantOut(t, "✓ Deleted profile p1")
}

func TestCovSupplementalCLI(t *testing.T) {
	newCovAPIMock(t)

	oldVer := Version
	Version = "cov-test"
	t.Cleanup(func() { Version = oldVer })

	rVer := jk(t, "", "--version")
	rVer.wantCode(t, apperr.ExitOK)
	rVer.wantOut(t, "cov-test")
	rSchema := jk(t, "", "schema")
	rSchema.wantCode(t, apperr.ExitOK)
	rSchema.wantOut(t, `"$schema"`)

	rJobStdin := jk(t, demoJob+"\n", "job")
	rJobStdin.wantCode(t, apperr.ExitOK)
	rJobStdin.wantOut(t, "Demo/main")

	rWarn := jk(t, "", "job", strings.Replace(currentBase, "127.0.0.1", "other-host", 1)+classicJob+"/")
	rWarn.wantCode(t, apperr.ExitOK)
	rWarn.wantErr(t, "configured Jenkins")

	rAPI := jk(t, "", "api", "POST", "queue/cancelItem", "-d", "id=99", "-i", "--depth", "1")
	rAPI.wantCode(t, apperr.ExitOK)
	rAPI.wantOut(t, "HTTP")

	rPlain := jk(t, "", "api", "GET", classicBuild+"/consoleText")
	rPlain.wantCode(t, apperr.ExitOK)
	rPlain.wantOut(t, "classic console")

	rInEmpty := jk(t, "", "input", demoBuild)
	rInEmpty.wantCode(t, apperr.ExitOK)
	rInEmpty.wantOut(t, "step-1")

	rInBad := jk(t, "", "input", demoBuild, "--proceed", "step-1", "-p", "bad")
	rInBad.wantCode(t, apperr.ExitUsage)

	rStageLog := jk(t, "", "stages", demoBuild, "--node-log", "1")
	rStageLog.wantCode(t, apperr.ExitOK)
	rStageLog.wantOut(t, "stage log line")

	rConsoleNode := jk(t, "", "console", demoBuild, "6")
	rConsoleNode.wantCode(t, apperr.ExitOK)
	rConsoleNode.wantOut(t, "node log")

	rXMLMiss := jk(t, "", "views", "--set-config", "all", "--xml-file", filepath.Join(t.TempDir(), "nope.xml"))
	rXMLMiss.wantCode(t, apperr.ExitUsage)

	rAgentXML := jk(t, "", "agents", "--set-config", "Built-In Node", "--xml-file", filepath.Join(t.TempDir(), "missing.xml"))
	rAgentXML.wantCode(t, apperr.ExitUsage)

	rTrig := jk(t, "", "trigger", demoJob, "-p", "BRANCH=feature", "--json")
	rTrig.wantCode(t, apperr.ExitOK)

	rHelp := jk(t, "", "--help")
	rHelp.wantCode(t, apperr.ExitOK)
	rHelp.wantOut(t, "job <job>")

	rErrJSON := jk(t, "", "fingerprint", "missing", "--json")
	rErrJSON.wantCode(t, apperr.ExitNotFound)
	rErrJSON.wantErr(t, `"status": "error"`)

	rQueue := jk(t, "", "queue", "--xml")
	rQueue.wantCode(t, apperr.ExitOK)
	rQueue.wantOut(t, "<queue")

	rMCPShort := jk(t, "", "mcp", "--poll-interval", "1s")
	rMCPShort.wantCode(t, apperr.ExitUsage)
}

func TestCovHumanFormats(t *testing.T) {
	newCovAPIMock(t)

	rTrig := jk(t, "", "trigger", demoJob)
	rTrig.wantCode(t, apperr.ExitOK)
	rTrig.wantOut(t, "Queued")

	rTrigXML := jk(t, "", "trigger", demoJob, "--xml")
	rTrigXML.wantCode(t, apperr.ExitOK)
	rTrigXML.wantOut(t, "<trigger")

	rTrigWait := jk(t, "", "trigger", demoJob, "--wait", "--poll-interval", "1")
	rTrigWait.wantCode(t, apperr.ExitOK)
	rTrigWait.wantOut(t, "Build #")

	rQCancel := jk(t, "", "queue", "cancel", "7")
	rQCancel.wantCode(t, apperr.ExitOK)
	rQCancel.wantOut(t, "Cancelled queue item")

	rServerXML := jk(t, "", "server", "--xml")
	rServerXML.wantCode(t, apperr.ExitOK)
	rServerXML.wantOut(t, "<server")

	rSysHuman := jk(t, "", "system")
	rSysHuman.wantCode(t, apperr.ExitOK)
	rSysHuman.wantOut(t, "totalExecutors")

	rFolderHuman := jk(t, "", "folder", "CovFolder", "--parent", covJobParent)
	rFolderHuman.wantCode(t, apperr.ExitOK)
	rFolderHuman.wantOut(t, "✓")

	rPlugin := jk(t, "", "plugins", "--install", "git@latest")
	rPlugin.wantCode(t, apperr.ExitOK)
	rPlugin.wantOut(t, "Scheduled plugin install")
}

func TestCovWatchCancel(t *testing.T) {
	srv := watchServer(t)
	isolateHOME(t)
	writeAPIConfig(t, srv.URL)

	out := &covWatchBuf{marker: "Watching 1 pipeline", ready: make(chan struct{})}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	done := make(chan int, 1)
	go func() {
		done <- Execute(ctx, []string{"watch", "--no-notify", "--interval", "10", "--limit", "100", "pipelines/MyProject/main"},
			&Env{Stdin: strings.NewReader(""), Stdout: out, Stderr: &bytes.Buffer{}})
	}()
	select {
	case <-out.ready:
		cancel()
	case <-done:
	}
	if code := <-done; code != apperr.ExitInterrupted {
		t.Fatalf("exit %d, want %d\n%s", code, apperr.ExitInterrupted, out.String())
	}
}

type covWatchBuf struct {
	mu     sync.Mutex
	buf    bytes.Buffer
	marker string
	ready  chan struct{}
	fired  bool
}

func (b *covWatchBuf) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.buf.Write(p)
	if !b.fired && strings.Contains(b.buf.String(), b.marker) {
		b.fired = true
		close(b.ready)
	}
	return len(p), nil
}

func (b *covWatchBuf) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func TestCovEmptyQueueHuman(t *testing.T) {
	isolateHOME(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		u, tok, ok := r.BasicAuth()
		if !ok || u != mockAPIUser || tok != mockAPIToken {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		if r.URL.Path == "/queue/api/json" {
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `{"items":[]}`)
			return
		}
		http.NotFound(w, r)
	}))
	t.Cleanup(srv.Close)
	writeAPIConfig(t, srv.URL)

	rQ := jk(t, "", "queue")
	rQ.wantCode(t, apperr.ExitOK)
	rQ.wantOut(t, "Build queue is empty")
}

func TestCovDoctorAndActions(t *testing.T) {
	newCovAPIMock(t)

	rDoc := jk(t, "", "doctor")
	rDoc.wantCode(t, apperr.ExitOK)
	rDoc.wantOut(t, "Blue Ocean API", "available")

	rDocBuild := jk(t, "", "doctor", demoBuild)
	rDocBuild.wantCode(t, apperr.ExitOK)
	rDocBuild.wantOut(t, "readable")

	rStop := jk(t, "", "stop", demoBuild, "--xml")
	rStop.wantCode(t, apperr.ExitOK)
	rStop.wantOut(t, `<result status="ok"`)

	rReplay := jk(t, "", "retrigger", demoBuild)
	rReplay.wantCode(t, apperr.ExitOK)
	rReplay.wantOut(t, "✓")

	rBuildsURLs := jk(t, "", "builds", demoJob, "--urls")
	rBuildsURLs.wantCode(t, apperr.ExitOK)

	rFailFull := jk(t, "", "failures", demoBuild, "--full", "--json")
	rFailFull.wantCode(t, apperr.ExitFailures)
	rFailFull.wantOut(t, `"nodeId"`)

	rAPIErr := jk(t, "", "api", "GET", "/api/boom")
	rAPIErr.wantCode(t, apperr.ExitNetwork)

	rVerbose := jk(t, "", "fingerprint", "missing", "-v", "--json")
	rVerbose.wantCode(t, apperr.ExitNotFound)
}

func TestCovFinalPush(t *testing.T) {
	m := newCovAPIMock(t)

	init := `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2024-11-05","capabilities":{}}}`
	rMCP := jk(t, init+"\n", "mcp", "--read-only", "--poll-interval", "5s")
	rMCP.wantCode(t, apperr.ExitOK)

	rHelp := jk(t, "", "help", "build")
	rHelp.wantCode(t, apperr.ExitOK)
	rHelp.wantOut(t, "build")

	rHelpBad := jk(t, "", "help", "not-a-command")
	rHelpBad.wantCode(t, apperr.ExitUsage)

	jk(t, "", "job", demoJob).wantCode(t, apperr.ExitOK)
	jk(t, "", "jobs").wantCode(t, apperr.ExitOK)
	jk(t, "", "agents").wantCode(t, apperr.ExitOK)
	jk(t, "", "views").wantCode(t, apperr.ExitOK)

	rInfoHuman := jk(t, "", "build", "--info", demoBuild)
	rInfoHuman.wantCode(t, apperr.ExitOK)
	rInfoHuman.wantOut(t, "demo-desc")

	rSysLoad := jk(t, "", "system", "--load", "--xml")
	rSysLoad.wantCode(t, apperr.ExitOK)

	m.buildPolls.Store(0)
	rTrigFail := jk(t, "", "trigger", demoJob, "--wait-complete", "--poll-interval", "1")
	rTrigFail.wantCode(t, apperr.ExitFailures)

	rInEmpty := jk(t, "", "input", demoJob+"/11")
	rInEmpty.wantCode(t, apperr.ExitOK)
	rInEmpty.wantOut(t, "No pending input")

	rArtEmpty := jk(t, "", "artifacts", demoJob+"/11")
	rArtEmpty.wantCode(t, apperr.ExitOK)
	rArtEmpty.wantOut(t, "No artifacts found")
}

func TestCovErrorReturns(t *testing.T) {
	newCovAPIMock(t)

	jk(t, "", "api", "GET", "api/json", "--tree", "mode").wantCode(t, apperr.ExitOK)
	jk(t, "", "api", "GET", "%zz", "--tree", "x").wantCode(t, apperr.ExitUsage)
	rPlain := jk(t, "", "api", "GET", "/api/plain", "-i")
	rPlain.wantCode(t, apperr.ExitOK)
	rPlain.wantOut(t, "plain-text-no-nl")
	jk(t, "", "api", "GET", "/api/unauth").wantCode(t, apperr.ExitAuth)
	jk(t, "", "trigger", covJobBroken).wantCode(t, apperr.ExitNotFound)
	jk(t, "", "job", covJobBroken).wantCode(t, apperr.ExitNotFound)
	jk(t, "", "stages", covJobBroken+"/1").wantCode(t, apperr.ExitNotFound)
	jk(t, "", "tests", covJobBroken+"/1").wantCode(t, apperr.ExitNotFound)
	jk(t, "", "artifacts", covJobBroken+"/1").wantCode(t, apperr.ExitNotFound)

	rAg := jk(t, "", "agents", "--detail", "missing-agent")
	rAg.wantCode(t, apperr.ExitNotFound)

	rView := jk(t, "", "views", "missing-view")
	rView.wantCode(t, apperr.ExitNotFound)

	jk(t, "", "agents", "--config", "missing-agent").wantCode(t, apperr.ExitNotFound)
	jk(t, "", "agents", "--log", "missing-agent").wantCode(t, apperr.ExitNotFound)
	jk(t, "", "views", "--config", "missing-view").wantCode(t, apperr.ExitNotFound)
	jk(t, "", "plugins", "--updates").wantCode(t, apperr.ExitOK)
	jk(t, "", "server").wantCode(t, apperr.ExitOK)
	jk(t, "", "tests", covJobBroken+"/1").wantCode(t, apperr.ExitNotFound)
	jk(t, "", "jobs", "--xml").wantCode(t, apperr.ExitOK)
	jk(t, "", "agents", "--detail", "missing-agent", "--xml").wantCode(t, apperr.ExitNotFound)
	jk(t, "", "job", covJobBroken, "--xml").wantCode(t, apperr.ExitNotFound)

	rTrigParam := jk(t, "", "trigger", demoJob, "-p", "bad")
	rTrigParam.wantCode(t, apperr.ExitUsage)

	jk(t, "", "queue", "cancel", "nope").wantCode(t, apperr.ExitUsage)

	jk(t, "", "job", covJobBroken, "--description", "x").wantCode(t, apperr.ExitNotFound)
	jk(t, "", "job", covJobBroken, "--wipe-workspace").wantCode(t, apperr.ExitNotFound)
	jk(t, "", "job", covJobBroken, "--scan").wantCode(t, apperr.ExitNotFound)
	jk(t, "", "job", covJobBroken, "--last-number", "lastBuild").wantCode(t, apperr.ExitNotFound)

	jk(t, "", "credentials", "--domains", "--xml").wantCode(t, apperr.ExitOK)
	jk(t, "", "system", "--quiet-down", "--reason", "cov").wantCode(t, apperr.ExitOK)
	jk(t, "", "input", demoBuild, "--abort", "step-1").wantCode(t, apperr.ExitOK)
	jk(t, "", "plugins", "--updates", "--xml").wantCode(t, apperr.ExitOK)
	jk(t, "", "label", "built-in", "--json").wantCode(t, apperr.ExitOK)
	jk(t, "", "users", "--me", "--xml").wantCode(t, apperr.ExitOK)

	jk(t, "", "api", "GET", "   ").wantCode(t, apperr.ExitUsage)
	jk(t, "", "api", "GET", "/api/boom", "-v").wantCode(t, apperr.ExitNetwork)

	for _, args := range [][]string{
		{"job", covJobBroken, "--json"},
		{"runs", covJobBroken, "--json"},
		{"stages", covJobBroken + "/1", "--json"},
		{"agents", "--detail", "missing-agent", "--json"},
		{"changes", covJobBroken + "/1", "--xml"},
		{"trigger", covJobBroken, "--xml"},
		{"label", "unknown", "--xml"},
		{"users", "nobody", "--xml"},
	} {
		r := jk(t, "", args...)
		if r.code != apperr.ExitNotFound && r.code != apperr.ExitNetwork {
			t.Fatalf("jk %v: exit %d", args, r.code)
		}
		if strings.Contains(strings.Join(args, " "), "--json") {
			r.wantErr(t, `"status": "error"`)
		} else {
			r.wantErr(t, `<result status="error"`)
		}
	}
}

func TestCovEmptyBuildNodes(t *testing.T) {
	newCovAPIMock(t)
	r := jk(t, "", "build", demoJob+"/11")
	r.wantCode(t, apperr.ExitOK)
	r.wantOut(t, "No nodes found")
}

func TestCovXMLMutations(t *testing.T) {
	newCovAPIMock(t)
	for _, args := range [][]string{
		{"job", demoJob, "--disable", "--xml"},
		{"job", demoJob, "--enable", "--xml"},
		{"queue", "cancel", "7", "--xml"},
		{"build", "--delete", "--xml", demoBuild},
		{"agents", "--toggle-offline", "agent1", "--xml"},
		{"views", "--create", "covview", "--xml"},
		{"views", "--delete", "covview", "--xml"},
	} {
		r := jk(t, "", args...)
		r.wantCode(t, apperr.ExitOK)
		r.wantOut(t, `<result status="ok"`)
	}
}

func TestCovFakejenkinsExtras(t *testing.T) {
	newServer(t)
	jk(t, "", "failures", "--shallow", projMain10).wantCode(t, apperr.ExitFailures)
	jk(t, "", "failures", "--grep", "classic", projMain10).wantCode(t, apperr.ExitFailures)
	jk(t, "", "builds", "pipelines/Proj/main", "--format", "xml").wantCode(t, apperr.ExitOK)
	jk(t, "", "builds", "pipelines/Proj/main", "--limit", "0").wantCode(t, apperr.ExitUsage)
	jk(t, "", "build", "pipelines/Proj/nope/1").wantCode(t, apperr.ExitNotFound)
	jk(t, "", "retrigger", projMain10, "--stage", "Deploy", "--xml").wantCode(t, apperr.ExitOK)
	jk(t, "", "failures", projMain10, "--smart", "--tail", "1").wantCode(t, apperr.ExitUsage)
	jk(t, "", "failures", "--grep", "[", projMain10).wantCode(t, apperr.ExitUsage)
	jk(t, "", "failures", "--grep", strings.Repeat("a", 250), projMain10).wantCode(t, apperr.ExitUsage)
}

func TestCovMissingConfig(t *testing.T) {
	isolateHOME(t)
	cmds := [][]string{
		{"jobs"}, {"server"}, {"trigger", demoJob}, {"runs", demoJob}, {"changes", demoBuild},
		{"queue"}, {"agents"}, {"views"}, {"plugins"}, {"credentials"}, {"system"},
		{"users"}, {"label", "x"}, {"fingerprint", "x"}, {"script", "x"}, {"folder", "x"},
		{"api", "GET", "/api/json"}, {"tests", demoBuild}, {"artifacts", demoBuild},
		{"stages", demoBuild}, {"input", demoBuild}, {"job", demoJob}, {"build", demoBuild},
		{"builds", demoJob}, {"failures", demoBuild}, {"console", demoBuild}, {"stop", demoBuild},
		{"retrigger", demoBuild}, {"doctor"},
		{"profiles"}, {"profiles", "list"}, {"profiles", "use", "x"}, {"queue", "cancel", "1"},
		{"job", "--create", "n", "--xml-data", "<x/>"},
	}
	for _, args := range cmds {
		if r := jk(t, "", args...); r.code != apperr.ExitConfig {
			t.Fatalf("jk %v: exit %d, want %d", args, r.code, apperr.ExitConfig)
		}
	}
	jk(t, "", "watch", "pipelines/X/y").wantCode(t, apperr.ExitConfig)
}

func TestCovFormatConflicts(t *testing.T) {
	newCovAPIMock(t)
	for _, args := range [][]string{
		{"runs", demoJob, "--json", "--xml"},
		{"changes", demoBuild, "--json", "--xml"},
		{"fingerprint", "cafebabe", "--json", "--xml"},
		{"agents", "--json", "--xml"},
		{"credentials", "--json", "--xml"},
		{"system", "--json", "--xml"},
		{"users", "--json", "--xml"},
		{"trigger", demoJob, "--json", "--xml"},
		{"queue", "--json", "--xml"},
		{"job", demoJob, "--json", "--xml"},
		{"views", "--json", "--xml"},
		{"stages", demoBuild, "--json", "--xml"},
		{"tests", demoBuild, "--json", "--xml"},
		{"artifacts", demoBuild, "--json", "--xml"},
		{"input", demoBuild, "--json", "--xml"},
		{"label", "built-in", "--json", "--xml"},
		{"plugins", "--json", "--xml"},
		{"builds", demoJob, "--json", "--xml"},
		{"build", demoBuild, "--json", "--xml"},
		{"stop", demoBuild, "--json", "--xml"},
		{"retrigger", demoBuild, "--json", "--xml"},
		{"profiles", "list", "--json", "--xml"},
		{"profiles", "--json", "--xml"},
	} {
		jk(t, "", args...).wantCode(t, apperr.ExitUsage)
	}
}

func TestCovCredStore404(t *testing.T) {
	isolateHOME(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		u, tok, ok := r.BasicAuth()
		if !ok || u != mockAPIUser || tok != mockAPIToken {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		http.NotFound(w, r)
	}))
	t.Cleanup(srv.Close)
	writeAPIConfig(t, srv.URL)
	jk(t, "", "credentials", "--domains").wantCode(t, apperr.ExitNotFound)
	jk(t, "", "credentials").wantCode(t, apperr.ExitNotFound)
}

func TestCovBrokenBuildMutations(t *testing.T) {
	newCovAPIMock(t)
	for _, args := range [][]string{
		{"build", covJobBroken + "/1", "--delete"},
		{"build", covJobBroken + "/1", "--term"},
		{"build", covJobBroken + "/1", "--kill"},
		{"build", covJobBroken + "/1", "--description", "d"},
		{"build", covJobBroken + "/1", "--keep-log"},
	} {
		jk(t, "", args...).wantCode(t, apperr.ExitNotFound)
	}
}

func TestCovUsageEdges(t *testing.T) {
	newCovAPIMock(t)
	jk(t, "", "job", "--create", "only-name").wantCode(t, apperr.ExitUsage)
	jk(t, "", "agents", "--set-config", "Built-In Node").wantCode(t, apperr.ExitUsage)
	jk(t, "", "views", "--set-config", "all").wantCode(t, apperr.ExitUsage)
	jk(t, "", "folder").wantCode(t, apperr.ExitUsage)
	jk(t, "", "fingerprint").wantCode(t, apperr.ExitUsage)
	jk(t, "", "build", "--json", "--xml", demoBuild).wantCode(t, apperr.ExitUsage)
	jk(t, "", "failures", "--json", "--xml", demoBuild).wantCode(t, apperr.ExitUsage)
	jk(t, "", "stop", "--json", "--xml", demoBuild).wantCode(t, apperr.ExitUsage)
	jk(t, "", "api", "POST", "/job/Demo/job/main/10/stop", "-d", "x").wantCode(t, apperr.ExitOK)
	jk(t, "", "api", "PUT", "/job/Demo/job/main/config.xml", "-d", "<x/>", "--content-type", "application/xml").wantCode(t, apperr.ExitOK)
	jk(t, "", "api", "GET", "/api/json", "--depth", "2", "-i").wantCode(t, apperr.ExitOK)
}

func TestCovWatchUsageNoConfig(t *testing.T) {
	isolateHOME(t)
	jk(t, "", "watch").wantCode(t, apperr.ExitUsage)
}

func TestCovThreeMoreErrors(t *testing.T) {
	newCovAPIMock(t)
	jk(t, "", "build", "--info", covJobBroken+"/1").wantCode(t, apperr.ExitNotFound)
	jk(t, "", "builds", covJobBroken, "--json").wantCode(t, apperr.ExitNotFound)
	jk(t, "", "stages", demoBuild, "--node-detail", "99").wantCode(t, apperr.ExitNotFound)
	jk(t, "", "artifacts", covJobBroken+"/1", "--download", "x").wantCode(t, apperr.ExitNotFound)
	jk(t, "", "input", covJobBroken+"/1").wantCode(t, apperr.ExitNotFound)
	jk(t, "", "console", covJobBroken+"/1", "--classic").wantCode(t, apperr.ExitNotFound)
}

func TestCovQueue404(t *testing.T) {
	isolateHOME(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		u, tok, ok := r.BasicAuth()
		if !ok || u != mockAPIUser || tok != mockAPIToken {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		if r.URL.Path == "/queue/api/json" {
			http.NotFound(w, r)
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

func TestCovServerInfo404(t *testing.T) {
	isolateHOME(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		u, tok, ok := r.BasicAuth()
		if !ok || u != mockAPIUser || tok != mockAPIToken {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		http.NotFound(w, r)
	}))
	t.Cleanup(srv.Close)
	writeAPIConfig(t, srv.URL)
	jk(t, "", "server").wantCode(t, apperr.ExitNetwork)
	jk(t, "", "plugins").wantCode(t, apperr.ExitNetwork)
	jk(t, "", "views", "all").wantCode(t, apperr.ExitNotFound)
}

func TestCovInvalidJenkinsURL(t *testing.T) {
	isolateHOME(t)
	dir := filepath.Join(os.Getenv("HOME"), ".config", "jk")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	body := `{"jenkinsUrl":"http://[::1","auth":{"type":"direct","username":"u","apiToken":"t"}}`
	if err := os.WriteFile(filepath.Join(dir, "config.json"), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"jobs"}, {"server"}, {"trigger", demoJob}} {
		jk(t, "", args...).wantCode(t, apperr.ExitConfig)
	}
}

func TestCovStdinLocatorMissing(t *testing.T) {
	newCovAPIMock(t)
	for _, args := range [][]string{
		{"job"}, {"runs"}, {"changes"}, {"trigger"}, {"tests"}, {"artifacts"},
		{"stages"}, {"input"}, {"build"}, {"builds"}, {"failures"}, {"console"},
		{"stop"}, {"retrigger"},
	} {
		jk(t, "  \n", args...).wantCode(t, apperr.ExitUsage)
	}
}

func TestCovBadProfile(t *testing.T) {
	home := isolateHOME(t)
	writeAPIConfig(t, "http://127.0.0.1:9")
	if err := config.WriteProfile("ok", config.New("http://127.0.0.1:9", mockAPIUser, mockAPIToken), true); err != nil {
		t.Fatal(err)
	}
	t.Setenv("JK_PROFILE", "nope")
	_ = home
	jk(t, "", "server").wantCode(t, apperr.ExitConfig)
}

func TestCovBrokenJobMutations(t *testing.T) {
	newCovAPIMock(t)
	for _, args := range [][]string{
		{"job", covJobBroken, "--delete"},
		{"job", covJobBroken, "--rename", "x"},
		{"job", covJobBroken, "--enable"},
		{"job", covJobBroken, "--disable"},
		{"job", covJobBroken, "--config"},
		{"agents", "--set-config", "missing-agent", "--xml-data", "<s/>"},
		{"views", "--set-config", "missing-view", "--xml-data", "<v/>"},
	} {
		jk(t, "", args...).wantCode(t, apperr.ExitNotFound)
	}
}

func TestCovDoctorNetworkAndBlueOcean(t *testing.T) {
	isolateHOME(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		u, tok, ok := r.BasicAuth()
		if !ok || u != mockAPIUser || tok != mockAPIToken {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		switch r.URL.Path {
		case "/api/json":
			w.Header().Set("X-Jenkins", "2.492.1")
			_, _ = io.WriteString(w, `{"mode":"NORMAL"}`)
		case "/me/api/json":
			_, _ = io.WriteString(w, `{"id":"mockuser","fullName":"Mock User"}`)
		case "/blue/rest/organizations/jenkins/":
			http.NotFound(w, r)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	writeAPIConfig(t, srv.URL)

	r := jk(t, "", "doctor")
	r.wantCode(t, apperr.ExitNotFound)
	r.wantOut(t, "Blue Ocean REST API is not installed")

	isolateHOME(t)
	writeAPIConfig(t, "http://127.0.0.1:9")
	r2 := jk(t, "", "doctor")
	r2.wantCode(t, apperr.ExitNetwork)
}
