package api

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

const (
	localPeer  = "127.0.0.1:50123"
	remotePeer = "192.168.1.20:50123"
)

// throughProtectWrites sends req through protectWrites and reports whether the handler behind it
// was reached.
func throughProtectWrites(req *http.Request) (reached bool, response *httptest.ResponseRecorder) {
	next := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		reached = true
		w.WriteHeader(http.StatusOK)
	})
	response = httptest.NewRecorder()
	protectWrites(next).ServeHTTP(response, req)
	return reached, response
}

func assertRefused(t *testing.T, req *http.Request) {
	t.Helper()
	reached, response := throughProtectWrites(req)
	if reached {
		t.Error("the request reached the handler")
	}
	if response.Code != http.StatusForbidden {
		t.Errorf("status = %d, want %d", response.Code, http.StatusForbidden)
	}
}

func assertAccepted(t *testing.T, req *http.Request) {
	t.Helper()
	reached, response := throughProtectWrites(req)
	if !reached {
		t.Errorf("the request was refused: %d %s", response.Code, response.Body)
	}
}

func writeRequest(method, host, peer string, headers map[string]string) *http.Request {
	req := httptest.NewRequest(method, "http://"+host+"/api/project/save", nil)
	req.RemoteAddr = peer
	for name, value := range headers {
		req.Header.Set(name, value)
	}
	return req
}

func TestProtectWritesLeavesReadsAlone(t *testing.T) {
	hostile := map[string]string{"Origin": "https://evil.example", "Sec-Fetch-Site": "cross-site"}
	for _, method := range []string{http.MethodGet, http.MethodHead, http.MethodOptions} {
		t.Run(method, func(t *testing.T) {
			assertAccepted(t, writeRequest(method, "localhost:2345", remotePeer, hostile))
		})
	}
}

func TestProtectWritesCoversEveryOtherMethod(t *testing.T) {
	methods := []string{http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete, http.MethodTrace, "CUSTOM"}
	for _, method := range methods {
		t.Run(method, func(t *testing.T) {
			assertAccepted(t, writeRequest(method, "localhost:2345", localPeer, nil))
			assertRefused(t, writeRequest(method, "localhost:2345", remotePeer, nil))
			assertRefused(t, writeRequest(method, "localhost:2345", localPeer, map[string]string{"Origin": "https://evil.example"}))
		})
	}
}

func TestProtectWritesAcceptsOnlyThisMachine(t *testing.T) {
	accepted := map[string]string{
		"IPv4 loopback":        "127.0.0.1:1",
		"rest of 127.0.0.0/8":  "127.1.2.3:1",
		"IPv6 loopback":        "[::1]:1",
		"IPv4-mapped loopback": "[::ffff:127.0.0.1]:1",
	}
	for name, peer := range accepted {
		t.Run(name, func(t *testing.T) {
			assertAccepted(t, writeRequest(http.MethodPost, "localhost:2345", peer, nil))
		})
	}

	refused := map[string]string{
		"private IPv4":        "192.168.1.20:1",
		"another network":     "10.0.0.1:1",
		"public IPv6":         "[2001:db8::1]:1",
		"IPv4-mapped private": "[::ffff:192.168.1.20]:1",
		"unspecified address": "0.0.0.0:1",
		"a name, not an IP":   "localhost:1",
		"no port":             "127.0.0.1",
		"empty":               "",
	}
	for name, peer := range refused {
		t.Run(name, func(t *testing.T) {
			assertRefused(t, writeRequest(http.MethodPost, "localhost:2345", peer, nil))
		})
	}
}

func TestProtectWritesAcceptsOnlyItsOwnOrigin(t *testing.T) {
	cases := []struct {
		name    string
		host    string // default localhost:2345
		headers map[string]string
		want    bool
	}{
		{name: "not a browser", want: true},
		{name: "same origin", headers: map[string]string{"Origin": "http://localhost:2345"}, want: true},
		{name: "host in another case", headers: map[string]string{"Origin": "http://LOCALHOST:2345"}, want: true},
		{name: "the UI, all headers", headers: map[string]string{"Origin": "http://localhost:2345", "Sec-Fetch-Site": "same-origin"}, want: true},
		{name: "typed by the user", headers: map[string]string{"Sec-Fetch-Site": "none"}, want: true},
		{name: "served on an IP", host: "127.0.0.1:2345", headers: map[string]string{"Origin": "http://127.0.0.1:2345"}, want: true},
		{name: "served on IPv6", host: "[::1]:2345", headers: map[string]string{"Origin": "http://[::1]:2345"}, want: true},
		{name: "through the Vite proxy", host: "localhost:5199", headers: map[string]string{"Origin": "http://localhost:5199"}, want: true},

		{name: "another website", headers: map[string]string{"Origin": "https://evil.example"}},
		{name: "another port", headers: map[string]string{"Origin": "http://localhost:3000"}},
		{name: "no port", headers: map[string]string{"Origin": "http://localhost"}},
		{name: "same machine, another name", headers: map[string]string{"Origin": "http://127.0.0.1:2345"}},
		{name: "lookalike domain", headers: map[string]string{"Origin": "http://localhost.evil.example:2345"}},
		{name: "host hidden as a user name", headers: map[string]string{"Origin": "http://localhost:2345@evil.example"}},
		{name: "sandboxed page", headers: map[string]string{"Origin": "null"}},
		{name: "local file", headers: map[string]string{"Origin": "file://"}},
		{name: "malformed origin", headers: map[string]string{"Origin": "http://[bad"}},

		{name: "cross-site fetch", headers: map[string]string{"Sec-Fetch-Site": "cross-site"}},
		{name: "same-site fetch", headers: map[string]string{"Sec-Fetch-Site": "same-site"}},
		{name: "unknown fetch site", headers: map[string]string{"Sec-Fetch-Site": "elsewhere"}},
		{name: "good fetch site, bad origin", headers: map[string]string{"Origin": "https://evil.example", "Sec-Fetch-Site": "same-origin"}},
		{name: "good origin, bad fetch site", headers: map[string]string{"Origin": "http://localhost:2345", "Sec-Fetch-Site": "cross-site"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			host := c.host
			if host == "" {
				host = "localhost:2345"
			}
			req := writeRequest(http.MethodPost, host, localPeer, c.headers)
			if c.want {
				assertAccepted(t, req)
			} else {
				assertRefused(t, req)
			}
		})
	}
}

// Every endpoint that changes state must sit behind protectWrites, not only the ones tested above.
func TestEveryWriteRouteIsProtected(t *testing.T) {
	routes := []struct{ method, path string }{
		{http.MethodPut, "/api/project/env"},
		{http.MethodPut, "/api/project/services/api/env"},
		{http.MethodPost, "/api/project/env/discard"},
		{http.MethodPost, "/api/project/save"},
		{http.MethodPost, "/api/project/restart"},
		{http.MethodPost, "/api/project/services/api/restart"},
	}
	server := environmentServer(t, fakeCurator{})

	for _, route := range routes {
		t.Run(route.method+" "+route.path, func(t *testing.T) {
			fromAnotherMachine := localRequest(route.method, route.path, `{"environment": {}}`)
			fromAnotherMachine.RemoteAddr = remotePeer
			fromAnotherSite := localRequest(route.method, route.path, `{"environment": {}}`)
			fromAnotherSite.Header.Set("Origin", "https://evil.example")

			for _, req := range []*http.Request{fromAnotherMachine, fromAnotherSite} {
				response := httptest.NewRecorder()
				server.ServeHTTP(response, req)
				if response.Code != http.StatusForbidden {
					t.Errorf("status = %d, want %d: %s", response.Code, http.StatusForbidden, response.Body)
				}
			}
		})
	}
}

// With DNS rebinding the attacker's page and its requests share one host name, so the origin
// matches. The Host check in front of protectWrites has to stop it.
func TestDNSRebindingCannotWrite(t *testing.T) {
	server := environmentServer(t, fakeCurator{})
	req := localRequest(http.MethodPost, "/api/project/save", "")
	req.Host = "evil.example:2345"
	req.Header.Set("Origin", "http://evil.example:2345")
	req.Header.Set("Sec-Fetch-Site", "same-origin")

	response := httptest.NewRecorder()
	server.ServeHTTP(response, req)
	if response.Code != http.StatusForbidden {
		t.Errorf("status = %d, want %d", response.Code, http.StatusForbidden)
	}
	if !strings.Contains(response.Body.String(), "Host") {
		t.Errorf("refused by something other than the Host check: %s", response.Body)
	}
}
