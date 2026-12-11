package sieve

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestHTTPMount(t *testing.T) {
	const prefix = "/nested/captcha"
	var captcha http.Handler = New()
	mux := http.NewServeMux()
	mux.Handle(prefix+"/", http.StripPrefix(prefix, captcha))
	app := http.NewServeMux()
	app.HandleFunc("GET /nested/captcha-status", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})
	mux.Handle("/", app)

	for _, tc := range []struct {
		method, path string
		status       int
	}{
		{"GET", prefix + "/widget.js", 200},
		{"POST", prefix + "/key", 200},
		{"GET", prefix + "/key", 405},
		{"POST", prefix + "/missing", 404},
		{"POST", prefix + "-other/key", 404},
		{"GET", prefix + "-status", 204},
	} {
		res := httptest.NewRecorder()
		mux.ServeHTTP(res, httptest.NewRequest(tc.method, tc.path, nil))
		if res.Code != tc.status {
			t.Errorf("%s %s: HTTP %d, want %d", tc.method, tc.path, res.Code, tc.status)
		}
	}
}
