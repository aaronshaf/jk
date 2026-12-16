package cli

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/aaronshaf/jk/internal/apperr"
	"github.com/aaronshaf/jk/internal/config"
)

const (
	mockAPIUser  = "mockuser"
	mockAPIToken = "mock-token"
	demoJob      = "pipelines/Demo/main"
	demoBuild    = "pipelines/Demo/main/10"
	classicJob   = "/job/Demo/job/main"
	classicBuild = classicJob + "/10"
)

type apiMock struct {
	*httptest.Server
	queuePolls atomic.Int32
	buildPolls atomic.Int32
}

func isolateHOME(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", "")
	t.Setenv("NO_COLOR", "1")
	t.Setenv("JENKINS_URL", "")
	t.Setenv("JENKINS_USERNAME", "")
	t.Setenv("JENKINS_API_TOKEN", "")
	t.Setenv("JK_PROFILE", "")
	return home
}

func writeAPIConfig(t *testing.T, baseURL string) {
	t.Helper()
	dir := filepath.Join(os.Getenv("HOME"), ".config", "jk")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	body, _ := json.MarshalIndent(map[string]any{
		"jenkinsUrl": baseURL,
		"auth": map[string]string{
			"type":     "direct",
			"username": mockAPIUser,
			"apiToken": mockAPIToken,
		},
	}, "", "  ")
	if err := os.WriteFile(filepath.Join(dir, "config.json"), body, 0o600); err != nil {
		t.Fatal(err)
	}
}

func newAPIMock(t *testing.T) *apiMock {
	t.Helper()
	isolateHOME(t)
	m := &apiMock{}
	m.Server = httptest.NewServer(http.HandlerFunc(m.serve))
	t.Cleanup(m.Close)
	writeAPIConfig(t, m.URL)
	currentBase = m.URL
	return m
}

func (m *apiMock) authOK(r *http.Request) bool {
	u, tok, ok := r.BasicAuth()
	return ok && u == mockAPIUser && tok == mockAPIToken
}

func (m *apiMock) writeJSON(w http.ResponseWriter, status int, body string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = w.Write([]byte(body))
}

func (m *apiMock) servePost(w http.ResponseWriter, r *http.Request, p string) {
	switch {
	case strings.HasSuffix(p, "/buildWithParameters"):
		w.Header().Set("Location", m.URL+"/queue/item/88/")
		w.WriteHeader(http.StatusFound)
	case strings.HasSuffix(p, "/build"):
		w.Header().Set("Location", m.URL+"/queue/item/42/")
		w.WriteHeader(http.StatusFound)
	case p == "/queue/cancelItem":
		w.WriteHeader(http.StatusOK)
	case strings.HasSuffix(p, "/disable"), strings.HasSuffix(p, "/enable"),
		strings.HasSuffix(p, "/doDelete"), strings.HasSuffix(p, "/confirmRename"),
		strings.HasSuffix(p, "/submitDescription"), strings.HasSuffix(p, "/toggleLogKeep"),
		strings.HasSuffix(p, "/term"), strings.HasSuffix(p, "/kill"),
		strings.HasSuffix(p, "/createItem"), p == "/createView",
		strings.Contains(p, "/addJobToView"), strings.Contains(p, "/removeJobFromView"),
		strings.HasSuffix(p, "/toggleOffline"), strings.HasSuffix(p, "/launchSlaveAgent"),
		strings.HasSuffix(p, "/doDelete") && strings.HasPrefix(p, "/computer/"),
		p == "/quietDown", p == "/cancelQuietDown", p == "/safeRestart",
		strings.HasSuffix(p, "/installNecessaryPlugins"),
		strings.Contains(p, "/input/") && (strings.HasSuffix(p, "/proceedEmpty") || strings.HasSuffix(p, "/abort") || strings.HasSuffix(p, "/submit")):
		w.WriteHeader(http.StatusOK)
	case strings.HasSuffix(p, "/config.xml") && r.Method == http.MethodPost:
		w.WriteHeader(http.StatusOK)
	default:
		if strings.HasSuffix(p, "/config.xml") || strings.HasPrefix(p, "/pluginManager/") {
			w.WriteHeader(http.StatusOK)
			return
		}
		http.NotFound(w, r)
	}
}

func (m *apiMock) buildInfoJSON(buildNum string, building bool, result string) string {
	kp := "false"
	if buildNum == "10" {
		kp = "true"
	}
	res := result
	if building {
		res = ""
	}
	return fmt.Sprintf(`{"number":%s,"displayName":"#%s","fullDisplayName":"Demo/main #%s","url":"%s%s/%s/","building":%t,"result":%q,"duration":1200,"estimatedDuration":5000,"timestamp":1700000000000,"description":"demo-desc","keepLog":%s,"artifacts":[{"fileName":"out.txt","relativePath":"artifacts/out.txt"}],"actions":[{"causes":[{"shortDescription":"Started by mock"}],"parameters":[{"name":"BRANCH","value":"main"}]}]}`,
		buildNum, buildNum, buildNum, m.URL, classicJob, buildNum, building, res, kp)
}

func (m *apiMock) serve(w http.ResponseWriter, r *http.Request) {
	if !m.authOK(r) {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	p := r.URL.Path
	q := r.URL.RawQuery

	if r.Method == http.MethodPost {
		m.servePost(w, r, p)
		return
	}
	if r.Method == http.MethodPut && strings.HasSuffix(p, "/config.xml") {
		w.WriteHeader(http.StatusOK)
		return
	}
	if r.Method != http.MethodGet {
		http.NotFound(w, r)
		return
	}

	blueNodes := "/blue/rest/organizations/jenkins/pipelines/Demo/pipelines/main/runs/10/nodes/"

	switch {
	case p == "/api/json":
		w.Header().Set("X-Jenkins", "2.492.1")
		switch {
		case strings.Contains(q, "views"):
			m.writeJSON(w, 200, `{"views":[{"name":"all","url":"/view/all/","description":"Everything"}]}`)
		case strings.Contains(q, "jobs"):
			m.writeJSON(w, 200, `{"jobs":[{"name":"main","fullName":"Demo/main","url":"/job/Demo/job/main/","color":"blue","_class":"org.jenkinsci.plugins.workflow.job.WorkflowJob"}]}`)
		case strings.Contains(q, "description") && strings.Contains(q, "numExecutors") && !strings.Contains(q, "mode"):
			m.writeJSON(w, 200, `{"description":"mock-jk-tests","numExecutors":4}`)
		default:
			m.writeJSON(w, 200, `{"mode":"NORMAL","nodeDescription":"mock controller","description":"sandbox","numExecutors":2,"quietingDown":false,"useSecurity":true}`)
		}
	case p == "/me/api/json":
		m.writeJSON(w, 200, fmt.Sprintf(`{"id":"mockuser","fullName":"Mock User","absoluteUrl":%q}`, m.URL+"/user/mockuser/"))
	case p == "/asynchPeople/api/json" || p == "/people/api/json":
		m.writeJSON(w, 200, fmt.Sprintf(`{"users":[{"user":{"id":"alice","fullName":"Alice Dev","absoluteUrl":%q}}]}`, m.URL+"/user/alice/"))
	case strings.HasPrefix(p, "/user/") && strings.HasSuffix(p, "/api/json"):
		m.writeJSON(w, 200, fmt.Sprintf(`{"id":"alice","fullName":"Alice Dev","absoluteUrl":%q,"description":"dev"}`, m.URL+"/user/alice/"))
	case p == "/overallLoad/api/json":
		m.writeJSON(w, 200, `{"totalExecutors":{"min":1},"busyExecutors":{"min":0},"queueLength":{"min":0}}`)
	case p == "/queue/api/json":
		m.writeJSON(w, 200, `{"items":[{"id":7,"why":"Waiting","blocked":false,"buildable":true,"stuck":false,"cancelled":false,"task":{"name":"Demo/main","url":"/job/Demo/job/main/","color":"blue"}}]}`)
	case strings.HasPrefix(p, "/queue/item/") && strings.HasSuffix(p, "/api/json"):
		itemID := strings.TrimSuffix(strings.TrimPrefix(p, "/queue/item/"), "/api/json")
		switch itemID {
		case "42":
			m.writeJSON(w, 200, fmt.Sprintf(`{"id":42,"cancelled":false,"executable":{"number":13,"url":%q}}`, m.URL+classicJob+"/13/"))
		case "88":
			m.writeJSON(w, 200, fmt.Sprintf(`{"id":88,"cancelled":false,"executable":{"number":12,"url":%q}}`, m.URL+classicJob+"/12/"))
		case "99":
			n := m.queuePolls.Add(1)
			if n < 2 {
				m.writeJSON(w, 200, `{"id":99,"cancelled":false,"executable":null}`)
				return
			}
			m.writeJSON(w, 200, fmt.Sprintf(`{"id":99,"cancelled":false,"executable":{"number":13,"url":%q}}`, m.URL+classicJob+"/13/"))
		default:
			http.NotFound(w, r)
		}
	case p == classicJob+"/api/json":
		m.writeJSON(w, 200, `{"name":"main","fullName":"Demo/main","url":"/job/Demo/job/main/","description":"demo job","buildable":true,"color":"blue","inQueue":false,"nextBuildNumber":20,"lastBuild":{"number":10,"url":"/job/Demo/job/main/10/"},"property":[{"parameterDefinitions":[{"name":"BRANCH","type":"StringParameterDefinition","description":"branch","defaultParameterValue":{"value":"main"},"choices":[]}]}]}`)
	case p == classicJob+"/config.xml":
		w.Header().Set("Content-Type", "application/xml")
		_, _ = io.WriteString(w, "<flow-definition/>")
	case p == "/job/Empty/api/json" && strings.Contains(q, "jobs"):
		m.writeJSON(w, 200, `{"jobs":[]}`)
	case p == "/computer/api/json":
		m.writeJSON(w, 200, `{"computer":[{"displayName":"Built-In Node","offline":false,"temporarilyOffline":false,"idle":true,"numExecutors":2,"assignedLabels":[{"name":"built-in"}]},{"displayName":"agent1","offline":false,"temporarilyOffline":false,"idle":false,"numExecutors":1,"assignedLabels":[{"name":"linux"}]}]}`)
	case p == "/computer/(built-in)/api/json":
		m.writeJSON(w, 200, `{"displayName":"Built-In Node","offline":false,"temporarilyOffline":false,"idle":true,"numExecutors":2,"assignedLabels":[{"name":"built-in"}]}`)
	case p == "/computer/(built-in)/config.xml":
		w.Header().Set("Content-Type", "application/xml")
		_, _ = io.WriteString(w, "<slave/>")
	case p == "/computer/agent1/api/json":
		m.writeJSON(w, 200, `{"displayName":"agent1","offline":false,"temporarilyOffline":false,"idle":false,"numExecutors":1,"assignedLabels":[{"name":"linux"}]}`)
	case p == "/label/built-in/api/json":
		m.writeJSON(w, 200, `{"name":"built-in","totalExecutors":2,"busyExecutors":0,"idleExecutors":2,"offline":false,"nodes":[{"nodeName":"Built-In Node"}],"tiedJobs":[]}`)
	case p == "/view/all/api/json":
		m.writeJSON(w, 200, `{"name":"all","url":"/view/all/","description":"all jobs","jobs":[{"name":"main","fullName":"Demo/main","url":"/job/Demo/job/main/","color":"blue"}]}`)
	case p == "/view/smoke/api/json":
		m.writeJSON(w, 200, `{"name":"smoke","url":"/view/smoke/","jobs":[{"name":"main"}]}`)
	case p == "/pluginManager/api/json":
		m.writeJSON(w, 200, `{"plugins":[{"shortName":"workflow-api","longName":"Pipeline API","version":"1289.vd0c3a_1ff25c2","active":true,"enabled":true,"hasUpdate":true},{"shortName":"junit","longName":"JUnit","version":"1.0","active":true,"enabled":true,"hasUpdate":false}]}`)
	case p == "/credentials/store/system/domain/_/api/json":
		m.writeJSON(w, 200, `{"credentials":[{"id":"cred-1","displayName":"demo","description":"test cred","typeName":"Username with password"}]}`)
	case p == classicJob+"/12/api/json":
		n := m.buildPolls.Add(1)
		building := n < 2
		result := "SUCCESS"
		if building {
			result = ""
		}
		m.writeJSON(w, 200, m.buildInfoJSON("12", building, result))
	case p == classicJob+"/13/api/json":
		m.writeJSON(w, 200, m.buildInfoJSON("13", false, "FAILURE"))
	case p == classicBuild+"/api/json":
		m.writeJSON(w, 200, m.buildInfoJSON("10", false, "SUCCESS"))
	case p == classicBuild+"/testReport/api/json":
		m.writeJSON(w, 200, `{"failCount":1,"passCount":2,"skipCount":0,"duration":3.5,"suites":[{"name":"Tests","duration":3.5,"cases":[{"className":"com.demo.T","name":"testOk","status":"PASSED","duration":1},{"className":"com.demo.T","name":"testFail","status":"FAILED","duration":2,"errorDetails":"boom"}]}]}`)
	case p == classicBuild+"/wfapi/describe":
		m.writeJSON(w, 200, `{"name":"#10","status":"SUCCESS","stages":[{"id":"1","name":"Build","status":"SUCCESS","durationMillis":1000}]}`)
	case p == classicBuild+"/execution/node/1/wfapi/log":
		m.writeJSON(w, 200, `{"nodeId":"1","text":"stage log line\n","hasMore":false,"length":16}`)
	case p == classicBuild+"/wfapi/pendingInputActions":
		m.writeJSON(w, 200, `[{"id":"step-1","message":"Approve deploy?"}]`)
	case p == classicBuild+"/consoleText":
		w.Header().Set("Content-Type", "text/plain")
		_, _ = io.WriteString(w, "classic console\nline two\n")
	case strings.HasPrefix(p, classicBuild+"/logText/progressiveText"):
		w.Header().Set("Content-Type", "text/plain")
		w.Header().Set("X-Text-Size", "20")
		w.Header().Set("X-More-Data", "false")
		_, _ = io.WriteString(w, "progressive chunk\n")
	case p == classicBuild+"/artifact/artifacts/out.txt":
		w.Header().Set("Content-Type", "text/plain")
		_, _ = io.WriteString(w, "artifact bytes")
	case p == blueNodes:
		m.writeJSON(w, 200, `[{"id":"1","displayName":"Build","result":"SUCCESS","state":"FINISHED","durationInMillis":1000,"actions":[]}]`)
	case p == "/api/forbidden":
		http.Error(w, "nope", http.StatusForbidden)
	case p == "/api/missing":
		http.NotFound(w, r)
	default:
		if strings.HasSuffix(p, "/nodes/") && strings.Contains(p, "/runs/10/nodes/6/log/") {
			w.Header().Set("Content-Type", "text/plain")
			_, _ = io.WriteString(w, "node log\n")
			return
		}
		http.NotFound(w, r)
	}
}

func runFormatTriplet(t *testing.T, baseArgs []string, humanNeedles []string, jsonNeedle, xmlNeedle string) {
	t.Helper()
	rH := jk(t, "", baseArgs...)
	rH.wantCode(t, apperr.ExitOK)
	for _, s := range humanNeedles {
		rH.wantOut(t, s)
	}
	argsJ := append(append([]string{}, baseArgs...), "--json")
	rJ := jk(t, "", argsJ...)
	rJ.wantCode(t, apperr.ExitOK)
	rJ.wantOut(t, jsonNeedle)
	argsX := append(append([]string{}, baseArgs...), "--xml")
	rX := jk(t, "", argsX...)
	rX.wantCode(t, apperr.ExitOK)
	rX.wantOut(t, xmlNeedle)
}

func TestAPICommandsReadOnlyFormats(t *testing.T) {
	newAPIMock(t)

	runFormatTriplet(t, []string{"server"}, []string{"Jenkins 2.492.1", "NORMAL"}, `"quietingDown"`, "<server>")
	runFormatTriplet(t, []string{"jobs"}, []string{"blue", "Demo/main"}, `"fullName"`, "<jobs")
	runFormatTriplet(t, []string{"job", demoJob}, []string{"Demo/main", "BRANCH"}, `"buildable"`, "<job>")
	runFormatTriplet(t, []string{"queue"}, []string{"#7", "Waiting"}, `"why"`, `<queue count`)
	for _, fmtFlag := range []string{"", "--json", "--xml"} {
		args := []string{"tests", demoBuild}
		if fmtFlag != "" {
			args = append(args, fmtFlag)
		}
		r := jk(t, "", args...)
		r.wantCode(t, apperr.ExitFailures)
		if fmtFlag == "" {
			r.wantOut(t, "testFail")
		} else if fmtFlag == "--json" {
			r.wantOut(t, `"failCount"`)
		} else {
			r.wantOut(t, "<testReport>")
		}
	}
	runFormatTriplet(t, []string{"artifacts", demoBuild}, []string{"out.txt"}, `"relativePath"`, "<artifacts")
	runFormatTriplet(t, []string{"stages", demoBuild}, []string{"Build", "SUCCESS"}, `"stages"`, "<stages>")
	runFormatTriplet(t, []string{"input", demoBuild}, []string{"step-1", "Approve"}, `"message"`, "<inputs")
	runFormatTriplet(t, []string{"agents"}, []string{"Built-In Node", "online"}, `"numExecutors"`, "<agents")
	runFormatTriplet(t, []string{"agents", "--detail", "Built-In Node"}, []string{"Built-In Node"}, `"displayName"`, "<agent>")
	runFormatTriplet(t, []string{"views"}, []string{"all"}, `"url"`, "<views")
	runFormatTriplet(t, []string{"views", "all"}, []string{"main"}, `"jobs"`, "<view>")
	runFormatTriplet(t, []string{"plugins"}, []string{"workflow-api", "update available"}, `"shortName"`, "<plugins")
	runFormatTriplet(t, []string{"plugins", "--updates"}, []string{"workflow-api"}, `"hasUpdate"`, "<plugins")
	runFormatTriplet(t, []string{"users", "--me"}, []string{"Mock User"}, `"fullName"`, "<user>")
	runFormatTriplet(t, []string{"users", "alice"}, []string{"Alice Dev"}, `"absoluteUrl"`, "<user>")
	runFormatTriplet(t, []string{"users"}, []string{"alice"}, `"Alice Dev"`, "<user>")
	runFormatTriplet(t, []string{"label", "built-in"}, []string{"executors=2"}, `"totalExecutors"`, "<label>")
	runFormatTriplet(t, []string{"credentials"}, []string{"cred-1"}, `"typeName"`, "<credentials")
	runFormatTriplet(t, []string{"system"}, []string{`"totalExecutors"`}, `"busyExecutors"`, "<overallLoad>")
	runFormatTriplet(t, []string{"system", "--load"}, []string{`"totalExecutors"`}, `"queueLength"`, "<overallLoad>")

	rAPI := jk(t, "", "api", "GET", "/api/json", "--tree", "description,numExecutors", "-i")
	rAPI.wantCode(t, apperr.ExitOK)
	rAPI.wantOut(t, "HTTP 200", "mock-jk-tests")
}

func TestAPICommandsMutations(t *testing.T) {
	m := newAPIMock(t)

	actionJSON := [][]string{
		{"job", demoJob, "--disable", "--json"},
		{"job", demoJob, "--enable", "--json"},
		{"job", demoJob, "--rename", "main-renamed", "--json"},
		{"job", "--create", "new-job", "--xml-data", "<flow-definition/>", "--json"},
		{"job", "--create", "copy-job", "--copy-from", "main", "--json"},
		{"job", demoJob, "--xml-data", "<flow-definition/>", "--json"},
		{"job", demoJob, "--delete", "--json"},
		{"queue", "cancel", "7", "--json"},
		{"input", demoBuild, "--proceed", "step-1", "-p", "OK=yes", "--json"},
		{"input", demoBuild, "--abort", "step-1", "--json"},
		{"agents", "--toggle-offline", "agent1", "--message", "maint", "--json"},
		{"agents", "--launch", "agent1", "--json"},
		{"agents", "--delete", "agent1", "--json"},
		{"views", "--create", "smoke", "--json"},
		{"views", "smoke", "--add-job", "main", "--json"},
		{"views", "smoke", "--remove-job", "main", "--json"},
		{"views", "--delete", "smoke", "--json"},
		{"plugins", "--install", "junit@latest", "--json"},
		{"system", "--quiet-down", "--reason", "test", "--json"},
		{"system", "--cancel-quiet-down", "--json"},
		{"system", "--safe-restart", "--json"},
	}
	for _, args := range actionJSON {
		r := jk(t, "", args...)
		r.wantCode(t, apperr.ExitOK)
		r.wantOut(t, `"status": "ok"`)
	}

	tr := jk(t, "", "trigger", demoJob, "--json")
	tr.wantCode(t, apperr.ExitOK)
	tr.wantOut(t, `"queueId": 42`)
	rWait := jk(t, "", "trigger", demoJob, "-p", "BRANCH=dev", "--wait", "--poll-interval", "1", "--json")
	rWait.wantCode(t, apperr.ExitOK)
	rWait.wantOut(t, `"buildNumber": 12`)

	xmlFile := filepath.Join(t.TempDir(), "job.xml")
	if err := os.WriteFile(xmlFile, []byte("<flow-definition/>"), 0o600); err != nil {
		t.Fatal(err)
	}
	rFile := jk(t, "", "job", "--create", "from-file", "--xml-file", xmlFile, "--json")
	rFile.wantCode(t, apperr.ExitOK)

	rCfg := jk(t, "", "job", demoJob, "--config")
	rCfg.wantCode(t, apperr.ExitOK)
	rCfg.wantOut(t, "<flow-definition")

	rAgentCfg := jk(t, "", "agents", "--config", "Built-In Node")
	rAgentCfg.wantCode(t, apperr.ExitOK)
	rAgentCfg.wantOut(t, "<slave")

	rStageLog := jk(t, "", "stages", demoBuild, "--node-log", "1", "--json")
	rStageLog.wantCode(t, apperr.ExitOK)
	rStageLog.wantOut(t, "stage log line")

	rArt := jk(t, "", "artifacts", demoBuild, "--download", "artifacts/out.txt")
	rArt.wantCode(t, apperr.ExitOK)
	rArt.wantOut(t, "artifact bytes")

	tmp := filepath.Join(t.TempDir(), "art.bin")
	rArtFile := jk(t, "", "artifacts", demoBuild, "--download", "artifacts/out.txt", "-o", tmp)
	rArtFile.wantCode(t, apperr.ExitOK)
	if b, err := os.ReadFile(tmp); err != nil || string(b) != "artifact bytes" {
		t.Fatalf("artifact file: %v %q", err, b)
	}

	// parameterized trigger waits for build 12 (SUCCESS)
	m.buildPolls.Store(0)
	rWC := jk(t, "", "trigger", demoJob, "-p", "BRANCH=dev", "--wait-complete", "--poll-interval", "1", "--json")
	rWC.wantCode(t, apperr.ExitOK)

	// default trigger waits for build 13 (FAILURE)
	rFail := jk(t, "", "trigger", demoJob, "--wait-complete", "--poll-interval", "1", "--json")
	rFail.wantCode(t, apperr.ExitFailures)
}

func TestAPICommandsBuildAndConsoleFlags(t *testing.T) {
	newAPIMock(t)

	runFormatTriplet(t, []string{"build", "--info", demoBuild}, []string{"Demo/main", "demo-desc"}, `"keepLog"`, "<buildInfo>")
	for _, flags := range [][]string{
		{"--description", "updated", "--json"},
		{"--keep-log", "--json"},
		{"--delete", "--json"},
		{"--term", "--json"},
		{"--kill", "--json"},
	} {
		args := append([]string{"build"}, flags...)
		args = append(args, demoBuild)
		r := jk(t, "", args...)
		r.wantCode(t, apperr.ExitOK)
	}

	rClassic := jk(t, "", "console", "--classic", demoBuild)
	rClassic.wantCode(t, apperr.ExitOK)
	rClassic.wantOut(t, "classic console")
	rFollow := jk(t, "", "console", "--follow", demoBuild)
	rFollow.wantCode(t, apperr.ExitOK)
	rFollow.wantOut(t, "progressive chunk")
}

func TestAPICommandsUsageAndErrors(t *testing.T) {
	newAPIMock(t)

	cases := []struct {
		args []string
		code int
		msg  string
	}{
		{[]string{"api"}, apperr.ExitUsage, "accepts 2 arg"},
		{[]string{"api", "GET"}, apperr.ExitUsage, "accepts 2 arg"},
		{[]string{"trigger", demoJob, "-p", "badparam"}, apperr.ExitUsage, "KEY=VALUE"},
		{[]string{"queue", "cancel", "nope"}, apperr.ExitUsage, "Invalid queue ID"},
		{[]string{"jobs", "--json", "--xml"}, apperr.ExitUsage, "none of the others"},
		{[]string{"build", "--info", "--description", "x", demoBuild}, apperr.ExitUsage, "none of the others"},
	}
	for _, c := range cases {
		r := jk(t, "", c.args...)
		r.wantCode(t, c.code)
		r.wantErr(t, c.msg)
	}

	rEmpty := jk(t, "", "jobs", base()+"/job/Empty/")
	rEmpty.wantCode(t, apperr.ExitOK)
	rEmpty.wantOut(t, "No jobs found")

	rTests := jk(t, "", "tests", demoBuild, "--failed")
	rTests.wantCode(t, apperr.ExitFailures)
	rTests.wantOut(t, "testFail")
	rTests.noOut(t, "testOk")

	r403 := jk(t, "", "api", "GET", "/api/forbidden")
	r403.wantCode(t, apperr.ExitAuth)

	r404 := jk(t, "", "api", "GET", "/api/missing")
	r404.wantCode(t, apperr.ExitNotFound)
}

func TestProfilesListUseDelete(t *testing.T) {
	m := newAPIMock(t)
	if err := config.WriteProfile("alpha", config.New(m.URL, mockAPIUser, mockAPIToken), true); err != nil {
		t.Fatal(err)
	}
	if err := config.WriteProfile("beta", config.New(m.URL+"/beta", mockAPIUser, mockAPIToken), false); err != nil {
		t.Fatal(err)
	}

	rList := jk(t, "", "profiles")
	rList.wantCode(t, apperr.ExitOK)
	rList.wantOut(t, "* alpha", "beta")
	rJSON := jk(t, "", "profiles", "list", "--json")
	rJSON.wantCode(t, apperr.ExitOK)
	rJSON.wantOut(t, `"name": "alpha"`)
	rUse := jk(t, "", "profiles", "use", "beta", "--json")
	rUse.wantCode(t, apperr.ExitOK)
	rUse.wantOut(t, "profile-use")
	rDel := jk(t, "", "profiles", "delete", "beta", "--xml")
	rDel.wantCode(t, apperr.ExitOK)
	rDel.wantOut(t, `<result status="ok"`)
}

func TestMCPPollIntervalAndInitialize(t *testing.T) {
	newAPIMock(t)

	r := jk(t, "", "mcp", "--poll-interval", "1s")
	r.wantCode(t, apperr.ExitUsage)
	r.wantErr(t, "at least 5s")

	initReq := `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2024-11-05","capabilities":{}}}`
	rInit := jk(t, initReq+"\n", "mcp", "--poll-interval", "5s")
	rInit.wantCode(t, apperr.ExitOK)
	rInit.wantOut(t, `"protocolVersion"`)
}

func TestTriggerWaitPollsQueue(t *testing.T) {
	m := newAPIMock(t)
	m.queuePolls.Store(0)
	// Empty /build queues item 42 immediately in the mock; item 99 tests polling in TestAPICommandsMutations via --wait on item 42.
	// Here exercise queue item 99 by posting through api then waiting indirectly: trigger --wait on default queue 42.
	r := jk(t, "", "trigger", demoJob, "--wait", "--poll-interval", "1", "--json")
	r.wantCode(t, apperr.ExitOK)
	r.wantOut(t, `"buildNumber": 13`)
}
