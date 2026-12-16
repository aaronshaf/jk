package cli

import (
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/aaronshaf/jk/internal/apperr"
	"github.com/aaronshaf/jk/internal/config"
)

func TestAPI100CLICommands(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/job/app/wfapi/runs":
			_, _ = io.WriteString(w, `[{"id":"3","name":"#3","status":"SUCCESS","durationMillis":250}]`)
		case r.Method == http.MethodGet && r.URL.Path == "/job/app/3/execution/node/6/wfapi/describe":
			_, _ = io.WriteString(w, `{"id":"6","name":"Build","status":"SUCCESS","stageFlowNodes":[{"id":"7","name":"sh","status":"SUCCESS"}]}`)
		case r.Method == http.MethodGet && r.URL.Path == "/job/app/3/api/json":
			_, _ = io.WriteString(w, `{"changeSets":[{"items":[{"commitId":"12345678","msg":"feat","author":{"fullName":"Ada"}}]}]}`)
		case r.Method == http.MethodGet && r.URL.Path == "/job/app/3/artifact/*zip*/archive.zip":
			_, _ = io.WriteString(w, "PK\x03\x04zip")
		case r.Method == http.MethodGet && r.URL.Path == "/job/app/lastBuild/buildNumber":
			_, _ = io.WriteString(w, "3\n")
		case r.Method == http.MethodPost && r.URL.Path == "/createItem":
			w.WriteHeader(http.StatusOK)
		case r.Method == http.MethodPost && (r.URL.Path == "/job/app/description" || r.URL.Path == "/job/app/doWipeOutWorkspace" || r.URL.Path == "/job/app/build"):
			w.WriteHeader(http.StatusFound)
		case r.Method == http.MethodGet && r.URL.Path == "/fingerprint/abcd1234/api/json":
			_, _ = io.WriteString(w, `{"fileName":"out.tgz","hash":"abcd1234"}`)
		case r.Method == http.MethodPost && r.URL.Path == "/scriptText":
			_, _ = io.WriteString(w, "ok-groovy\n")
		case r.Method == http.MethodGet && r.URL.Path == "/credentials/store/system/api/json":
			_, _ = io.WriteString(w, `{"domains":{"_":{"urlName":"_","displayName":"Global"}}}`)
		case r.Method == http.MethodPost && (r.URL.Path == "/restart" || r.URL.Path == "/reload"):
			w.WriteHeader(http.StatusFound)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)

	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", "")
	t.Setenv("NO_COLOR", "1")
	t.Setenv("JENKINS_URL", "")
	t.Setenv("JENKINS_USERNAME", "")
	t.Setenv("JENKINS_API_TOKEN", "")
	t.Setenv("JK_PROFILE", "")
	if err := config.Write(config.New(srv.URL, "admin", "tok")); err != nil {
		t.Fatal(err)
	}

	jk(t, "", "runs", "pipelines/app", "--json").wantCode(t, apperr.ExitOK)
	jk(t, "", "runs", "pipelines/app").wantCode(t, apperr.ExitOK)
	jk(t, "", "stages", "pipelines/app/3", "--node-detail", "6", "--json").wantCode(t, apperr.ExitOK)
	jk(t, "", "changes", "pipelines/app/3", "--json").wantCode(t, apperr.ExitOK)
	jk(t, "", "changes", "pipelines/app/3").wantCode(t, apperr.ExitOK)
	jk(t, "", "artifacts", "pipelines/app/3", "--zip", "-o", filepath.Join(t.TempDir(), "a.zip")).wantCode(t, apperr.ExitOK)
	jk(t, "", "job", "pipelines/app", "--last-number", "lastBuild", "--json").wantCode(t, apperr.ExitOK)
	jk(t, "", "job", "pipelines/app", "--description", "hi", "--json").wantCode(t, apperr.ExitOK)
	jk(t, "", "job", "pipelines/app", "--wipe-workspace", "--json").wantCode(t, apperr.ExitOK)
	jk(t, "", "job", "pipelines/app", "--scan", "--json").wantCode(t, apperr.ExitOK)
	jk(t, "", "folder", "MyFolder", "--json").wantCode(t, apperr.ExitOK)
	jk(t, "", "fingerprint", "abcd1234", "--json").wantCode(t, apperr.ExitOK)
	jk(t, "", "script", "println 'hi'").wantCode(t, apperr.ExitOK)
	jk(t, "", "credentials", "--domains", "--json").wantCode(t, apperr.ExitOK)
	jk(t, "", "system", "--reload", "--json").wantCode(t, apperr.ExitOK)
	jk(t, "", "system", "--restart", "--json").wantCode(t, apperr.ExitOK)
}
