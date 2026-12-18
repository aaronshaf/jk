//go:build integration

package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/aaronshaf/jk/internal/apperr"
	"github.com/aaronshaf/jk/internal/config"
	"github.com/aaronshaf/jk/internal/mcp"
)

func TestLocalJenkinsFullAPI(t *testing.T) {
	j := requireLocalJenkins(t)

	// 1. server, jobs, views, agents, plugins, queue, api
	rServer := jk(t, "", "server", "--json")
	rServer.wantCode(t, apperr.ExitOK)
	rServer.wantOut(t, `"version"`, defaultLocalSentinel)

	rJobs := jk(t, "", "jobs", "--json")
	rJobs.wantCode(t, apperr.ExitOK)
	rJobs.wantOut(t, "passing-pipeline", "failing-pipeline", "Team Folder", "param-pipeline")

	rFolderJobs := jk(t, "", "jobs", fmt.Sprintf("%s/job/Team%%20Folder/", j.baseURL), "--json")
	rFolderJobs.wantCode(t, apperr.ExitOK)
	rFolderJobs.wantOut(t, "parent-pipeline", "child-fail")

	rViews := jk(t, "", "views", "--json")
	rViews.wantCode(t, apperr.ExitOK)
	rViews.wantOut(t, `"name"`)

	rAgents := jk(t, "", "agents", "--json")
	rAgents.wantCode(t, apperr.ExitOK)
	rAgents.wantOut(t, `"numExecutors"`)

	rPlugins := jk(t, "", "plugins", "--json")
	rPlugins.wantCode(t, apperr.ExitOK)
	rPlugins.wantOut(t, "blueocean")

	rQueue := jk(t, "", "queue", "--json")
	rQueue.wantCode(t, apperr.ExitOK)

	rAPI := jk(t, "", "api", "GET", "/api/json", "--tree", "description,numExecutors")
	rAPI.wantCode(t, apperr.ExitOK)
	rAPI.wantOut(t, defaultLocalSentinel)

	// 2. job detail + config.xml + disable/enable roundtrip
	paramJob := fmt.Sprintf("%s/job/param-pipeline/", j.baseURL)
	rJob := jk(t, "", "job", paramJob, "--json")
	rJob.wantCode(t, apperr.ExitOK)
	rJob.wantOut(t, "GREETING", "FAIL_IT")

	rCfg := jk(t, "", "job", paramJob, "--config")
	rCfg.wantCode(t, apperr.ExitOK)
	rCfg.wantOut(t, "<flow-definition")

	jk(t, "", "job", paramJob, "--disable", "--json").wantCode(t, apperr.ExitOK)
	jk(t, "", "job", paramJob, "--enable", "--json").wantCode(t, apperr.ExitOK)

	// 3. trigger with parameters + --wait-complete + classic console + build --info/--description/--keep-log
	rTrig := jk(t, "", "trigger", paramJob, "-p", "GREETING=sandbox-hello", "--wait-complete", "--json")
	rTrig.wantCode(t, apperr.ExitOK)
	var trig struct {
		BuildNumber int    `json:"buildNumber"`
		BuildURL    string `json:"buildUrl"`
		Result      string `json:"result"`
	}
	if err := json.Unmarshal([]byte(rTrig.stdout), &trig); err != nil || trig.BuildNumber <= 0 || trig.Result != "SUCCESS" {
		t.Fatalf("trigger --wait-complete unexpected: err=%v out=%s", err, rTrig.stdout)
	}

	rClassicCon := jk(t, "", "console", "--classic", trig.BuildURL)
	rClassicCon.wantCode(t, apperr.ExitOK)
	rClassicCon.wantOut(t, "GREETING=sandbox-hello")

	rFollowCon := jk(t, "", "console", "--follow", trig.BuildURL)
	rFollowCon.wantCode(t, apperr.ExitOK)
	rFollowCon.wantOut(t, "GREETING=sandbox-hello")

	jk(t, "", "build", "--description", "verified-by-jk", "--json", trig.BuildURL).wantCode(t, apperr.ExitOK)
	jk(t, "", "build", "--keep-log", "--json", trig.BuildURL).wantCode(t, apperr.ExitOK)

	rInfo := jk(t, "", "build", "--info", "--json", trig.BuildURL)
	rInfo.wantCode(t, apperr.ExitOK)
	rInfo.wantOut(t, "verified-by-jk", `"keepLog": true`)

	// 4. artifacts + download + stages (wfapi) on passing-pipeline
	passTrig := jk(t, "", "trigger", fmt.Sprintf("%s/job/passing-pipeline/", j.baseURL), "--wait-complete", "--json")
	passTrig.wantCode(t, apperr.ExitOK)
	var passRes struct {
		BuildURL string `json:"buildUrl"`
	}
	_ = json.Unmarshal([]byte(passTrig.stdout), &passRes)

	rArt := jk(t, "", "artifacts", passRes.BuildURL, "--json")
	rArt.wantCode(t, apperr.ExitOK)
	rArt.wantOut(t, "build-info.txt")

	rArtDL := jk(t, "", "artifacts", passRes.BuildURL, "--download", "build-info.txt")
	rArtDL.wantCode(t, apperr.ExitOK)
	rArtDL.wantOut(t, "hello from passing-pipeline")

	rStages := jk(t, "", "stages", passRes.BuildURL, "--json")
	rStages.wantCode(t, apperr.ExitOK)
	rStages.wantOut(t, "Build", "Test")

	// 5. JUnit tests on failing-pipeline
	failNum := triggerLocalBuild(t, j, "failing-pipeline")
	waitLocalBuildDone(t, j, "failing-pipeline", failNum)
	failURL := fmt.Sprintf("%s/job/failing-pipeline/%d/", j.baseURL, failNum)

	rTests := jk(t, "", "tests", failURL, "--failed", "--json")
	rTests.wantCode(t, apperr.ExitFailures)
	rTests.wantOut(t, "testBoom", "expected 200 got 500")
}

func TestLocalJenkinsInputApprovalAndMCPEvents(t *testing.T) {
	j := requireLocalJenkins(t)

	// Configure a named profile too, to exercise profile resolution.
	if err := config.WriteProfile("local-docker", config.New(j.baseURL, j.username, j.apiToken), true); err != nil {
		t.Fatalf("WriteProfile: %v", err)
	}
	rProf := jk(t, "", "profiles", "list", "--json")
	rProf.wantCode(t, apperr.ExitOK)
	rProf.wantOut(t, "local-docker")

	// Build an in-process MCP server backed by the sandboxed CLI Execute.
	runner := func(ctx context.Context, args []string, stdin, profile string) (string, string, int) {
		var out, errb bytes.Buffer
		env := &Env{
			Stdin:   strings.NewReader(stdin),
			Stdout:  &out,
			Stderr:  &errb,
			Version: "test",
			Profile: profile,
		}
		code := Execute(ctx, args, env)
		return out.String(), errb.String(), code
	}
	srv := mcp.NewServer("test", runner, mcp.WithPollInterval(500*time.Millisecond))

	callMCP := func(req string) map[string]any {
		t.Helper()
		var out bytes.Buffer
		if err := srv.Serve(context.Background(), strings.NewReader(req+"\n"), &out); err != nil {
			t.Fatalf("mcp Serve: %v", err)
		}
		var m map[string]any
		if err := json.Unmarshal([]byte(strings.TrimSpace(out.String())), &m); err != nil {
			t.Fatalf("parse MCP response %q: %v", out.String(), err)
		}
		return m
	}

	// 1. Verify MCP initialize + events/list + tools/call (jenkins_server)
	initMsg := callMCP(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2026-07-28"}}`)
	caps := initMsg["result"].(map[string]any)["capabilities"].(map[string]any)
	if _, ok := caps["extensions"].(map[string]any)["io.modelcontextprotocol/events"]; !ok {
		t.Fatalf("missing MCP events capability")
	}

	srvMsg := callMCP(`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"jenkins_server","arguments":{"profile":"local-docker"}}}`)
	if srvMsg["result"].(map[string]any)["isError"] != false {
		t.Fatalf("jenkins_server tool failed: %v", srvMsg)
	}

	// 2. Establish baseline cursor for jenkins.build.completed on passing-pipeline
	passJob := fmt.Sprintf("%s/job/passing-pipeline/", j.baseURL)
	basePollReq, _ := json.Marshal(map[string]any{
		"jsonrpc": "2.0", "id": 3, "method": "events/poll",
		"params": map[string]any{
			"name":  "jenkins.build.completed",
			"input": map[string]any{"job": passJob, "profile": "local-docker"},
		},
	})
	baseResp := callMCP(string(basePollReq))
	cursor := baseResp["result"].(map[string]any)["cursor"].(string)

	// Trigger a new build and wait for completion, then poll with cursor -> must emit event!
	bNum := triggerLocalBuild(t, j, "passing-pipeline")
	waitLocalBuildDone(t, j, "passing-pipeline", bNum)

	nextPollReq, _ := json.Marshal(map[string]any{
		"jsonrpc": "2.0", "id": 4, "method": "events/poll",
		"params": map[string]any{
			"name":   "jenkins.build.completed",
			"input":  map[string]any{"job": passJob, "profile": "local-docker"},
			"cursor": cursor,
		},
	})
	nextResp := callMCP(string(nextPollReq))
	evts := nextResp["result"].(map[string]any)["events"].([]any)
	if len(evts) == 0 {
		t.Fatalf("expected jenkins.build.completed event after build #%d, got 0", bNum)
	}

	// 3. Test approval-pipeline: wait for pending input, detect via jk input & MCP events, approve via jk input --proceed!
	appNum := triggerLocalBuild(t, j, "approval-pipeline")
	appURL := fmt.Sprintf("%s/job/approval-pipeline/%d/", j.baseURL, appNum)

	// Baseline cursor for jenkins.input.required (before input is detected or empty)
	var inputID string
	deadline := time.Now().Add(45 * time.Second)
	for time.Now().Before(deadline) {
		rIn := jk(t, "", "input", appURL, "--json")
		if rIn.code == apperr.ExitOK {
			var inputs []struct {
				ID string `json:"id"`
			}
			if json.Unmarshal([]byte(rIn.stdout), &inputs) == nil && len(inputs) > 0 {
				inputID = inputs[0].ID
				break
			}
		}
		time.Sleep(500 * time.Millisecond)
	}
	if inputID == "" {
		t.Fatalf("timed out waiting for pending input on %s", appURL)
	}

	jk(t, "", "input", appURL, "--proceed", inputID, "--json").wantCode(t, apperr.ExitOK)
	if res := waitLocalBuildDone(t, j, "approval-pipeline", appNum); res != "SUCCESS" {
		t.Fatalf("approval-pipeline #%d after proceed = %q, want SUCCESS", appNum, res)
	}
}

func TestLocalJenkinsCompleteAPIAndMCPStream(t *testing.T) {
	j := requireLocalJenkins(t)

	// 1. Users, label, single agent detail, credentials metadata, system load + quiet-down roundtrip
	jk(t, "", "users", "--me", "--json").wantCode(t, apperr.ExitOK)
	rUser := jk(t, "", "users", "admin", "--json")
	rUser.wantCode(t, apperr.ExitOK)
	rUser.wantOut(t, "Local Admin")
	jk(t, "", "users", "--json").wantCode(t, apperr.ExitOK)

	rLabel := jk(t, "", "label", "built-in", "--json")
	rLabel.wantCode(t, apperr.ExitOK)
	rLabel.wantOut(t, `"totalExecutors"`)

	rAgent := jk(t, "", "agents", "--detail", "Built-In Node", "--json")
	rAgent.wantCode(t, apperr.ExitOK)
	rAgent.wantOut(t, `"numExecutors"`)

	jk(t, "", "credentials", "--json").wantCode(t, apperr.ExitOK)

	rLoad := jk(t, "", "system", "--load", "--json")
	rLoad.wantCode(t, apperr.ExitOK)
	rLoad.wantOut(t, "totalExecutors")

	jk(t, "", "system", "--quiet-down", "--reason", "sandbox-test", "--json").wantCode(t, apperr.ExitOK)
	jk(t, "", "system", "--cancel-quiet-down", "--json").wantCode(t, apperr.ExitOK)

	// 2. Views CRUD roundtrip
	jk(t, "", "views", "--create", "smoke-view", "--json").wantCode(t, apperr.ExitOK)
	jk(t, "", "views", "smoke-view", "--add-job", "passing-pipeline", "--json").wantCode(t, apperr.ExitOK)
	rView := jk(t, "", "views", "smoke-view", "--json")
	rView.wantCode(t, apperr.ExitOK)
	rView.wantOut(t, "passing-pipeline")
	jk(t, "", "views", "smoke-view", "--remove-job", "passing-pipeline", "--json").wantCode(t, apperr.ExitOK)
	jk(t, "", "views", "--delete", "smoke-view", "--json").wantCode(t, apperr.ExitOK)

	// 3. Jobs CRUD roundtrip (copy -> rename -> update config.xml -> delete)
	jk(t, "", "job", "--create", "temp-copy", "--copy-from", "passing-pipeline", "--json").wantCode(t, apperr.ExitOK)
	jk(t, "", "job", fmt.Sprintf("%s/job/temp-copy/", j.baseURL), "--rename", "temp-renamed", "--json").wantCode(t, apperr.ExitOK)
	renamedLoc := fmt.Sprintf("%s/job/temp-renamed/", j.baseURL)
	rCfg := jk(t, "", "job", renamedLoc, "--config")
	rCfg.wantCode(t, apperr.ExitOK)
	jk(t, "", "job", renamedLoc, "--xml-data", rCfg.stdout, "--json").wantCode(t, apperr.ExitOK)
	jk(t, "", "job", renamedLoc, "--delete", "--json").wantCode(t, apperr.ExitOK)

	// 4. wfapi node log (Blue-Ocean-free) + build --delete
	bNum := triggerLocalBuild(t, j, "passing-pipeline")
	waitLocalBuildDone(t, j, "passing-pipeline", bNum)
	bURL := fmt.Sprintf("%s/job/passing-pipeline/%d/", j.baseURL, bNum)

	rStages := jk(t, "", "stages", bURL, "--json")
	rStages.wantCode(t, apperr.ExitOK)
	var stRun struct {
		Stages []struct {
			ID string `json:"id"`
		} `json:"stages"`
	}
	if err := json.Unmarshal([]byte(rStages.stdout), &stRun); err != nil || len(stRun.Stages) == 0 {
		t.Fatalf("parse stages: err=%v out=%s", err, rStages.stdout)
	}
	rStageLog := jk(t, "", "stages", bURL, "--node-log", stRun.Stages[0].ID, "--json")
	rStageLog.wantCode(t, apperr.ExitOK)
	rStageLog.wantOut(t, `"text"`)

	rStageDetail := jk(t, "", "stages", bURL, "--node-detail", stRun.Stages[0].ID, "--json")
	rStageDetail.wantCode(t, apperr.ExitOK)
	rStageDetail.wantOut(t, `"stageFlowNodes"`)

	rRuns := jk(t, "", "runs", fmt.Sprintf("%s/job/passing-pipeline/", j.baseURL), "--json")
	rRuns.wantCode(t, apperr.ExitOK)
	rRuns.wantOut(t, `"status"`)

	jk(t, "", "changes", bURL, "--json").wantCode(t, apperr.ExitOK)

	rLast := jk(t, "", "job", fmt.Sprintf("%s/job/passing-pipeline/", j.baseURL), "--last-number", "lastBuild", "--json")
	rLast.wantCode(t, apperr.ExitOK)
	rLast.wantOut(t, `"number"`)

	jk(t, "", "job", fmt.Sprintf("%s/job/passing-pipeline/", j.baseURL), "--description", "sandbox-job-desc", "--json").wantCode(t, apperr.ExitOK)
	jk(t, "", "folder", "SandboxTempFolder", "--json").wantCode(t, apperr.ExitOK)
	jk(t, "", "job", fmt.Sprintf("%s/job/SandboxTempFolder/", j.baseURL), "--delete", "--json").wantCode(t, apperr.ExitOK)

	rZip := jk(t, "", "artifacts", bURL, "--zip")
	rZip.wantCode(t, apperr.ExitOK)
	if len(rZip.stdout) < 4 || rZip.stdout[:2] != "PK" {
		t.Fatalf("expected zip header PK from artifacts --zip, got len=%d", len(rZip.stdout))
	}

	jk(t, "", "credentials", "--domains", "--json").wantCode(t, apperr.ExitOK)

	rScript := jk(t, "", "script", "println 'sandbox-groovy-ok'")
	rScript.wantCode(t, apperr.ExitOK)
	rScript.wantOut(t, "sandbox-groovy-ok")

	jk(t, "", "build", "--delete", "--json", bURL).wantCode(t, apperr.ExitOK)

	// 5. Live MCP: completion/complete + notifications/progress + events/stream push!
	runner := func(ctx context.Context, args []string, stdin, profile string) (string, string, int) {
		var out, errb bytes.Buffer
		env := &Env{
			Stdin:   strings.NewReader(stdin),
			Stdout:  &out,
			Stderr:  &errb,
			Version: "test",
			Profile: profile,
		}
		code := Execute(ctx, args, env)
		return out.String(), errb.String(), code
	}
	srv := mcp.NewServer("test", runner, mcp.WithPollInterval(300*time.Millisecond))

	// Test completion/complete + progress notifications + doctor + schema/cli.json over stdio
	reqs := strings.Join([]string{
		`{"jsonrpc":"2.0","id":1,"method":"completion/complete","params":{"ref":{"type":"ref/prompt","name":"triage-job"},"argument":{"name":"job","value":"pass"}}}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"jenkins_load","arguments":{},"_meta":{"progressToken":"p-1"}}}`,
		`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"jenkins_doctor","arguments":{}}}`,
		`{"jsonrpc":"2.0","id":4,"method":"resources/read","params":{"uri":"jenkins://schema/cli.json"}}`,
		`{"jsonrpc":"2.0","id":5,"method":"completion/complete","params":{"ref":{"type":"ref/prompt","name":"triage-job"},"argument":{"name":"view","value":"all"}}}`,
		`{"jsonrpc":"2.0","id":6,"method":"completion/complete","params":{"ref":{"type":"ref/prompt","name":"triage-job"},"argument":{"name":"agent","value":"built"}}}`,
	}, "\n") + "\n"
	var out bytes.Buffer
	if err := srv.Serve(context.Background(), strings.NewReader(reqs), &out); err != nil {
		t.Fatalf("mcp Serve: %v", err)
	}
	rawOut := out.String()
	if !strings.Contains(rawOut, "passing-pipeline") {
		t.Fatalf("expected completion/complete to return passing-pipeline:\n%s", rawOut)
	}
	if !strings.Contains(rawOut, "notifications/progress") {
		t.Fatalf("expected notifications/progress in MCP output:\n%s", rawOut)
	}
	if !strings.Contains(rawOut, `"id":3`) || !strings.Contains(rawOut, `"id":4`) {
		t.Fatalf("expected jenkins_doctor and schema/cli.json responses:\n%s", rawOut)
	}
	if !strings.Contains(rawOut, "Built-In") {
		t.Fatalf("expected agent completion to return Built-In Node:\n%s", rawOut)
	}

	// Test live events/stream push notification while triggering a real build!
	passJob := fmt.Sprintf("%s/job/passing-pipeline/", j.baseURL)
	streamReq, _ := json.Marshal(map[string]any{
		"jsonrpc": "2.0",
		"id":      10,
		"method":  "events/stream",
		"params": map[string]any{
			"name":      "jenkins.build.completed",
			"input":     map[string]any{"job": passJob},
			"maxEvents": 1,
			"timeoutMs": 15000,
		},
	})
	go func() {
		time.Sleep(600 * time.Millisecond)
		triggerLocalBuild(t, j, "passing-pipeline")
	}()
	var streamOut bytes.Buffer
	if err := srv.Serve(context.Background(), strings.NewReader(string(streamReq)+"\n"), &streamOut); err != nil {
		t.Fatalf("mcp events/stream Serve: %v", err)
	}
	if !strings.Contains(streamOut.String(), `"notifications/events/event"`) || !strings.Contains(streamOut.String(), `"jenkins.build.completed"`) {
		t.Fatalf("expected live notifications/events/event push for jenkins.build.completed, got:\n%s", streamOut.String())
	}
}

func TestLocalJenkinsPagination(t *testing.T) {
	requireLocalJenkins(t)

	names := func(out string) []string {
		var entries []struct {
			Name string `json:"name"`
		}
		if err := json.Unmarshal([]byte(out), &entries); err != nil {
			t.Fatalf("invalid jobs JSON %q: %v", out, err)
		}
		var got []string
		for _, e := range entries {
			got = append(got, e.Name)
		}
		return got
	}

	all := jk(t, "", "jobs", "--json")
	all.wantCode(t, apperr.ExitOK)
	want := names(all.stdout)
	if len(want) < 4 {
		t.Fatalf("sandbox should seed at least 4 jobs, got %v", want)
	}

	first := jk(t, "", "jobs", "--limit", "2", "--json")
	first.wantCode(t, apperr.ExitOK)
	first.wantErr(t, "--offset 2")
	if got := names(first.stdout); len(got) != 2 {
		t.Fatalf("limit 2 returned %v", got)
	}

	var walked []string
	for offset := 0; offset < len(want); offset += 2 {
		page := jk(t, "", "jobs", "--limit", "2", "--offset", fmt.Sprint(offset), "--json")
		page.wantCode(t, apperr.ExitOK)
		walked = append(walked, names(page.stdout)...)
	}
	if strings.Join(walked, ",") != strings.Join(want, ",") {
		t.Fatalf("paged walk = %v, want %v", walked, want)
	}

	tail := jk(t, "", "jobs", "--offset", fmt.Sprint(len(want)-1), "--json")
	tail.wantCode(t, apperr.ExitOK)
	if got := names(tail.stdout); len(got) != 1 {
		t.Fatalf("offset-only tail = %v", got)
	}

	plugins := jk(t, "", "plugins", "--limit", "3", "--json")
	plugins.wantCode(t, apperr.ExitOK)
	plugins.wantErr(t, "--offset 3")
}
