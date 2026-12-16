package jenkins

import (
	"bytes"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/aaronshaf/jk/internal/apperr"
)

func TestAPI100Operations(t *testing.T) {
	o := extOps(t, extMux(t, map[string]http.HandlerFunc{
		"GET /job/Team/job/app/wfapi/runs": func(w http.ResponseWriter, _ *http.Request) {
			_, _ = io.WriteString(w, `[{"id":"7","name":"#7","status":"SUCCESS","durationMillis":120}]`)
		},
		"GET /job/Team/job/app/7/execution/node/6/wfapi/describe": func(w http.ResponseWriter, _ *http.Request) {
			_, _ = io.WriteString(w, `{"id":"6","name":"Build","status":"SUCCESS","stageFlowNodes":[{"id":"8","name":"sh","status":"SUCCESS"}]}`)
		},
		"GET /job/Team/job/app/7/api/json": func(w http.ResponseWriter, _ *http.Request) {
			_, _ = io.WriteString(w, `{"changeSets":[{"items":[{"commitId":"abc1234","msg":"fix","author":{"fullName":"Dev"},"affectedPaths":["a.go"]}]}]}`)
		},
		"GET /job/Team/job/app/7/artifact/*zip*/archive.zip": func(w http.ResponseWriter, _ *http.Request) {
			_, _ = io.WriteString(w, "PK\x03\x04zipdata")
		},
		"GET /job/Team/job/app/lastSuccessfulBuild/buildNumber": func(w http.ResponseWriter, _ *http.Request) {
			_, _ = io.WriteString(w, "7\n")
		},
		"POST /createItem": func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusOK)
		},
		"POST /job/Team/job/app/description": func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusFound)
		},
		"POST /job/Team/job/app/doWipeOutWorkspace": func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusFound)
		},
		"POST /job/Team/job/app/build": func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusCreated)
		},
		"POST /computer/agent-1/config.xml": func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusOK)
		},
		"GET /computer/agent-1/logText/progressiveText": func(w http.ResponseWriter, _ *http.Request) {
			_, _ = io.WriteString(w, "agent connected\n")
		},
		"GET /view/All/config.xml": func(w http.ResponseWriter, _ *http.Request) {
			_, _ = io.WriteString(w, "<hudson.model.AllView/>")
		},
		"POST /view/All/config.xml": func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusOK)
		},
		"POST /restart": func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusFound)
		},
		"POST /reload": func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusFound)
		},
		"POST /scriptText": func(w http.ResponseWriter, _ *http.Request) {
			_, _ = io.WriteString(w, "Result: 42\n")
		},
		"GET /fingerprint/deadbeef/api/json": func(w http.ResponseWriter, _ *http.Request) {
			_, _ = io.WriteString(w, `{"fileName":"app.jar","hash":"deadbeef"}`)
		},
		"GET /credentials/store/system/api/json": func(w http.ResponseWriter, _ *http.Request) {
			_, _ = io.WriteString(w, `{"domains":{"_":{"urlName":"_","displayName":"Global"}}}`)
		},
	}))

	runs, err := o.WFAPIRuns(extCtx, "pipelines/Team/app")
	if err != nil || len(runs) != 1 || runs[0].ID != "7" {
		t.Fatalf("WFAPIRuns: %+v, %v", runs, err)
	}
	nd, err := o.WFAPINodeDescribe(extCtx, "pipelines/Team/app/7", "6")
	if err != nil || nd.Name != "Build" || len(nd.StageFlowNodes) != 1 {
		t.Fatalf("WFAPINodeDescribe: %+v, %v", nd, err)
	}
	changes, err := o.BuildChanges(extCtx, "pipelines/Team/app/7")
	if err != nil || len(changes) != 1 || changes[0].CommitID != "abc1234" {
		t.Fatalf("BuildChanges: %+v, %v", changes, err)
	}
	var zipBuf bytes.Buffer
	if err := o.DownloadArtifactsZip(extCtx, "pipelines/Team/app/7", &zipBuf); err != nil || !strings.HasPrefix(zipBuf.String(), "PK") {
		t.Fatalf("DownloadArtifactsZip: %q, %v", zipBuf.String(), err)
	}
	num, err := o.BuildNumberAlias(extCtx, "pipelines/Team/app", "lastSuccessfulBuild")
	if err != nil || num != 7 {
		t.Fatalf("BuildNumberAlias: %d, %v", num, err)
	}
	if _, err := o.BuildNumberAlias(extCtx, "pipelines/Team/app", "bogus"); err == nil {
		t.Fatalf("expected error for bogus alias")
	} else {
		extKind(t, err, apperr.KindUsage)
	}
	if err := o.CreateFolder(extCtx, "", "NewFolder"); err != nil {
		t.Fatalf("CreateFolder: %v", err)
	}
	if err := o.SetJobDescription(extCtx, "pipelines/Team/app", "desc"); err != nil {
		t.Fatalf("SetJobDescription: %v", err)
	}
	if err := o.WipeOutWorkspace(extCtx, "pipelines/Team/app"); err != nil {
		t.Fatalf("WipeOutWorkspace: %v", err)
	}
	if err := o.ScanJob(extCtx, "pipelines/Team/app"); err != nil {
		t.Fatalf("ScanJob: %v", err)
	}
	if err := o.UpdateAgentConfigXML(extCtx, "agent-1", "<slave/>"); err != nil {
		t.Fatalf("UpdateAgentConfigXML: %v", err)
	}
	alog, err := o.AgentLog(extCtx, "agent-1")
	if err != nil || !strings.Contains(alog, "agent connected") {
		t.Fatalf("AgentLog: %q, %v", alog, err)
	}
	vxml, err := o.ViewConfigXML(extCtx, "All")
	if err != nil || !strings.Contains(vxml, "AllView") {
		t.Fatalf("ViewConfigXML: %q, %v", vxml, err)
	}
	if err := o.UpdateViewConfigXML(extCtx, "All", "<hudson.model.AllView/>"); err != nil {
		t.Fatalf("UpdateViewConfigXML: %v", err)
	}
	if err := o.Restart(extCtx); err != nil {
		t.Fatalf("Restart: %v", err)
	}
	if err := o.ReloadConfig(extCtx); err != nil {
		t.Fatalf("ReloadConfig: %v", err)
	}
	sout, err := o.ScriptConsole(extCtx, "println 42")
	if err != nil || !strings.Contains(sout, "42") {
		t.Fatalf("ScriptConsole: %q, %v", sout, err)
	}
	fp, err := o.Fingerprint(extCtx, "deadbeef")
	if err != nil || fp.FileName != "app.jar" {
		t.Fatalf("Fingerprint: %+v, %v", fp, err)
	}
	doms, err := o.CredentialDomains(extCtx)
	if err != nil || len(doms) != 1 || doms[0].URLName != "_" {
		t.Fatalf("CredentialDomains: %+v, %v", doms, err)
	}
}
