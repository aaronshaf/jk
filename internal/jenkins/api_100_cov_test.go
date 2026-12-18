package jenkins

import (
	"bytes"
	"io"
	"net/http"
	"testing"

	"github.com/aaronshaf/jk/internal/apperr"
	"github.com/aaronshaf/jk/internal/config"
)

func TestAPI100ErrorsAndCoreClientCoverage(t *testing.T) {
	// NewClient success + config error
	cfg := config.New("http://127.0.0.1:1", "admin", "tok")
	c, err := NewClient(cfg, "jk/test")
	if err != nil || c.BaseURL() != "http://127.0.0.1:1" {
		t.Fatalf("NewClient: %v, %v", c, err)
	}
	badCfg := &config.Config{Auth: config.Auth{Type: "env"}}
	if _, err := NewClient(badCfg, "jk/test"); err == nil {
		t.Fatalf("expected error from NewClient with missing URL")
	}

	// Probe + StreamNodeConsole + NodeConsole (200 & 404)
	routes := map[string]http.HandlerFunc{
		"GET /probe-ok": func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("X-Jenkins", "2.580.3")
			w.WriteHeader(http.StatusOK)
		},
		"GET /blue/rest/organizations/jenkins/pipelines/Team/app/runs/7/nodes/5/log/": func(w http.ResponseWriter, _ *http.Request) {
			_, _ = io.WriteString(w, "node-log-line\n")
		},
		"GET /job/Team/job/badjson/wfapi/runs": func(w http.ResponseWriter, _ *http.Request) {
			_, _ = io.WriteString(w, "not-json")
		},
		"GET /job/Team/job/badjson/7/execution/node/6/wfapi/describe": func(w http.ResponseWriter, _ *http.Request) {
			_, _ = io.WriteString(w, "not-json")
		},
		"GET /job/Team/job/badjson/7/api/json": func(w http.ResponseWriter, _ *http.Request) {
			_, _ = io.WriteString(w, "not-json")
		},
		"GET /job/Team/job/badjson/lastBuild/buildNumber": func(w http.ResponseWriter, _ *http.Request) {
			_, _ = io.WriteString(w, "not-a-number")
		},
		"GET /fingerprint/badjson/api/json": func(w http.ResponseWriter, _ *http.Request) {
			_, _ = io.WriteString(w, "not-json")
		},
		"GET /credentials/store/system/api/json": func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusNotFound)
		},
		"GET /job/Team/job/nullruns/wfapi/runs": func(w http.ResponseWriter, _ *http.Request) {
			_, _ = io.WriteString(w, "null")
		},
		"GET /job/Team/job/classiccs/7/api/json": func(w http.ResponseWriter, _ *http.Request) {
			_, _ = io.WriteString(w, `{"changeSet":{"items":[{"commitId":"999","msg":"classic","author":{"fullName":"Bob"}}]}}`)
		},
	}
	o := extOps(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if h, ok := routes[r.Method+" "+r.URL.Path]; ok {
			h(w, r)
			return
		}
		http.NotFound(w, r)
	}))

	pr, err := o.Client.Probe(extCtx, "/probe-ok")
	if err != nil || pr.Status != http.StatusOK || pr.Header.Get("X-Jenkins") != "2.580.3" {
		t.Fatalf("Probe: %+v, %v", pr, err)
	}

	info := PipelineInfo{Path: "pipelines/Team/app", BuildNumber: 7}
	var logBuf bytes.Buffer
	if err := o.StreamNodeConsole(extCtx, info, "5", &logBuf); err != nil || logBuf.String() != "node-log-line\n" {
		t.Fatalf("StreamNodeConsole: %q, %v", logBuf.String(), err)
	}
	extKind(t, o.StreamNodeConsole(extCtx, info, "404", io.Discard), apperr.KindNotFound)
	if txt, err := o.NodeConsole(extCtx, info, "5"); err != nil || txt != "node-log-line\n" {
		t.Fatalf("NodeConsole: %q, %v", txt, err)
	}
	_, err = o.NodeConsole(extCtx, info, "404")
	extKind(t, err, apperr.KindNotFound)

	// Null runs + classic single changeSet fallback
	if runs, err := o.WFAPIRuns(extCtx, "pipelines/Team/nullruns"); err != nil || len(runs) != 0 {
		t.Fatalf("null WFAPIRuns: %+v, %v", runs, err)
	}
	if cs, err := o.BuildChanges(extCtx, "pipelines/Team/classiccs/7"); err != nil || len(cs) != 1 || cs[0].CommitID != "999" {
		t.Fatalf("classic changeSet: %+v, %v", cs, err)
	}

	// 404, invalid locator, invalid JSON, and usage error paths for api_100.go
	_, err = o.WFAPIRuns(extCtx, "pipelines/Team/missing")
	extKind(t, err, apperr.KindNotFound)
	_, err = o.WFAPIRuns(extCtx, "")
	extKind(t, err, apperr.KindUsage)
	_, err = o.WFAPIRuns(extCtx, "pipelines/Team/badjson")
	extKind(t, err, apperr.KindValidation)

	_, err = o.WFAPINodeDescribe(extCtx, "pipelines/Team/missing/7", "6")
	extKind(t, err, apperr.KindNotFound)
	_, err = o.WFAPINodeDescribe(extCtx, "pipelines/Team/app/7", "")
	extKind(t, err, apperr.KindUsage)
	_, err = o.WFAPINodeDescribe(extCtx, "", "6")
	extKind(t, err, apperr.KindUsage)
	_, err = o.WFAPINodeDescribe(extCtx, "pipelines/Team/badjson/7", "6")
	extKind(t, err, apperr.KindValidation)

	_, err = o.BuildChanges(extCtx, "pipelines/Team/missing/7")
	extKind(t, err, apperr.KindNotFound)
	_, err = o.BuildChanges(extCtx, "")
	extKind(t, err, apperr.KindUsage)
	_, err = o.BuildChanges(extCtx, "pipelines/Team/badjson/7")
	extKind(t, err, apperr.KindValidation)

	extKind(t, o.DownloadArtifactsZip(extCtx, "pipelines/Team/missing/7", io.Discard), apperr.KindNotFound)
	extKind(t, o.DownloadArtifactsZip(extCtx, "", io.Discard), apperr.KindUsage)

	_, err = o.BuildNumberAlias(extCtx, "pipelines/Team/missing", "")
	extKind(t, err, apperr.KindNotFound)
	_, err = o.BuildNumberAlias(extCtx, "", "lastBuild")
	extKind(t, err, apperr.KindUsage)
	_, err = o.BuildNumberAlias(extCtx, "pipelines/Team/badjson", "lastBuild")
	extKind(t, err, apperr.KindValidation)

	extKind(t, o.CreateFolder(extCtx, "", ""), apperr.KindUsage)
	extKind(t, o.SetJobDescription(extCtx, "pipelines/Team/missing", "d"), apperr.KindNotFound)
	extKind(t, o.SetJobDescription(extCtx, "", "d"), apperr.KindUsage)
	extKind(t, o.WipeOutWorkspace(extCtx, "pipelines/Team/missing"), apperr.KindNotFound)
	extKind(t, o.WipeOutWorkspace(extCtx, ""), apperr.KindUsage)
	extKind(t, o.ScanJob(extCtx, "pipelines/Team/missing"), apperr.KindNotFound)
	extKind(t, o.ScanJob(extCtx, ""), apperr.KindUsage)

	extKind(t, o.UpdateAgentConfigXML(extCtx, "", "<s/>"), apperr.KindUsage)
	extKind(t, o.UpdateAgentConfigXML(extCtx, "a", ""), apperr.KindUsage)
	extKind(t, o.UpdateAgentConfigXML(extCtx, "missing", "<s/>"), apperr.KindNotFound)
	_, err = o.AgentLog(extCtx, "")
	extKind(t, err, apperr.KindUsage)
	_, err = o.AgentLog(extCtx, "missing")
	extKind(t, err, apperr.KindNotFound)

	_, err = o.ViewConfigXML(extCtx, "")
	extKind(t, err, apperr.KindUsage)
	_, err = o.ViewConfigXML(extCtx, "missing")
	extKind(t, err, apperr.KindNotFound)
	extKind(t, o.UpdateViewConfigXML(extCtx, "", "<v/>"), apperr.KindUsage)
	extKind(t, o.UpdateViewConfigXML(extCtx, "v", ""), apperr.KindUsage)
	extKind(t, o.UpdateViewConfigXML(extCtx, "missing", "<v/>"), apperr.KindNotFound)

	_, err = o.ScriptConsole(extCtx, "")
	extKind(t, err, apperr.KindUsage)
	_, err = o.Fingerprint(extCtx, "")
	extKind(t, err, apperr.KindUsage)
	_, err = o.Fingerprint(extCtx, "missing")
	extKind(t, err, apperr.KindNotFound)
	_, err = o.Fingerprint(extCtx, "badjson")
	extKind(t, err, apperr.KindValidation)
	_, err = o.CredentialDomains(extCtx)
	extKind(t, err, apperr.KindNotFound)
}
