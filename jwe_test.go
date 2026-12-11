package sieve

import (
	"crypto/rand"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	jose "github.com/go-jose/go-jose/v4"
)

func sealTestPayload(t *testing.T, keys http.Handler, prefix string, payload any) string {
	t.Helper()
	res := httptest.NewRecorder()
	keys.ServeHTTP(res, httptest.NewRequest("POST", prefix+"/key", nil))
	var public jose.JSONWebKey
	if res.Code != 200 || json.Unmarshal(res.Body.Bytes(), &public) != nil || !public.IsPublic() {
		t.Fatalf("invalid public key response: %d", res.Code)
	}
	plain, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	enc, err := jose.NewEncrypter(jose.A256GCM, jose.Recipient{Algorithm: jose.ECDH_ES, Key: public.Key, KeyID: public.KeyID}, nil)
	if err != nil {
		t.Fatal(err)
	}
	obj, err := enc.Encrypt(plain)
	if err != nil {
		t.Fatal(err)
	}
	wire, err := obj.CompactSerialize()
	if err != nil {
		t.Fatal(err)
	}
	return wire
}

func sealTestProof(t *testing.T, keys http.Handler, prefix, challengeID string, data any) (string, []byte) {
	t.Helper()
	key := make([]byte, 32)
	rand.Read(key)
	payload, err := json.Marshal(data)
	if err != nil {
		t.Fatal(err)
	}
	return sealTestPayload(t, keys, prefix, proofEnvelope{Operation: "sieve.verify/" + challengeID, ResponseKey: key, Data: payload}), key
}

func submitEncryptedProof(t *testing.T, keys, server http.Handler, prefix string, a challengeAnswer) *httptest.ResponseRecorder {
	t.Helper()
	wire, key := sealTestProof(t, keys, prefix, a.ID, map[string]any{"x": a.X, "trace": a.Trace})
	res := postJSON(server, prefix+"/verify", map[string]string{"id": a.ID, "proof": wire}, "")
	if res.Code != http.StatusOK {
		return res
	}
	var result map[string]string
	if err := json.Unmarshal(res.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	obj, err := jose.ParseEncryptedCompact(result["token"], []jose.KeyAlgorithm{jose.DIRECT}, []jose.ContentEncryption{jose.A256GCM})
	if err != nil {
		t.Fatal(err)
	}
	raw, err := obj.Decrypt(key)
	if err != nil || !idPattern.Match(raw) {
		t.Fatal("invalid encrypted token", err)
	}
	res.Body.Reset()
	if err := json.NewEncoder(res.Body).Encode(map[string]string{"token": string(raw)}); err != nil {
		t.Fatal(err)
	}
	return res
}

func TestEncryptedTokenHeader(t *testing.T) {
	s := New()
	mux := http.NewServeMux()
	mux.Handle("/c/", http.StripPrefix("/c", s))
	token := rand.Text()
	if err := s.store.put(t.Context(), "token:login:"+token, "1", defaultTokenTTL); err != nil {
		t.Fatal(err)
	}
	calls := 0
	mux.Handle("POST /login", s.RequireEncryptedToken("login")(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if r.FormValue("locale") != "zh-CN" {
			t.Fatal("business form was modified")
		}
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte("created"))
	})))
	post := func(header string) *httptest.ResponseRecorder {
		req := httptest.NewRequest("POST", "/login", strings.NewReader("locale=zh-CN"))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.Header.Set(tokenHeader, header)
		res := httptest.NewRecorder()
		mux.ServeHTTP(res, req)
		return res
	}
	if post(token).Code != 403 || post("").Code != 403 {
		t.Fatal("expected sealed credential")
	}
	seal := func(action string) string {
		return sealTestPayload(t, mux, "/c", map[string]string{"action": action, "token": token})
	}
	if post(seal("signup")).Code != 403 {
		t.Fatal("wrong operation")
	}
	header := seal("login")
	if res := post(header); res.Code != 201 || res.Body.String() != "created" {
		t.Fatal("unexpected business response", res.Code)
	}
	if post(header).Code != 403 || calls != 1 {
		t.Fatal("credential reused")
	}
}

func TestAnswerBoundToChallengeID(t *testing.T) {
	s := New()
	wire, _ := sealTestProof(t, s, "", rand.Text(), map[string]any{"x": 10, "trace": []tracePoint{}})
	if r := postJSON(s, "/verify", map[string]string{"id": rand.Text(), "proof": wire}, ""); r.Code != 400 {
		t.Fatal("challenge binding", r.Code)
	}
}

func TestCaptchaRequestFormats(t *testing.T) {
	s := New()
	wholeChallenge := sealTestPayload(t, s, "", map[string]any{
		"operation": "sieve.challenge", "data": map[string]string{"action": "login"}, "responseKey": make([]byte, 32),
	})
	wholeAnswer := sealTestPayload(t, s, "", map[string]any{
		"operation": "sieve.verify", "data": challengeAnswer{ID: rand.Text()}, "responseKey": make([]byte, 32),
	})
	for _, tc := range []struct {
		path, contentType, body string
		status                  int
	}{
		{"/challenge", "application/json; charset=utf-8", `{"action":"login"}`, 200},
		{"/challenge", "application/jose", wholeChallenge, 415},
		{"/verify", "application/jose", wholeAnswer, 415},
		{"/verify", "application/json", `{"x":100,"trace":[]}`, 415},
	} {
		req := httptest.NewRequest("POST", tc.path, strings.NewReader(tc.body))
		req.Header.Set("Content-Type", tc.contentType)
		res := httptest.NewRecorder()
		s.ServeHTTP(res, req)
		if res.Code != tc.status {
			t.Errorf("%s %s: HTTP %d, want %d", tc.path, tc.contentType, res.Code, tc.status)
		}
	}
}
