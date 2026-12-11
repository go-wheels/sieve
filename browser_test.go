package sieve_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"sync"
	"testing"
	"time"

	"github.com/go-wheels/sieve"
	"github.com/go-wheels/sieve/adapters/sievehttp"
)

// This test sends fixture coordinates to the test runner through its stdin.
// The application and the browser's HTTP responses never expose them.
func TestBrowserExamples(t *testing.T) {
	if os.Getenv("SIEVE_TEST_BROWSER") != "1" {
		t.Skip("set SIEVE_TEST_BROWSER=1 after npm ci and npm run build")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
	defer cancel()
	type fixtureName struct{}
	mux := http.NewServeMux()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx := context.WithValue(r.Context(), fixtureName{}, r.Header.Get("X-Test-Sample"))
		mux.ServeHTTP(w, r.WithContext(ctx))
	}))
	defer server.Close()
	cmd := exec.CommandContext(ctx, "node", "web/browser.test.mjs", server.URL)
	input, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	defer input.Close()
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	events := json.NewEncoder(input)
	var mu sync.Mutex
	service := sieve.NewBrowserTestService(func(ctx context.Context, x int) {
		mu.Lock()
		defer mu.Unlock()
		if err := events.Encode(map[string]any{"sample": ctx.Value(fixtureName{}), "x": x}); err != nil {
			t.Log(err)
		}
	}, sieve.WithChallengeTTL(90*time.Second), sieve.WithTokenTTL(10*time.Second))
	captcha := sievehttp.Mount(mux, "/api/sieve", service)
	login := func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]bool{"accepted": true})
	}
	mux.HandleFunc("POST /login", captcha.ProtectFunc("login", login))
	files := http.NewServeMux()
	files.Handle("GET /", http.FileServer(http.Dir("examples/demo/public")))
	mux.Handle("/", files)
	if err := cmd.Run(); err != nil {
		t.Fatal(err)
	}
}
