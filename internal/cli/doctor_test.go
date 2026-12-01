package cli

import (
	"crypto/tls"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/aaronshaf/jk/internal/apperr"
	"github.com/aaronshaf/jk/internal/fakejenkins"
)

func decodeDoctor(t *testing.T, out string) doctorReport {
	t.Helper()
	var rep doctorReport
	if err := json.Unmarshal([]byte(out), &rep); err != nil {
		t.Fatalf("not JSON: %v\n%s", err, out)
	}
	return rep
}

func (r doctorReport) status(name string) string {
	for _, c := range r.Checks {
		if strings.HasPrefix(c.Name, name) {
			return c.Status
		}
	}
	return "missing"
}

func TestDoctorAllGood(t *testing.T) {
	newServer(t)
	r := jk(t, "", "doctor")
	r.wantCode(t, 0)
	r.wantOut(t, "jk doctor", "Config file", "Credentials: user tester", "Jenkins reachable: Jenkins 2.440.1",
		"Credentials accepted: signed in as Test User (tester)", "Blue Ocean API: available", "6 passed, 0 warning(s), 0 failed")
	if strings.Contains(r.stdout+r.stderr, fakejenkins.Token) {
		t.Error("the API token must never be printed")
	}

	j := jk(t, "", "doctor", "--json")
	j.wantCode(t, 0)
	rep := decodeDoctor(t, j.stdout)
	if !rep.OK || rep.status("Blue Ocean") != "ok" || strings.Contains(j.stdout, fakejenkins.Token) {
		t.Errorf("report = %+v", rep)
	}

	b := jk(t, "", "doctor", projMain10)
	b.wantCode(t, 0)
	b.wantOut(t, "Build pipelines/Proj/main/10: readable, 4 nodes")
}

func TestDoctorReportsEachFailureWithAFixAndTheRightExitCode(t *testing.T) {
	setupHome(t, nil)
	r := jk(t, "", "doctor")
	r.wantCode(t, apperr.ExitConfig)
	r.wantOut(t, "does not exist", "Fix: Run: jk setup", "0 passed, 0 warning(s), 1 failed")

	writeConfig(t, "{broken")
	r = jk(t, "", "doctor")
	r.wantCode(t, apperr.ExitConfig)
	r.wantOut(t, "Config contents")

	writeConfig(t, `{"auth":{"type":"env"}}`)
	r = jk(t, "", "doctor")
	r.wantCode(t, apperr.ExitConfig)
	r.wantOut(t, "JENKINS_USERNAME, JENKINS_API_TOKEN")

	t.Setenv("JENKINS_USERNAME", "u")
	t.Setenv("JENKINS_API_TOKEN", "t")
	r = jk(t, "", "doctor")
	r.wantCode(t, apperr.ExitConfig)
	r.wantOut(t, "Jenkins URL")
}

func TestDoctorLooseConfigPermissionsWarn(t *testing.T) {
	newServer(t)
	p := filepath.Join(os.Getenv("HOME"), ".config", "jk", "config.json")
	if err := os.Chmod(p, 0o644); err != nil {
		t.Fatal(err)
	}
	r := jk(t, "", "doctor")
	r.wantCode(t, 0)
	r.wantOut(t, "Config permissions", "0644", "Fix: Run: chmod 600", "1 warning(s)")
}

func TestDoctorWrongCredentials(t *testing.T) {
	newServer(t)
	writeConfig(t, strings.Replace(fakeConfig(t), fakejenkinsToken(), "wrong", 1))
	r := jk(t, "", "doctor")
	r.wantCode(t, apperr.ExitAuth)
	r.wantOut(t, "Credentials accepted", "Authentication failed", "Create a new API token")
}

func TestDoctorServerShapes(t *testing.T) {
	cases := []struct {
		name    string
		handler http.HandlerFunc
		code    int
		want    []string
	}{
		{"no blue ocean", func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/api/json":
				_, _ = w.Write([]byte(`{}`))
			case "/me/api/json":
				_, _ = w.Write([]byte(`{"id":"u","fullName":"U"}`))
			default:
				http.NotFound(w, r)
			}
		}, apperr.ExitNotFound, []string{"Blue Ocean plugin", "stop and retrigger work without it"}},
		{"anonymous", func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/me/api/json":
				_, _ = w.Write([]byte(`{"id":"anonymous"}`))
			default:
				_, _ = w.Write([]byte(`[]`))
			}
		}, 0, []string{"anonymous", "token is not being applied"}},
		{"login redirect", func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, "/login?from=%2F", http.StatusFound)
		}, apperr.ExitAuth, []string{"redirects to its login page", "Passwords do not work"}},
		{"other redirect", func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, "https://elsewhere.example.com/jenkins/api/json?token=s3cret", http.StatusMovedPermanently)
		}, apperr.ExitNetwork, []string{"redirects (HTTP 301) to https://elsewhere.example.com/jenkins/api/json?...", "https:// instead of http://"}},
		{"wrong root", func(w http.ResponseWriter, r *http.Request) { http.NotFound(w, r) },
			apperr.ExitNetwork, []string{"does not look like the Jenkins root", "https://host/jenkins"}},
		{"server error", func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(500) },
			apperr.ExitNetwork, []string{"HTTP 500 from /api/json"}},
		{"forbidden", func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(403) },
			apperr.ExitAuth, []string{"HTTP 403", "Ask your Jenkins admin for read access"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			hostile(t, c.handler)
			r := jk(t, "", "doctor")
			r.wantCode(t, c.code)
			r.wantOut(t, c.want...)
			if strings.Contains(r.stdout, "s3cret") {
				t.Error("query strings must be redacted")
			}
		})
	}
}

func TestDoctorNetworkProblemsAreExplained(t *testing.T) {
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	srv.TLS = &tls.Config{}
	srv.StartTLS()
	defer srv.Close()
	setupHome(t, nil)
	writeConfig(t, `{"jenkinsUrl":"`+srv.URL+`","auth":{"type":"direct","username":"u","apiToken":"t"}}`)
	r := jk(t, "", "doctor")
	r.wantCode(t, apperr.ExitNetwork)
	r.wantOut(t, "TLS certificate is not trusted", "SSL_CERT_FILE")

	writeConfig(t, `{"jenkinsUrl":"http://127.0.0.1:1","auth":{"type":"direct","username":"u","apiToken":"t"}}`)
	r = jk(t, "", "doctor", "-v")
	r.wantCode(t, apperr.ExitNetwork)
	r.wantOut(t, "connection was refused", "http://127.0.0.1:1/api/json")

	writeConfig(t, `{"jenkinsUrl":"http://no-such-host.invalid","auth":{"type":"direct","username":"u","apiToken":"t"}}`)
	r = jk(t, "", "doctor")
	r.wantCode(t, apperr.ExitNetwork)
	r.wantOut(t, "Fix:")
}

func TestDoctorChecksANamedBuildAndNoteProxies(t *testing.T) {
	newServer(t)
	t.Setenv("HTTPS_PROXY", "http://user:secret@proxy.example.com:3128")
	t.Setenv("NO_PROXY", "127.0.0.1")
	r := jk(t, "", "doctor", "pipelines/Proj/nope/1")
	r.wantCode(t, apperr.ExitNotFound)
	r.wantOut(t, "Proxy: using HTTPS_PROXY, NO_PROXY", "Build not found")
	if strings.Contains(r.stdout, "secret") {
		t.Error("proxy credentials must not be printed")
	}
}
