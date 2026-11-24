package api

import (
	"context"
	"embed"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/localdev-build/localdev/internal/config"
	"github.com/localdev-build/localdev/internal/project"
)

func environmentServer(t *testing.T, curator fakeCurator) *WebServer {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	return NewWebServer(ctx, "test", "localhost:2345", nil, embed.FS{}, curator)
}

func localRequest(method, path, body string) *http.Request {
	req := httptest.NewRequest(method, "http://localhost:2345"+path, strings.NewReader(body))
	req.RemoteAddr = "127.0.0.1:50123"
	return req
}

func TestDecodeEnvironmentRequest(t *testing.T) {
	env, err := decodeEnvironmentRequest(strings.NewReader(`{"environment": {"A": "1", "B": ""}}`))
	if err != nil {
		t.Fatal(err)
	}
	if len(env) != 2 || env["A"] != "1" || env["B"] != "" {
		t.Errorf("env = %v", env)
	}

	for name, body := range map[string]string{
		"duplicate":    `{"environment": {"A": "1", "A": "2"}}`,
		"number value": `{"environment": {"A": 1}}`,
		"null value":   `{"environment": {"A": null}}`,
		"nested value": `{"environment": {"A": {"B": "c"}}}`,
		"missing":      `{}`,
		"unknown":      `{"env": {"A": "1"}}`,
		"array":        `["A"]`,
		"not JSON":     `A=1`,
		"trailing":     `{"environment": {}} {}`,
		"empty":        ``,
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := decodeEnvironmentRequest(strings.NewReader(body)); err == nil {
				t.Errorf("%s was accepted", body)
			}
		})
	}
}

func TestEnvironmentEndpointsReportErrors(t *testing.T) {
	cases := []struct {
		err  error
		want int
	}{
		{nil, http.StatusOK},
		{fmt.Errorf("%w %q", project.ErrUnknownService, "nope"), http.StatusNotFound},
		{config.ErrInvalidEnvironment, http.StatusBadRequest},
		{config.ErrProjectfileChanged, http.StatusConflict},
		{project.ErrServiceRestarting, http.StatusConflict},
		{config.ErrEnvironmentNotEditable, http.StatusUnprocessableEntity},
		{project.ErrShuttingDown, http.StatusServiceUnavailable},
		{errors.New("disk full"), http.StatusInternalServerError},
	}
	requests := []struct{ method, path, body string }{
		{http.MethodPut, "/api/project/env", `{"environment": {}}`},
		{http.MethodPut, "/api/project/services/api/env", `{"environment": {}}`},
		{http.MethodPost, "/api/project/save", ""},
		{http.MethodPost, "/api/project/env/discard", ""},
		{http.MethodPost, "/api/project/restart", ""},
		{http.MethodPost, "/api/project/services/api/restart", ""},
	}
	for _, c := range cases {
		server := environmentServer(t, fakeCurator{environmentErr: c.err})
		for _, r := range requests {
			rec := httptest.NewRecorder()
			server.ServeHTTP(rec, localRequest(r.method, r.path, r.body))
			if rec.Code != c.want {
				t.Errorf("%s %s with error %v: status = %d, want %d: %s", r.method, r.path, c.err, rec.Code, c.want, rec.Body)
			}
		}
	}
}

func TestWritesAreRefusedFromOtherOriginsAndMachines(t *testing.T) {
	cases := []struct {
		name       string
		remoteAddr string
		headers    map[string]string
		want       int
	}{
		{name: "curl on this machine", remoteAddr: "127.0.0.1:1", want: http.StatusOK},
		{name: "IPv6 loopback", remoteAddr: "[::1]:1", want: http.StatusOK},
		{name: "the UI", remoteAddr: "127.0.0.1:1", headers: map[string]string{"Origin": "http://localhost:2345", "Sec-Fetch-Site": "same-origin"}, want: http.StatusOK},
		{name: "another machine", remoteAddr: "192.168.1.20:1", want: http.StatusForbidden},
		{name: "another website", remoteAddr: "127.0.0.1:1", headers: map[string]string{"Origin": "https://evil.example"}, want: http.StatusForbidden},
		{name: "another port", remoteAddr: "127.0.0.1:1", headers: map[string]string{"Origin": "http://localhost:3000"}, want: http.StatusForbidden},
		{name: "opaque origin", remoteAddr: "127.0.0.1:1", headers: map[string]string{"Origin": "null"}, want: http.StatusForbidden},
		{name: "cross-site fetch", remoteAddr: "127.0.0.1:1", headers: map[string]string{"Sec-Fetch-Site": "cross-site"}, want: http.StatusForbidden},
		{name: "same-site fetch", remoteAddr: "127.0.0.1:1", headers: map[string]string{"Sec-Fetch-Site": "same-site"}, want: http.StatusForbidden},
	}
	server := environmentServer(t, fakeCurator{})
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			req := localRequest(http.MethodPost, "/api/project/save", "")
			req.RemoteAddr = c.remoteAddr
			for name, value := range c.headers {
				req.Header.Set(name, value)
			}
			rec := httptest.NewRecorder()
			server.ServeHTTP(rec, req)
			if rec.Code != c.want {
				t.Errorf("status = %d, want %d: %s", rec.Code, c.want, rec.Body)
			}
		})
	}
}

func TestReadsAreNotRestrictedToThisMachine(t *testing.T) {
	server := environmentServer(t, fakeCurator{})
	req := localRequest(http.MethodGet, "/api/project/status", "")
	req.RemoteAddr = "192.168.1.20:1"
	rec := httptest.NewRecorder()
	server.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Errorf("status = %d, want %d", rec.Code, http.StatusOK)
	}
}
