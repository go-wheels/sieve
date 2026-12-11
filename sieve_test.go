package sieve

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/redis/go-redis/v9"
)

func postJSON(e http.Handler, path string, body any, token string) *httptest.ResponseRecorder {
	data, err := json.Marshal(body)
	if err != nil {
		panic(err)
	}
	req := httptest.NewRequest("POST", path, bytes.NewReader(data))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set(tokenHeader, token)
	res := httptest.NewRecorder()
	e.ServeHTTP(res, req)
	return res
}

type challengeObserver struct {
	store
	onIssue func(context.Context, string, storedChallenge)
}

// NewBrowserTestService reports fixtures to the external browser test only.
func NewBrowserTestService(onIssue func(context.Context, int), options ...Option) *Service {
	s := New(options...)
	s.store = challengeObserver{s.store, func(ctx context.Context, _ string, challenge storedChallenge) {
		onIssue(ctx, challenge.TargetX)
	}}
	return s
}

func (s challengeObserver) put(ctx context.Context, k, v string, ttl time.Duration) error {
	if err := s.store.put(ctx, k, v, ttl); err != nil {
		return err
	}
	if id, ok := strings.CutPrefix(k, "challenge:"); ok {
		var challenge storedChallenge
		if err := json.Unmarshal([]byte(v), &challenge); err != nil {
			return err
		}
		s.onIssue(ctx, id, challenge)
	}
	return nil
}

func TestChallengeAndTokenLifecycle(t *testing.T) {
	policy := []Option{WithChallengeTTL(3 * time.Minute), WithTokenTTL(45 * time.Second)}
	t.Run("memory", func(t *testing.T) { s := New(policy...); testChallengeAndTokenLifecycle(t, s, s) })
	t.Run("redis", func(t *testing.T) {
		addr := os.Getenv("SIEVE_TEST_REDIS_ADDR")
		if addr == "" {
			t.Skip("set SIEVE_TEST_REDIS_ADDR to run real Redis integration")
		}
		ns := "sieve-test:" + rand.Text()
		replica := func() *Service {
			client := redis.NewClient(&redis.Options{Addr: addr})
			t.Cleanup(func() { client.Close() })
			if err := client.Ping(t.Context()).Err(); err != nil {
				t.Fatal(err)
			}
			return New(append([]Option{WithRedis(client, ns)}, policy...)...)
		}
		testChallengeAndTokenLifecycle(t, replica(), replica())
	})
}

func testChallengeAndTokenLifecycle(t *testing.T, issuer, verifier *Service) {
	var latestChallenge storedChallenge
	issuer.store = challengeObserver{issuer.store, func(_ context.Context, _ string, challenge storedChallenge) { latestChallenge = challenge }}
	const prefix = "/nested/cap"
	issueAPI, verifyAPI := http.NewServeMux(), http.NewServeMux()
	issueAPI.Handle(prefix+"/", http.StripPrefix(prefix, issuer))
	verifyAPI.Handle(prefix+"/", http.StripPrefix(prefix, verifier))
	var calls atomic.Int32
	protected := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.WriteHeader(204)
	})
	issueAPI.Handle("POST /submit", issuer.RequireEncryptedToken("login")(protected))
	issueAPI.Handle("POST /other", issuer.RequireEncryptedToken("other")(protected))
	send := func(path, operation string, body any, token string) *httptest.ResponseRecorder {
		header := sealTestPayload(t, verifyAPI, prefix, map[string]string{"action": operation, "token": token})
		return postJSON(issueAPI, path, body, header)
	}
	issueChallenge := func() (string, int) {
		t.Helper()
		r := postJSON(issueAPI, prefix+"/challenge", map[string]string{"action": "login"}, "")
		var p puzzle
		if r.Code != 200 || json.Unmarshal(r.Body.Bytes(), &p) != nil || p.ID == "" || !strings.HasPrefix(p.Piece, "data:image/png;base64,") || strings.Contains(r.Body.String(), "target") {
			t.Fatalf("challenge HTTP %d, image or fields invalid", r.Code)
		}
		if latestChallenge.TTL != issuer.challengeTTL || r.Header().Get(expiresInHeader) != strconv.FormatInt(latestChallenge.TTL.Milliseconds(), 10) {
			t.Fatal("issued lifetime mismatch", latestChallenge.TTL, r.Header().Get(expiresInHeader))
		}
		return p.ID, latestChallenge.TargetX
	}
	verify := func(a challengeAnswer) *httptest.ResponseRecorder {
		return submitEncryptedProof(t, issueAPI, verifyAPI, prefix, a)
	}
	id, target := issueChallenge()
	trace := sampleTrace(target)
	time.Sleep(350 * time.Millisecond)
	a := challengeAnswer{id, float64(target), trace}
	const workers = 10
	assertSingleWinner := func(call func() int, success, deny int) {
		t.Helper()
		codes := make(chan int, workers)
		start := make(chan struct{})
		var wg sync.WaitGroup
		for range workers {
			wg.Add(1)
			go func() { defer wg.Done(); <-start; codes <- call() }()
		}
		close(start)
		wg.Wait()
		close(codes)
		winners := 0
		for code := range codes {
			if code == success {
				winners++
			} else if code != deny {
				t.Fatalf("unexpected HTTP %d", code)
			}
		}
		if winners != 1 {
			t.Fatalf("got %d successful concurrent requests", winners)
		}
	}
	var token string
	assertSingleWinner(func() int {
		r := verify(a)
		if r.Code == 200 {
			if got := r.Header().Get(expiresInHeader); got != strconv.FormatInt(verifier.tokenTTL.Milliseconds(), 10) {
				t.Errorf("unexpected token lifetime %q", got)
			}
			var result map[string]string
			if err := json.Unmarshal(r.Body.Bytes(), &result); err != nil {
				t.Error(err)
			}
			token = result["token"]
		}
		return r.Code
	}, 200, 422)
	if r := send("/other", "other", nil, token); r.Code != 403 {
		t.Fatal("wrong action", r.Code)
	}
	assertSingleWinner(func() int { return send("/submit", "login", nil, token).Code }, 204, 403)
	if calls.Load() != 1 {
		t.Fatal("protected handler call count", calls.Load())
	}

	for _, tc := range []string{"wrong position", "too many samples", "expired challenge", "expired token"} {
		t.Run(tc, func(t *testing.T) {
			id, target := issueChallenge()
			a := challengeAnswer{id, float64(target), sampleTrace(target)}
			switch tc {
			case "wrong position":
				a.X += 12
			case "too many samples":
				a.Trace = make([]tracePoint, maxTracePoints+1)
			case "expired challenge":
				b, _ := json.Marshal(storedChallenge{Action: "login", TargetX: target, IssuedAt: time.Now().Add(-issuer.challengeTTL), TTL: issuer.challengeTTL})
				if err := issuer.store.put(t.Context(), "challenge:"+id, string(b), time.Millisecond); err != nil {
					t.Fatal(err)
				}
				time.Sleep(15 * time.Millisecond)
			case "expired token":
				key := rand.Text()
				if err := issuer.store.put(t.Context(), "token:login:"+key, "1", time.Millisecond); err != nil {
					t.Fatal(err)
				}
				time.Sleep(15 * time.Millisecond)
				if r := send("/submit", "login", nil, key); r.Code != 403 {
					t.Fatal(r.Code)
				}
				return
			}
			if r := verify(a); r.Code != 422 {
				t.Fatal(r.Code)
			}
			if r := verify(a); r.Code != 422 {
				t.Fatal("attempt reused", r.Code)
			}
		})
	}
	t.Run("reject incomplete and obsolete challenge records", func(t *testing.T) {
		issuedAt := time.Now().Add(-time.Second)
		for _, fields := range []map[string]any{
			{"Action": "login", "Target": 100, "Created": issuedAt, "TTL": time.Minute},
			{"Action": "login", "TargetX": 100, "IssuedAt": issuedAt},
		} {
			id := rand.Text()
			state, err := json.Marshal(fields)
			if err != nil {
				t.Fatal(err)
			}
			if err := issuer.store.put(t.Context(), "challenge:"+id, string(state), time.Minute); err != nil {
				t.Fatal(err)
			}
			r := verify(challengeAnswer{id, 100, sampleTrace(100)})
			if r.Code != 422 || strings.Contains(r.Body.String(), "token") {
				t.Fatalf("unexpected verification result: HTTP %d, %s", r.Code, r.Body.String())
			}
		}
	})
	large := postJSON(issueAPI, prefix+"/challenge", strings.Repeat("x", 1000), "")
	if large.Code != 413 {
		t.Fatal("body limit", large.Code)
	}
}

func TestStoredChallengeLifetime(t *testing.T) {
	s := New(WithChallengeTTL(time.Second))
	for _, tc := range []struct {
		name          string
		age, lifetime time.Duration
		status        int
	}{
		{"valid on another replica", 125 * time.Second, 3 * time.Minute, 200},
		{"issuer expiry", 3 * time.Second, 2 * time.Second, 422},
		{"zero lifetime", time.Second, 0, 422},
		{"negative lifetime", time.Second, -time.Minute, 422},
	} {
		t.Run(tc.name, func(t *testing.T) {
			id := rand.Text()
			state, err := json.Marshal(storedChallenge{Action: "login", TargetX: 100, IssuedAt: time.Now().Add(-tc.age), TTL: tc.lifetime})
			if err != nil {
				t.Fatal(err)
			}
			if err := s.store.put(t.Context(), "challenge:"+id, string(state), time.Minute); err != nil {
				t.Fatal(err)
			}
			r := submitEncryptedProof(t, s, s, "", challengeAnswer{id, 100, sampleTrace(100)})
			if r.Code != tc.status {
				t.Fatalf("HTTP %d, want %d", r.Code, tc.status)
			}
		})
	}
}

func sampleTrace(target int) []tracePoint {
	x := float64(target)
	return []tracePoint{{0, 0, 0}, {x * .12, 0, 70}, {x * .53, 0, 140}, {x * .88, 0, 210}, {x, 0, 300}}
}

func TestMotionValidation(t *testing.T) {
	good := sampleTrace(100)
	slow := []tracePoint{{0, 0, 0}, {13, 1, 400}, {64, 3, 1200}, {72, 3, 1600}, {72, 3, 2400}, {104, -1, 3400}, {100, 0, 3800}}
	steady := []tracePoint{{0, 0, 0}, {25, 0, 100}, {50, 0, 200}, {75, 0, 300}, {100, 0, 400}}
	for _, tc := range []struct {
		name    string
		points  []tracePoint
		x       float64
		elapsed time.Duration
		want    bool
	}{
		{"straight with pace changes", good, 100, time.Second, true},
		{"slow touch pause correction", slow, 100, 4 * time.Second, true},
		{"all behavior signals flat", steady, 100, time.Second, false},
		{"wrong target", good, 105, time.Second, false},
		{"mismatched endpoint", good, 98, time.Second, false},
		{"client exceeds server time", good, 100, 170 * time.Millisecond, false},
		{"server expiry", good, 100, defaultChallengeTTL, false},
		{"reversed sample time", []tracePoint{{0, 0, 0}, {3, 1, 130}, {44, 0, 90}, {100, 0, 300}}, 100, time.Second, false},
		{"discontinuous jump", []tracePoint{{0, 0, 0}, {5, 0, 130}, {99, 1, 131}, {100, 0, 300}}, 100, time.Second, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := validMotion(tc.points, tc.x, 100, tc.elapsed, defaultChallengeTTL); got != tc.want {
				t.Fatalf("got %v", got)
			}
		})
	}
}

type unavailableStore struct{}

func (unavailableStore) put(context.Context, string, string, time.Duration) error {
	return errors.New("offline")
}
func (unavailableStore) take(context.Context, string) (string, bool, error) {
	return "", false, errors.New("offline")
}

func TestStoreFailureReturnsServiceUnavailable(t *testing.T) {
	s := New()
	header := sealTestPayload(t, s, "", map[string]string{"action": "login", "token": rand.Text()})
	id := rand.Text()
	proof, _ := sealTestProof(t, s, "", id, nil)
	s.store = unavailableStore{}
	e := http.NewServeMux()
	e.Handle("/c/", http.StripPrefix("/c", s))
	e.Handle("POST /p", s.RequireEncryptedToken("login")(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { t.Fatal("handler reached") })))
	for _, tc := range []struct {
		path string
		body any
	}{
		{"/c/key", nil},
		{"/c/challenge", map[string]string{"action": "login"}},
		{"/c/verify", map[string]string{"id": id, "proof": proof}},
		{"/p", nil},
	} {
		if r := postJSON(e, tc.path, tc.body, header); r.Code != 503 {
			t.Fatal(tc.path, r.Code)
		}
	}
}

func TestMemoryCapacityAndExpiry(t *testing.T) {
	s := &memoryStore{entries: make(map[string]memoryEntry), nextSweep: time.Now().Add(time.Second)}
	for range memoryCapacity {
		s.entries[rand.Text()] = memoryEntry{expiresAt: time.Now().Add(-time.Minute)}
	}
	if err := s.put(t.Context(), "new", "v", time.Minute); !errors.Is(err, errMemoryStoreFull) {
		t.Fatalf("full store returned %v", err)
	}
	s.nextSweep = time.Time{}
	if err := s.put(t.Context(), "new", "v", time.Minute); err != nil || len(s.entries) != 1 {
		t.Fatalf("expired entries were not reclaimed: count=%d, err=%v", len(s.entries), err)
	}
}
