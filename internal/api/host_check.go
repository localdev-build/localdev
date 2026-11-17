package api

import (
	"net"
	"net/http"
	"strings"
)

// allowedHosts rejects requests whose Host header names a host other than the one localdev
// serves on. Without it, a malicious website can use DNS rebinding (pointing its own domain at
// 127.0.0.1) to make the browser treat the localdev API as same-origin and read its responses.
//
// Accepted hosts are "localhost", any IP literal (rebinding needs a domain name, so IPs are safe),
// and the host part of serverAddress.
func allowedHosts(serverAddress string, next http.Handler) http.Handler {
	configured := ""
	if host, _, err := net.SplitHostPort(serverAddress); err == nil {
		configured = normalizeHost(host)
	}

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !isAllowedHost(r.Host, configured) {
			http.Error(w, "localdev: request rejected, unexpected Host header", http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func isAllowedHost(hostHeader, configured string) bool {
	host := hostHeader
	if h, _, err := net.SplitHostPort(hostHeader); err == nil {
		host = h
	}
	host = normalizeHost(host)

	switch {
	case host == "":
		return false
	case host == "localhost":
		return true
	case net.ParseIP(host) != nil:
		return true
	default:
		return configured != "" && host == configured
	}
}

func normalizeHost(host string) string {
	host = strings.TrimPrefix(host, "[")
	host = strings.TrimSuffix(host, "]")
	host = strings.TrimSuffix(host, ".")
	return strings.ToLower(host)
}
