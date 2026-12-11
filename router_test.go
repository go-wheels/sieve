package sieve

import (
	"crypto/sha256"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"testing"
)

func TestWidgetAsset(t *testing.T) {
	service := New()
	filename := WidgetFilename()
	asset, err := os.Stat(filepath.Join("assets", filename))
	if err != nil {
		t.Fatal(err)
	}
	for _, method := range []string{"GET", "HEAD"} {
		res := httptest.NewRecorder()
		service.ServeHTTP(res, httptest.NewRequest(method, "/"+filename, nil))
		if res.Code != 200 || res.Header().Get("Content-Type") != "text/javascript; charset=utf-8" ||
			res.Header().Get("Cache-Control") != "public, max-age=31536000, immutable" {
			t.Fatalf("%s %s: HTTP %d, headers %v", method, filename, res.Code, res.Header())
		}
		if method == "GET" {
			hash := sha256.Sum256(res.Body.Bytes())
			if want := fmt.Sprintf("widget.%x.js", hash[:16]); filename != want || res.Body.Len() == 0 {
				t.Fatalf("got filename %q for %d bytes, want %q", filename, res.Body.Len(), want)
			}
		} else if res.Body.Len() != 0 {
			t.Fatal("HEAD returned a response body")
		}
		if got := res.Header().Get("Content-Length"); got != strconv.FormatInt(asset.Size(), 10) {
			t.Errorf("%s Content-Length = %q, want %d", method, got, asset.Size())
		}
	}
}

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
		{"GET", prefix + "/" + WidgetFilename(), 200},
		{"GET", prefix + "/widget.js", 404},
		{"GET", prefix + "/widget.00000000000000000000000000000000.js", 404},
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
		if tc.status == 404 && res.Header().Get("Cache-Control") == "public, max-age=31536000, immutable" {
			t.Errorf("%s %s: 404 has immutable cache policy", tc.method, tc.path)
		}
	}
}
