package api

import (
	"context"
	"embed"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestIsAllowedHost(t *testing.T) {
	tests := []struct {
		name       string
		hostHeader string
		configured string
		want       bool
	}{
		{"localhost with port", "localhost:2345", "localhost", true},
		{"localhost uppercase", "LOCALHOST:2345", "localhost", true},
		{"localhost trailing dot", "localhost.:2345", "localhost", true},
		{"localhost without port", "localhost", "localhost", true},
		{"ipv4 loopback", "127.0.0.1:2345", "localhost", true},
		{"ipv6 loopback", "[::1]:2345", "localhost", true},
		{"lan ip", "192.168.1.20:2345", "0.0.0.0", true},
		{"configured hostname", "devbox.internal:2345", "devbox.internal", true},
		{"rebinding domain", "evil.example.com:2345", "localhost", false},
		{"rebinding domain, wildcard bind", "evil.example.com:2345", "", false},
		{"localhost subdomain", "localhost.evil.example.com:2345", "localhost", false},
		{"empty host", "", "localhost", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := isAllowedHost(tt.hostHeader, tt.configured); got != tt.want {
				t.Errorf("isAllowedHost(%q, %q) = %v, want %v", tt.hostHeader, tt.configured, got, tt.want)
			}
		})
	}
}

func TestWebServerSecurityHeaders(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	server := NewWebServer(ctx, "test", "localhost:2345", nil, embed.FS{}, nil)

	t.Run("no CORS headers for cross-origin requests", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "http://localhost:2345/api/health", nil)
		req.Header.Set("Origin", "https://evil.example.com")
		rec := httptest.NewRecorder()
		server.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want %d", rec.Code, http.StatusOK)
		}
		if got := rec.Header().Get("Access-Control-Allow-Origin"); got != "" {
			t.Errorf("Access-Control-Allow-Origin = %q, want empty", got)
		}
	})

	t.Run("rejects foreign Host header", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "http://evil.example.com:2345/api/health", nil)
		rec := httptest.NewRecorder()
		server.ServeHTTP(rec, req)

		if rec.Code != http.StatusForbidden {
			t.Errorf("status = %d, want %d", rec.Code, http.StatusForbidden)
		}
	})
}
