//go:build integration

package cli

import (
	"context"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/aaronshaf/jk/internal/apperr"
	"github.com/aaronshaf/jk/internal/config"
)

const defaultLocalSentinel = "jk-local-integration-only"

type localJenkinsEnv struct {
	baseURL       string
	username      string
	apiToken      string
	readonlyUser  string
	readonlyToken string
	sentinel      string
}

func isLoopbackHost(hostname string) bool {
	h := strings.ToLower(strings.TrimSpace(hostname))
	return h == "127.0.0.1" || h == "localhost" || h == "::1" || strings.HasSuffix(h, ".localhost")
}

func requireLocalJenkins(t *testing.T) localJenkinsEnv {
	t.Helper()
	rawURL := strings.TrimSpace(os.Getenv("JK_INTEGRATION_URL"))
	user := strings.TrimSpace(os.Getenv("JK_INTEGRATION_USERNAME"))
	token := strings.TrimSpace(os.Getenv("JK_INTEGRATION_API_TOKEN"))
	roUser := strings.TrimSpace(os.Getenv("JK_INTEGRATION_READONLY_USERNAME"))
	roToken := strings.TrimSpace(os.Getenv("JK_INTEGRATION_READONLY_API_TOKEN"))
	sentinel := strings.TrimSpace(os.Getenv("JK_INTEGRATION_SENTINEL"))
	if sentinel == "" {
		sentinel = defaultLocalSentinel
	}

	if rawURL == "" || user == "" || token == "" {
		t.Skip("JK_INTEGRATION_URL/USERNAME/API_TOKEN not set; run `make integration-jenkins`")
	}

	// Hard safety guard #1: loopback host only.
	u, err := url.Parse(rawURL)
	if err != nil {
		t.Fatalf("invalid JK_INTEGRATION_URL %q: %v", rawURL, err)
	}
	if !isLoopbackHost(u.Hostname()) {
		t.Fatalf("refusing to run integration tests against non-local host %q (only localhost/*.localhost/127.0.0.1/::1 allowed)", rawURL)
	}

	env := localJenkinsEnv{
		baseURL:       strings.TrimRight(rawURL, "/"),
		username:      user,
		apiToken:      token,
		readonlyUser:  roUser,
		readonlyToken: roToken,
		sentinel:      sentinel,
	}

	// Hard safety guard #2: verify local Jenkins sentinel marker before any test runs.
	verifyLocalSentinel(t, env)

	// Hard safety guard #3: completely isolate HOME and scrub all real JENKINS_* env vars.
	setupLocalJenkinsHome(t, env.baseURL, env.username, env.apiToken)
	return env
}

func setupLocalJenkinsHome(t *testing.T, baseURL, user, token string) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", "")
	t.Setenv("NO_COLOR", "1")
	t.Setenv("JENKINS_URL", "")
	t.Setenv("JENKINS_USERNAME", "")
	t.Setenv("JENKINS_API_TOKEN", "")
	t.Setenv("JK_PROFILE", "")

	dir := filepath.Join(home, ".config", "jk")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatalf("mkdir config dir: %v", err)
	}
	cfg := config.New(baseURL, user, token)
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		t.Fatalf("marshal local config: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "config.json"), data, 0o600); err != nil {
		t.Fatalf("write local config: %v", err)
	}
	return home
}

func localHTTPClient() *http.Client {
	return &http.Client{
		Timeout: 30 * time.Second,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if !isLoopbackHost(req.URL.Hostname()) {
				return fmt.Errorf("refusing redirect to non-local host %q", req.URL.Host)
			}
			if len(via) >= 10 {
				return fmt.Errorf("stopped after 10 redirects")
			}
			return nil
		},
	}
}

func verifyLocalSentinel(t *testing.T, j localJenkinsEnv) {
	t.Helper()
	body, status := jenkinsAdminRequest(t, j, http.MethodGet, "/api/json?tree=description", "", "")
	if status != http.StatusOK {
		t.Fatalf("sentinel check failed with HTTP %d: %s", status, string(body))
	}
	var payload struct {
		Description string `json:"description"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		t.Fatalf("parse sentinel response: %v", err)
	}
	if !strings.Contains(payload.Description, j.sentinel) {
		t.Fatalf("refusing to run integration tests: server description %q does not contain sentinel %q", payload.Description, j.sentinel)
	}
}

func jenkinsAdminRequest(t *testing.T, j localJenkinsEnv, method, path, contentType, body string) ([]byte, int) {
	t.Helper()
	var r io.Reader
	if body != "" {
		r = strings.NewReader(body)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, method, j.baseURL+path, r)
	if err != nil {
		t.Fatalf("new request %s %s: %v", method, path, err)
	}
	req.SetBasicAuth(j.username, j.apiToken)
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	resp, err := localHTTPClient().Do(req)
	if err != nil {
		t.Fatalf("%s %s failed: %v", method, path, err)
	}
	defer func() { _ = resp.Body.Close() }()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read %s %s: %v", method, path, err)
	}
	return data, resp.StatusCode
}

func jobAPIPath(jobPath string) string {
	parts := strings.Split(strings.Trim(jobPath, "/"), "/")
	var b strings.Builder
	for _, p := range parts {
		b.WriteString("/job/")
		b.WriteString(url.PathEscape(p))
	}
	return b.String()
}

func triggerLocalBuild(t *testing.T, j localJenkinsEnv, jobPath string) int {
	t.Helper()
	jp := jobAPIPath(jobPath)

	// Record current nextBuildNumber so we know which build we triggered.
	beforeBody, beforeStatus := jenkinsAdminRequest(t, j, http.MethodGet, jp+"/api/json?tree=nextBuildNumber", "", "")
	if beforeStatus != http.StatusOK {
		t.Fatalf("read nextBuildNumber for %s: HTTP %d: %s", jobPath, beforeStatus, string(beforeBody))
	}
	var before struct {
		NextBuildNumber int `json:"nextBuildNumber"`
	}
	if err := json.Unmarshal(beforeBody, &before); err != nil {
		t.Fatalf("parse nextBuildNumber: %v", err)
	}

	_, status := jenkinsAdminRequest(t, j, http.MethodPost, jp+"/build", "", "")
	if status < 200 || status >= 400 {
		t.Fatalf("trigger %s returned HTTP %d", jobPath, status)
	}

	deadline := time.Now().Add(60 * time.Second)
	for time.Now().Before(deadline) {
		body, st := jenkinsAdminRequest(t, j, http.MethodGet, fmt.Sprintf("%s/%d/api/json?tree=number,building,result", jp, before.NextBuildNumber), "", "")
		if st == http.StatusOK {
			var b struct {
				Number int `json:"number"`
			}
			if json.Unmarshal(body, &b) == nil && b.Number == before.NextBuildNumber {
				return b.Number
			}
		}
		time.Sleep(300 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s #%d to start", jobPath, before.NextBuildNumber)
	return 0
}

func waitLocalBuildDone(t *testing.T, j localJenkinsEnv, jobPath string, buildNum int) string {
	t.Helper()
	jp := jobAPIPath(jobPath)
	deadline := time.Now().Add(90 * time.Second)
	// A pipeline can report an interim result (such as UNSTABLE from a junit
	// step) between steps, so wait until the same result is seen repeatedly.
	var last string
	stable := 0
	for time.Now().Before(deadline) {
		body, st := jenkinsAdminRequest(t, j, http.MethodGet, fmt.Sprintf("%s/%d/api/json?tree=building,inProgress,result", jp, buildNum), "", "")
		if st == http.StatusOK {
			var b struct {
				Building   bool   `json:"building"`
				InProgress bool   `json:"inProgress"`
				Result     string `json:"result"`
			}
			if json.Unmarshal(body, &b) == nil && !b.Building && !b.InProgress && b.Result != "" {
				if b.Result == last {
					stable++
				} else {
					last, stable = b.Result, 1
				}
				if stable >= 3 {
					return b.Result
				}
				time.Sleep(300 * time.Millisecond)
				continue
			}
			stable = 0
		}
		time.Sleep(300 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s #%d to finish", jobPath, buildNum)
	return ""
}

func assertIntegrationXML(t *testing.T, raw string) {
	t.Helper()
	dec := xml.NewDecoder(strings.NewReader(raw))
	var elems int
	for {
		tok, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatalf("invalid XML: %v\n%s", err, raw)
		}
		if _, ok := tok.(xml.StartElement); ok {
			elems++
		}
	}
	if elems == 0 {
		t.Fatalf("XML output had zero elements:\n%s", raw)
	}
}

func TestLocalJenkinsDoctor(t *testing.T) {
	requireLocalJenkins(t)

	res := jk(t, "", "doctor")
	res.wantCode(t, apperr.ExitOK)
	res.wantOut(t, "Blue Ocean")

	resJSON := jk(t, "", "doctor", "--json")
	resJSON.wantCode(t, apperr.ExitOK)
	var doc map[string]any
	if err := json.Unmarshal([]byte(resJSON.stdout), &doc); err != nil {
		t.Fatalf("doctor --json invalid: %v\n%s", err, resJSON.stdout)
	}
}

func TestLocalJenkinsPassingPipeline(t *testing.T) {
	j := requireLocalJenkins(t)

	num := triggerLocalBuild(t, j, "passing-pipeline")
	if got := waitLocalBuildDone(t, j, "passing-pipeline", num); got != "SUCCESS" {
		t.Fatalf("passing-pipeline #%d result = %q, want SUCCESS", num, got)
	}

	buildLoc := fmt.Sprintf("%s/job/passing-pipeline/%d/", j.baseURL, num)
	jobLoc := fmt.Sprintf("%s/job/passing-pipeline/", j.baseURL)

	// jk builds (human, json, xml, urls)
	rBuilds := jk(t, "", "builds", jobLoc, "--limit", "5")
	rBuilds.wantCode(t, apperr.ExitOK)
	rBuilds.wantOut(t, "#"+strconv.Itoa(num))

	rBuildsJSON := jk(t, "", "builds", jobLoc, "--json")
	rBuildsJSON.wantCode(t, apperr.ExitOK)
	var builds []map[string]any
	if err := json.Unmarshal([]byte(rBuildsJSON.stdout), &builds); err != nil || len(builds) == 0 {
		t.Fatalf("builds --json invalid: err=%v out=%s", err, rBuildsJSON.stdout)
	}

	rBuildsXML := jk(t, "", "builds", jobLoc, "--xml")
	rBuildsXML.wantCode(t, apperr.ExitOK)
	assertIntegrationXML(t, rBuildsXML.stdout)

	rURLs := jk(t, "", "builds", jobLoc, "--urls")
	rURLs.wantCode(t, apperr.ExitOK)
	rURLs.wantOut(t, fmt.Sprintf("/runs/%d", num))

	// jk build (human, json, xml)
	rBuild := jk(t, "", "build", buildLoc)
	rBuild.wantCode(t, apperr.ExitOK)
	rBuild.wantOut(t, "Build", "Test")

	rBuildJSON := jk(t, "", "build", buildLoc, "--json")
	rBuildJSON.wantCode(t, apperr.ExitOK)
	var nodes []map[string]any
	if err := json.Unmarshal([]byte(rBuildJSON.stdout), &nodes); err != nil || len(nodes) == 0 {
		t.Fatalf("build --json invalid: err=%v out=%s", err, rBuildJSON.stdout)
	}

	rBuildXML := jk(t, "", "build", buildLoc, "--xml")
	rBuildXML.wantCode(t, apperr.ExitOK)
	assertIntegrationXML(t, rBuildXML.stdout)

	// jk failures on passing build => exit 0
	rFail := jk(t, "", "failures", buildLoc)
	rFail.wantCode(t, apperr.ExitOK)
}

func TestLocalJenkinsFailingAndConsole(t *testing.T) {
	j := requireLocalJenkins(t)

	num := triggerLocalBuild(t, j, "failing-pipeline")
	if got := waitLocalBuildDone(t, j, "failing-pipeline", num); got != "FAILURE" {
		t.Fatalf("failing-pipeline #%d result = %q, want FAILURE", num, got)
	}

	buildLoc := fmt.Sprintf("%s/job/failing-pipeline/%d/", j.baseURL, num)

	rFail := jk(t, "", "failures", buildLoc, "--smart", "--xml")
	rFail.wantCode(t, apperr.ExitFailures)
	assertIntegrationXML(t, rFail.stdout)
	rFail.wantOut(t, "Run Tests", "assertion failed in failing-pipeline")

	rFailJSON := jk(t, "", "failures", buildLoc, "--grep", "ERROR", "--json")
	rFailJSON.wantCode(t, apperr.ExitFailures)
	var reports []struct {
		NodeID string `json:"nodeId"`
		URL    string `json:"url"`
	}
	if err := json.Unmarshal([]byte(rFailJSON.stdout), &reports); err != nil || len(reports) == 0 {
		t.Fatalf("failures --json invalid: err=%v out=%s", err, rFailJSON.stdout)
	}

	// jk console via <build> <node-id> and via Blue Ocean node URL
	rCon1 := jk(t, "", "console", buildLoc, reports[0].NodeID)
	rCon1.wantCode(t, apperr.ExitOK)
	rCon1.wantOut(t, "assertion failed in failing-pipeline")

	rCon2 := jk(t, "", "console", reports[0].URL)
	rCon2.wantCode(t, apperr.ExitOK)
	rCon2.wantOut(t, "assertion failed in failing-pipeline")
}

func TestLocalJenkinsFolderAndRecursiveFailures(t *testing.T) {
	j := requireLocalJenkins(t)

	num := triggerLocalBuild(t, j, "Team Folder/parent-pipeline")
	if got := waitLocalBuildDone(t, j, "Team Folder/parent-pipeline", num); got != "FAILURE" {
		t.Fatalf("parent-pipeline #%d result = %q, want FAILURE", num, got)
	}

	parentLoc := fmt.Sprintf("%s/job/Team%%20Folder/job/parent-pipeline/%d/", j.baseURL, num)

	rRec := jk(t, "", "failures", parentLoc, "--full", "--json")
	rRec.wantCode(t, apperr.ExitFailures)
	rRec.wantOut(t, "child-fail", "child root cause failure")

	rShallow := jk(t, "", "failures", parentLoc, "--shallow", "--json")
	rShallow.wantCode(t, apperr.ExitFailures)
	rShallow.noOut(t, "child root cause failure")
}

func TestLocalJenkinsStopAndRetrigger(t *testing.T) {
	j := requireLocalJenkins(t)

	slowNum := triggerLocalBuild(t, j, "slow-pipeline")
	slowLoc := fmt.Sprintf("%s/job/slow-pipeline/%d/", j.baseURL, slowNum)

	rStop := jk(t, "", "stop", slowLoc, "--json")
	rStop.wantCode(t, apperr.ExitOK)
	rStop.wantOut(t, `"status": "ok"`)

	if got := waitLocalBuildDone(t, j, "slow-pipeline", slowNum); got != "ABORTED" {
		t.Fatalf("slow-pipeline #%d result after stop = %q, want ABORTED", slowNum, got)
	}

	// Retrigger a completed passing-pipeline build (wait until Blue Ocean marks it replayable and job is idle).
	passNum := triggerLocalBuild(t, j, "passing-pipeline")
	waitLocalBuildDone(t, j, "passing-pipeline", passNum)
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		body, st := jenkinsAdminRequest(t, j, http.MethodGet, fmt.Sprintf("/blue/rest/organizations/jenkins/pipelines/passing-pipeline/runs/%d/", passNum), "", "")
		jobBody, jst := jenkinsAdminRequest(t, j, http.MethodGet, "/job/passing-pipeline/api/json?tree=inQueue", "", "")
		if st == http.StatusOK && strings.Contains(string(body), `"replayable":true`) &&
			jst == http.StatusOK && strings.Contains(string(jobBody), `"inQueue":false`) {
			break
		}
		time.Sleep(250 * time.Millisecond)
	}
	passLoc := fmt.Sprintf("%s/job/passing-pipeline/%d/", j.baseURL, passNum)

	var rRetrig result
	for attempt := 0; attempt < 3; attempt++ {
		rRetrig = jk(t, "", "retrigger", passLoc, "--json")
		if rRetrig.code == apperr.ExitOK || !strings.Contains(rRetrig.stderr, "Run was not added to queue") {
			break
		}
		time.Sleep(500 * time.Millisecond)
	}
	rRetrig.wantCode(t, apperr.ExitOK)
	rRetrig.wantOut(t, `"action": "retrigger"`)
}

func TestLocalJenkinsReadonlyPermissions(t *testing.T) {
	j := requireLocalJenkins(t)
	if j.readonlyUser == "" || j.readonlyToken == "" {
		t.Skip("readonly credentials not configured")
	}

	passNum := triggerLocalBuild(t, j, "passing-pipeline")
	waitLocalBuildDone(t, j, "passing-pipeline", passNum)

	// Switch sandbox config to readonly user.
	setupLocalJenkinsHome(t, j.baseURL, j.readonlyUser, j.readonlyToken)

	rRead := jk(t, "", "builds", fmt.Sprintf("%s/job/passing-pipeline/", j.baseURL), "--json")
	rRead.wantCode(t, apperr.ExitOK)

	rStop := jk(t, "", "stop", fmt.Sprintf("%s/job/passing-pipeline/%d/", j.baseURL, passNum))
	if rStop.code == apperr.ExitOK {
		t.Fatalf("expected readonly user stop to fail, got exit 0")
	}
}
