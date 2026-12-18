package cli

import (
	"context"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"runtime"
	"strings"

	"github.com/spf13/cobra"

	"github.com/aaronshaf/jk/internal/apperr"
	"github.com/aaronshaf/jk/internal/config"
	"github.com/aaronshaf/jk/internal/jenkins"
	"github.com/aaronshaf/jk/internal/output"
)

const (
	statusOK   = "ok"
	statusWarn = "warn"
	statusFail = "fail"
)

var doctorNewClient = jenkins.NewClient

// check is one line of the doctor report.
type check struct {
	Name   string `json:"name"`
	Status string `json:"status"`
	Detail string `json:"detail,omitempty"`
	Fix    string `json:"fix,omitempty"`
	kind   apperr.Kind
}

type doctorReport struct {
	OK     bool    `json:"ok"`
	Checks []check `json:"checks"`
}

func (r *doctorReport) add(c check) { r.Checks = append(r.Checks, c) }

func (r *doctorReport) failed() []check {
	var out []check
	for _, c := range r.Checks {
		if c.Status == statusFail {
			out = append(out, c)
		}
	}
	return out
}

func newDoctorCmd(env *Env) *cobra.Command {
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "doctor [build]",
		Short: "Check configuration, connectivity and credentials",
		Args:  cobra.MaximumNArgs(1),
		ValidArgsFunction: func(*cobra.Command, []string, string) ([]string, cobra.ShellCompDirective) {
			return nil, cobra.ShellCompDirectiveNoFileComp
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			verbose, _ := cmd.Flags().GetBool("verbose")
			locator := ""
			if len(args) > 0 {
				locator = args[0]
			}
			rep := env.runDoctor(cmd.Context(), locator, verbose)
			rep.OK = len(rep.failed()) == 0
			if asJSON {
				env.println(output.JSON(rep))
			} else {
				env.printDoctor(rep)
			}
			if failed := rep.failed(); len(failed) > 0 {
				return apperr.New(failed[0].kind, "%d check(s) failed", len(failed))
			}
			return nil
		},
	}
	cmd.Flags().BoolVar(&asJSON, "json", false, "Output the checks as JSON")
	return cmd
}

func (e *Env) runDoctor(ctx context.Context, locator string, verbose bool) *doctorReport {
	rep := &doctorReport{}
	path := config.Path(nil)

	info, err := os.Stat(path)
	if err != nil {
		rep.add(check{Name: "Config file", Status: statusFail, kind: apperr.KindConfig,
			Detail: path + " does not exist", Fix: "Run: jk setup"})
		return rep
	}
	rep.add(check{Name: "Config file", Status: statusOK, Detail: path})
	if runtime.GOOS != "windows" && info.Mode().Perm()&0o077 != 0 {
		rep.add(check{Name: "Config permissions", Status: statusWarn,
			Detail: fmt.Sprintf("mode %04o lets other users read your API token", info.Mode().Perm()),
			Fix:    "Run: chmod 600 " + path})
	}

	cfg, err := config.Read(nil)
	if err != nil {
		rep.add(check{Name: "Config contents", Status: statusFail, kind: apperr.KindConfig, Detail: err.Error(), Fix: "Fix the file, or run: jk setup"})
		return rep
	}

	if cfg.Auth.Type == "env" {
		var missing []string
		for _, v := range []string{"JENKINS_USERNAME", "JENKINS_API_TOKEN"} {
			if os.Getenv(v) == "" {
				missing = append(missing, v)
			}
		}
		if len(missing) > 0 {
			rep.add(check{Name: "Credentials", Status: statusFail, kind: apperr.KindConfig,
				Detail: "environment variables not set: " + strings.Join(missing, ", "),
				Fix:    "Export them in your shell profile, or run: jk setup"})
			return rep
		}
		rep.add(check{Name: "Credentials", Status: statusOK, Detail: "from JENKINS_USERNAME and JENKINS_API_TOKEN"})
	} else {
		rep.add(check{Name: "Credentials", Status: statusOK, Detail: "user " + cfg.Auth.Username + " (API token stored in the config file)"})
	}

	base, err := cfg.JenkinsURL()
	if err != nil {
		rep.add(check{Name: "Jenkins URL", Status: statusFail, kind: apperr.KindConfig, Detail: err.Error(), Fix: "Run: jk setup, or export JENKINS_URL"})
		return rep
	}
	rep.add(check{Name: "Jenkins URL", Status: statusOK, Detail: base})
	if names := proxyVars(); len(names) > 0 {
		rep.add(check{Name: "Proxy", Status: statusOK, Detail: "using " + strings.Join(names, ", ")})
	}

	client, err := doctorNewClient(cfg, "jk/"+e.Version)
	if err != nil {
		rep.add(check{Name: "Client", Status: statusFail, kind: apperr.KindConfig, Detail: err.Error()})
		return rep
	}

	if !e.checkReachable(ctx, rep, client, verbose) {
		return rep
	}
	e.checkIdentity(ctx, rep, client)
	e.checkBlueOcean(ctx, rep, client)
	if locator != "" {
		e.checkBuild(ctx, rep, client, locator)
	}
	return rep
}

func proxyVars() []string {
	var names []string
	for _, v := range []string{"HTTPS_PROXY", "HTTP_PROXY", "ALL_PROXY", "NO_PROXY"} {
		if os.Getenv(v) != "" || os.Getenv(strings.ToLower(v)) != "" {
			names = append(names, v)
		}
	}
	return names
}

// checkReachable reports whether the server answers. It returns false when
// nothing after it can work.
func (e *Env) checkReachable(ctx context.Context, rep *doctorReport, c *jenkins.Client, verbose bool) bool {
	const name = "Jenkins reachable"
	res, err := c.Probe(ctx, "/api/json?tree=mode")
	if err != nil {
		detail, fix := explainNetworkError(err)
		if verbose {
			detail += " (" + c.BaseURL() + "/api/json)"
		}
		rep.add(check{Name: name, Status: statusFail, kind: apperr.KindNetwork, Detail: detail, Fix: fix})
		return false
	}
	switch {
	case res.Status == http.StatusOK:
		detail := "HTTP 200"
		if v := res.Header.Get("X-Jenkins"); v != "" {
			detail = "Jenkins " + v
		}
		rep.add(check{Name: name, Status: statusOK, Detail: detail})
		return true
	case res.Status == http.StatusUnauthorized || res.Status == http.StatusForbidden:
		rep.add(check{Name: name, Status: statusOK, Detail: fmt.Sprintf("HTTP %d (the server is up; credentials are checked next)", res.Status)})
		return true
	case res.Status >= 300 && res.Status < 400:
		if strings.Contains(res.Location, "/login") || strings.Contains(res.Location, "/signin") {
			rep.add(check{Name: name, Status: statusFail, kind: apperr.KindAuth, Detail: "the server redirects to its login page",
				Fix: "Check the username and API token (jk setup). Passwords do not work; use an API token."})
			return false
		}
		rep.add(check{Name: name, Status: statusFail, kind: apperr.KindNetwork,
			Detail: fmt.Sprintf("the server redirects (HTTP %d) to %s", res.Status, redactURL(res.Location)),
			Fix:    "Set jenkinsUrl to the final address, for example https:// instead of http://"})
		return false
	case res.Status == http.StatusNotFound:
		rep.add(check{Name: name, Status: statusFail, kind: apperr.KindNetwork, Detail: "HTTP 404 for /api/json: this does not look like the Jenkins root",
			Fix: "Check the URL. Jenkins is often served under a path such as https://host/jenkins"})
		return false
	}
	rep.add(check{Name: name, Status: statusFail, kind: apperr.KindNetwork, Detail: fmt.Sprintf("HTTP %d from /api/json", res.Status),
		Fix: "Try again in a moment; if it persists, ask your Jenkins admin"})
	return false
}

func redactURL(raw string) string {
	if i := strings.Index(raw, "?"); i >= 0 {
		return raw[:i] + "?..."
	}
	return raw
}

// checkIdentity confirms the API token is accepted and says whose it is.
func (e *Env) checkIdentity(ctx context.Context, rep *doctorReport, c *jenkins.Client) {
	const name = "Credentials accepted"
	data, err := c.GetJSON(ctx, "/me/api/json?tree=id,fullName")
	if err != nil {
		kind := apperr.KindNetwork
		if ae, ok := apperr.As(err); ok {
			kind = ae.Kind
		}
		fix := "Check the URL and your network"
		if kind == apperr.KindAuth {
			fix = "Create a new API token in Jenkins (your name, top right, then Configure, then API Token) and run: jk setup"
		}
		rep.add(check{Name: name, Status: statusFail, kind: kind, Detail: err.Error(), Fix: fix})
		return
	}
	var me struct {
		ID       string `json:"id"`
		FullName string `json:"fullName"`
	}
	if err := json.Unmarshal(data, &me); err != nil || me.ID == "" {
		rep.add(check{Name: name, Status: statusWarn, Detail: "the server accepted the request but did not say who you are"})
		return
	}
	if me.ID == "anonymous" {
		rep.add(check{Name: name, Status: statusWarn, Detail: "Jenkins treats these requests as anonymous, so the token is not being applied",
			Fix: "Check the username and API token (jk setup)"})
		return
	}
	who := me.ID
	if me.FullName != "" && me.FullName != me.ID {
		who = fmt.Sprintf("%s (%s)", me.FullName, me.ID)
	}
	rep.add(check{Name: name, Status: statusOK, Detail: "signed in as " + output.CleanLine(who)})
}

func (e *Env) checkBlueOcean(ctx context.Context, rep *doctorReport, c *jenkins.Client) {
	const name = "Blue Ocean API"
	res, err := c.Probe(ctx, "/blue/rest/organizations/jenkins/")
	if err != nil {
		detail, fix := explainNetworkError(err)
		rep.add(check{Name: name, Status: statusFail, kind: apperr.KindNetwork, Detail: detail, Fix: fix})
		return
	}
	switch res.Status {
	case http.StatusOK:
		rep.add(check{Name: name, Status: statusOK, Detail: "available"})
	case http.StatusNotFound:
		rep.add(check{Name: name, Status: statusFail, kind: apperr.KindNotFound,
			Detail: "the Blue Ocean REST API is not installed on this Jenkins",
			Fix:    "build, builds, failures, console and watch need the Blue Ocean plugin. Ask your Jenkins admin to install it; stop and retrigger work without it."})
	case http.StatusUnauthorized, http.StatusForbidden:
		rep.add(check{Name: name, Status: statusFail, kind: apperr.KindAuth,
			Detail: fmt.Sprintf("HTTP %d: your account cannot read Jenkins builds", res.Status),
			Fix:    "Ask your Jenkins admin for read access"})
	default:
		rep.add(check{Name: name, Status: statusWarn, Detail: fmt.Sprintf("HTTP %d", res.Status)})
	}
}

func (e *Env) checkBuild(ctx context.Context, rep *doctorReport, c *jenkins.Client, locator string) {
	name := "Build " + output.CleanLine(locator)
	ops := &jenkins.Operations{Client: c}
	nodes, err := ops.BuildNodes(ctx, locator)
	if err != nil {
		kind := apperr.KindInternal
		if ae, ok := apperr.As(err); ok {
			kind = ae.Kind
		}
		rep.add(check{Name: name, Status: statusFail, kind: kind, Detail: err.Error()})
		return
	}
	rep.add(check{Name: name, Status: statusOK, Detail: fmt.Sprintf("readable, %d nodes", len(nodes))})
}

// explainNetworkError turns a transport error into plain words and a fix.
func explainNetworkError(err error) (detail, fix string) {
	var cert x509.CertificateInvalidError
	var unknown x509.UnknownAuthorityError
	var host x509.HostnameError
	var dns *net.DNSError
	switch {
	case errors.As(err, &unknown), errors.As(err, &cert), errors.As(err, &host):
		return "the TLS certificate is not trusted",
			"If your company uses a private CA, add it to your system trust store or point SSL_CERT_FILE at the CA bundle (Linux). macOS uses the keychain."
	case errors.As(err, &dns):
		return "the host name does not resolve",
			"Check the host in jenkinsUrl for typos, and that you are on the right network or VPN"
	case errors.Is(err, context.DeadlineExceeded), isTimeout(err):
		return "the connection timed out", "Check your VPN or proxy settings (HTTPS_PROXY)"
	case errors.Is(err, context.Canceled):
		return "interrupted", ""
	}
	msg := err.Error()
	if ae, ok := apperr.As(err); ok && ae.Err != nil {
		msg = ae.Err.Error()
	}
	if strings.Contains(msg, "connection refused") {
		return "the connection was refused", "Check the host and port in jenkinsUrl, and that Jenkins is running"
	}
	return msg, "Check the URL, your network and any proxy"
}

func isTimeout(err error) bool {
	var ne net.Error
	return errors.As(err, &ne) && ne.Timeout()
}

func (e *Env) printDoctor(rep *doctorReport) {
	s := e.outStyle()
	e.println(s.Bold("jk doctor") + "\n")
	pass, warn, fail := 0, 0, 0
	for _, c := range rep.Checks {
		var icon string
		switch c.Status {
		case statusOK:
			icon, pass = s.Green(output.IconSuccess), pass+1
		case statusWarn:
			icon, warn = s.Yellow(output.IconWarning), warn+1
		default:
			icon, fail = s.Red(output.IconFailure), fail+1
		}
		line := fmt.Sprintf("%s %s", icon, c.Name)
		if c.Detail != "" {
			line += s.Gray(": " + output.CleanLine(c.Detail))
		}
		e.println(line)
		if c.Fix != "" && c.Status != statusOK {
			e.println("    " + s.Cyan("Fix: ") + output.CleanLine(c.Fix))
		}
	}
	e.println("")
	e.println(fmt.Sprintf("%d passed, %d warning(s), %d failed", pass, warn, fail))
}
