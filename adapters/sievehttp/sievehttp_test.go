package sievehttp_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-wheels/sieve"
	"github.com/go-wheels/sieve/adapters/sievehttp"
)

func TestMount(t *testing.T) {
	for _, prefix := range []string{"", "/", "/api/captcha", "/api/captcha/"} {
		t.Run("prefix="+prefix, func(t *testing.T) {
			mux := http.NewServeMux()
			mux.HandleFunc("GET /", func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(204) })
			captcha := sievehttp.Mount(mux, prefix, sieve.New())
			mux.Handle("POST /login", captcha.Protect("login", http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
				t.Fatal("business handler called without a token")
			})))
			base := strings.TrimSuffix(prefix, "/")
			widgetPath := base + "/" + sieve.WidgetFilename()
			mux.HandleFunc("POST /signup", captcha.ProtectFunc("signup", func(http.ResponseWriter, *http.Request) {
				t.Fatal("business function called without a token")
			}))
			for _, tc := range []struct {
				method, path string
				status       int
			}{
				{"GET", widgetPath, 200},
				{"HEAD", widgetPath, 200},
				{"POST", base + "/key", 200},
				{"POST", base + "/challenge", 200},
				{"POST", base + "/verify", 415},
				{"GET", base + "/health", 204},
				{"POST", "/login", 403},
				{"POST", "/signup", 403},
			} {
				req := httptest.NewRequest(tc.method, tc.path, strings.NewReader(`{"action":"login"}`))
				req.Header.Set("Content-Type", "application/json")
				res := httptest.NewRecorder()
				mux.ServeHTTP(res, req)
				if res.Code != tc.status {
					t.Errorf("%s %s: got %d, want %d", tc.method, tc.path, res.Code, tc.status)
				}
				if tc.path == widgetPath && res.Header().Get("Cache-Control") != "public, max-age=31536000, immutable" {
					t.Errorf("%s %s: unexpected Cache-Control %q", tc.method, tc.path, res.Header().Get("Cache-Control"))
				}
			}
		})
	}
}
