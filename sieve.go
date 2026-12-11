// Package sieve provides single-use slider challenges and net/http middleware.
package sieve

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"path"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/redis/go-redis/v9"
)

//go:embed assets/widget.*.js
var widgetScript []byte

var widgetFilename = func() string {
	hash := sha256.Sum256(widgetScript)
	return fmt.Sprintf("widget.%x.js", hash[:16])
}()

// WidgetFilename returns the content-hashed script filename relative to the mount point.
func WidgetFilename() string { return widgetFilename }

const (
	defaultChallengeTTL = 2 * time.Minute
	defaultTokenTTL     = time.Minute
	maxAnswerBytes      = 24 << 10
	tokenHeader         = "X-Sieve-Token"
	expiresInHeader     = "X-Sieve-Expires-In-Ms"
)

var actionPattern = regexp.MustCompile(`^[a-zA-Z0-9_-][a-zA-Z0-9_.-]{0,63}$`)
var idPattern = regexp.MustCompile(`^[A-Z2-7]{26,128}$`)

// Service is an http.Handler for the captcha endpoints, relative to the mount point.
type Service struct {
	store        store
	routes       *http.ServeMux
	challengeTTL time.Duration
	tokenTTL     time.Duration
}

// Option configures a Service during construction with New.
type Option func(*Service)

// WithChallengeTTL sets the lifetime of newly issued puzzles.
// It panics for durations below 121 milliseconds.
func WithChallengeTTL(ttl time.Duration) Option {
	if ttl.Milliseconds() <= minGestureDuration.Milliseconds() {
		panic("sieve: challenge TTL must allow a complete gesture (at least 121 milliseconds)")
	}
	return func(s *Service) { s.challengeTTL = ttl }
}

// WithTokenTTL sets the lifetime of newly issued business tokens.
// It panics for durations below one millisecond.
func WithTokenTTL(ttl time.Duration) Option {
	if ttl < time.Millisecond {
		panic("sieve: token TTL must be at least one millisecond")
	}
	return func(s *Service) { s.tokenTTL = ttl }
}

// WithRedis shares challenges, tokens and private keys under one application namespace.
// The caller owns the client. Redis 6.2 or later is required.
func WithRedis(client redis.UniversalClient, namespace string) Option {
	if client == nil {
		panic("sieve: nil Redis client")
	}
	if namespace == "" {
		namespace = "sieve"
	}
	return func(s *Service) { s.store = redisStore{client, namespace + ":"} }
}

// New creates an in-memory service with two-minute challenges and one-minute tokens.
// Options are applied in order.
func New(options ...Option) *Service {
	s := &Service{
		store:        &memoryStore{entries: make(map[string]memoryEntry)},
		routes:       http.NewServeMux(),
		challengeTTL: defaultChallengeTTL,
		tokenTTL:     defaultTokenTTL,
	}
	for _, option := range options {
		option(s)
	}
	s.RegisterRoutes("", func(method, route string, handler http.Handler) {
		s.routes.Handle(method+" "+route, handler)
	})
	return s
}

// RegisterRoutes passes each captcha endpoint to the host router at startup.
// An empty prefix or "/" registers the endpoints at the router root.
func (s *Service) RegisterRoutes(prefix string, register func(method, route string, handler http.Handler)) {
	prefix = strings.TrimRight(prefix, "/")
	if prefix != "" && (!strings.HasPrefix(prefix, "/") || path.Clean(prefix) != prefix) {
		panic("sieve: route prefix must be a clean absolute path")
	}
	register(http.MethodGet, prefix+"/"+WidgetFilename(), http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		w.Header().Set("Content-Length", strconv.Itoa(len(widgetScript)))
		if r.Method != http.MethodHead {
			_, _ = w.Write(widgetScript)
		}
	}))
	register(http.MethodPost, prefix+"/key", noStore(s.issueEncryptionKey))
	register(http.MethodPost, prefix+"/challenge", noStore(requireJSON(s.issueChallenge)))
	register(http.MethodPost, prefix+"/verify", noStore(requireJSON(s.verifyEncryptedProof)))
}

// ServeHTTP handles captcha requests with paths relative to the mount point.
func (s *Service) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.routes.ServeHTTP(w, r)
}

type storedChallenge struct {
	Action   string
	TargetX  int
	IssuedAt time.Time
	TTL      time.Duration
}

func setLifetimeHeader(w http.ResponseWriter, ttl time.Duration) {
	w.Header().Set(expiresInHeader, strconv.FormatInt(ttl.Milliseconds(), 10))
	w.Header().Add("Access-Control-Expose-Headers", expiresInHeader)
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	data, err := json.Marshal(value)
	if err != nil {
		w.WriteHeader(http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = w.Write(data)
}

func writeError(w http.ResponseWriter, status int, code string) {
	writeJSON(w, status, map[string]string{"error": code})
}

func noStore(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		next(w, r)
	}
}

func requireJSON(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
		if err != nil || mediaType != "application/json" {
			w.WriteHeader(http.StatusUnsupportedMediaType)
			return
		}
		next(w, r)
	}
}

func decodeJSON(w http.ResponseWriter, r *http.Request, dst any, maxBytes int64) error {
	body := http.MaxBytesReader(w, r.Body, maxBytes)
	defer body.Close()
	data, err := io.ReadAll(body)
	if err == nil {
		err = json.Unmarshal(data, dst)
	}
	return err
}

func writeRequestError(w http.ResponseWriter, err error) {
	var tooLarge *http.MaxBytesError
	if errors.As(err, &tooLarge) {
		writeError(w, 413, "too_large")
		return
	}
	writeError(w, 400, "invalid_request")
}

func (s *Service) issueChallenge(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Action string `json:"action"`
	}
	if err := decodeJSON(w, r, &req, 512); err != nil {
		writeRequestError(w, err)
		return
	}
	if !actionPattern.MatchString(req.Action) {
		writeError(w, 400, "invalid_action")
		return
	}
	p, target, err := newPuzzle()
	if err != nil {
		writeError(w, 503, "unavailable")
		return
	}
	state, err := json.Marshal(storedChallenge{Action: req.Action, TargetX: target, IssuedAt: time.Now().UTC(), TTL: s.challengeTTL})
	if err != nil {
		writeError(w, 503, "unavailable")
		return
	}
	if err = s.store.put(r.Context(), "challenge:"+p.ID, string(state), s.challengeTTL); err != nil {
		writeError(w, 503, "unavailable")
		return
	}
	setLifetimeHeader(w, s.challengeTTL)
	writeJSON(w, 200, p)
}

type challengeAnswer struct {
	ID    string       `json:"id"`
	X     float64      `json:"x"`
	Trace []tracePoint `json:"trace"`
}

func (s *Service) verifyEncryptedProof(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ID    string `json:"id"`
		Proof string `json:"proof"`
	}
	if err := decodeJSON(w, r, &req, maxAnswerBytes*4/3+4096); err != nil {
		writeRequestError(w, err)
		return
	}
	if req.Proof == "" {
		w.WriteHeader(http.StatusUnsupportedMediaType)
		return
	}
	if !idPattern.MatchString(req.ID) {
		writeError(w, 400, "invalid_request")
		return
	}
	envelope, status := s.decryptProof(r.Context(), req.Proof, req.ID)
	if status != 0 {
		w.WriteHeader(status)
		return
	}
	var answer challengeAnswer
	if json.Unmarshal(envelope.Data, &answer) != nil {
		writeError(w, 400, "invalid_request")
		return
	}
	answer.ID = req.ID
	s.consumeAndVerifyChallenge(w, r, answer, envelope.ResponseKey)
}

// An incorrect answer consumes the challenge too. Concurrent attempts share the same atomic take.
func (s *Service) consumeAndVerifyChallenge(w http.ResponseWriter, r *http.Request, answer challengeAnswer, responseKey []byte) {
	if !idPattern.MatchString(answer.ID) {
		writeError(w, 400, "invalid_request")
		return
	}
	ctx := r.Context()
	value, ok, err := s.store.take(ctx, "challenge:"+answer.ID)
	if err != nil {
		writeError(w, 503, "unavailable")
		return
	}
	if !ok {
		writeError(w, 422, "retry")
		return
	}
	var challenge storedChallenge
	if err = json.Unmarshal([]byte(value), &challenge); err != nil {
		writeError(w, 503, "unavailable")
		return
	}
	if !actionPattern.MatchString(challenge.Action) || challenge.TargetX <= 0 ||
		!validMotion(answer.Trace, answer.X, challenge.TargetX, time.Since(challenge.IssuedAt), challenge.TTL) {
		writeError(w, 422, "retry")
		return
	}
	token := rand.Text()
	responseToken, err := encryptResponse(responseKey, []byte(token))
	if err != nil {
		writeError(w, 503, "unavailable")
		return
	}
	if err = s.store.put(ctx, "token:"+challenge.Action+":"+token, "1", s.tokenTTL); err != nil {
		writeError(w, 503, "unavailable")
		return
	}
	setLifetimeHeader(w, s.tokenTTL)
	writeJSON(w, 200, map[string]string{"token": responseToken})
}

// RequireEncryptedToken decrypts X-Sieve-Token and atomically consumes the token
// for action before calling the handler. The handler owns the request body and response.
func (s *Service) RequireEncryptedToken(action string) func(http.Handler) http.Handler {
	if !actionPattern.MatchString(action) {
		panic("sieve: invalid action")
	}
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			token, status := s.decryptTokenHeader(r.Context(), r.Header.Get(tokenHeader), action)
			if status == 503 {
				writeError(w, 503, "unavailable")
				return
			}
			if status != 0 || !idPattern.MatchString(token) {
				writeError(w, 403, "verification_required")
				return
			}
			_, ok, err := s.store.take(r.Context(), "token:"+action+":"+token)
			if err != nil {
				writeError(w, 503, "unavailable")
				return
			}
			if !ok {
				writeError(w, 403, "verification_required")
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

func (s *Service) decryptTokenHeader(ctx context.Context, wire, action string) (string, int) {
	if len(wire) == 0 || len(wire) > 2048 {
		return "", 403
	}
	plain, status := s.decryptJWE(ctx, wire)
	if status != 0 {
		return "", status
	}
	var claims struct {
		Action string `json:"action"`
		Token  string `json:"token"`
	}
	if json.Unmarshal(plain, &claims) != nil || claims.Action != action {
		return "", 403
	}
	return claims.Token, 0
}
