package hostguard

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestGuard(t *testing.T) {
	ok := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	h := Guard("127.0.0.1", ok)

	for _, tc := range []struct {
		name   string
		method string
		host   string
		sfs    string
		origin string
		want   int
	}{
		{"loopback_get", http.MethodGet, "127.0.0.1:9000", "", "", http.StatusOK},
		{"localhost_post", http.MethodPost, "localhost:9000", "same-origin", "http://localhost:9000", http.StatusOK},
		{"ipv6_loopback", http.MethodGet, "[::1]:9000", "", "", http.StatusOK},
		{"dns_rebind_host", http.MethodGet, "rebind.attacker.tld:9000", "", "", http.StatusForbidden},
		{"cross_site_sfs", http.MethodPost, "127.0.0.1:9000", "cross-site", "", http.StatusForbidden},
		{"foreign_origin", http.MethodPost, "127.0.0.1:9000", "", "http://attacker.tld", http.StatusForbidden},
		{"foreign_ip_origin", http.MethodPost, "127.0.0.1:9000", "", "http://192.168.1.50", http.StatusForbidden},
		{"null_origin", http.MethodPost, "127.0.0.1:9000", "", "null", http.StatusForbidden},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(tc.method, "http://"+tc.host+"/api/test", nil)
			req.Host = tc.host
			if tc.sfs != "" {
				req.Header.Set("Sec-Fetch-Site", tc.sfs)
			}
			if tc.origin != "" {
				req.Header.Set("Origin", tc.origin)
			}
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			if rec.Code != tc.want {
				t.Errorf("got %d, want %d (body=%q)", rec.Code, tc.want, rec.Body.String())
			}
		})
	}
}

func TestTokenFence(t *testing.T) {
	ok := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	h := TokenFence("secret", ok)

	// Loopback POST is exempt.
	req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:9000/api/x", nil)
	req.RemoteAddr = "127.0.0.1:50000"
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("loopback POST = %d, want 200", rec.Code)
	}

	// Non-loopback GET is exempt.
	req = httptest.NewRequest(http.MethodGet, "http://192.168.1.2:9000/api/x", nil)
	req.RemoteAddr = "192.168.1.10:50000"
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("LAN GET = %d, want 200", rec.Code)
	}

	// Non-loopback POST without token is rejected.
	req = httptest.NewRequest(http.MethodPost, "http://192.168.1.2:9000/api/x", nil)
	req.RemoteAddr = "192.168.1.10:50000"
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("LAN POST without token = %d, want 401", rec.Code)
	}

	// Non-loopback POST with matching token succeeds.
	req.Header.Set("X-AppDeck-Token", "secret")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("LAN POST with token = %d, want 200", rec.Code)
	}
}
