package api

import (
	"net"
	"net/http"
	"net/url"
	"strings"
)

// protectWrites guards the endpoints that change state. Environment variables decide what code a
// service runs (PATH, LD_PRELOAD, NODE_OPTIONS), so these requests must come from this machine and
// must not be sent by another website open in the user's browser (CSRF).
//
// Clients that aren't browsers (curl, scripts) send neither Origin nor Sec-Fetch-Site.
func protectWrites(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet, http.MethodHead, http.MethodOptions:
			next.ServeHTTP(w, r)
			return
		}
		if !isLoopbackPeer(r.RemoteAddr) {
			http.Error(w, "localdev: changes are only accepted from this machine", http.StatusForbidden)
			return
		}
		if !isSameOriginRequest(r) {
			http.Error(w, "localdev: request rejected, it came from another website", http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func isLoopbackPeer(remoteAddr string) bool {
	host, _, err := net.SplitHostPort(remoteAddr)
	if err != nil {
		return false
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

func isSameOriginRequest(r *http.Request) bool {
	switch r.Header.Get("Sec-Fetch-Site") {
	case "", "same-origin", "none":
	default:
		return false
	}
	origin := r.Header.Get("Origin")
	if origin == "" {
		return true
	}
	parsed, err := url.Parse(origin)
	return err == nil && parsed.Host != "" && strings.EqualFold(parsed.Host, r.Host)
}
