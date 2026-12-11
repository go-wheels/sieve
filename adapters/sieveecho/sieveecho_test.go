package sieveecho_test

import (
	"crypto/rand"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	jose "github.com/go-jose/go-jose/v4"
	"github.com/go-wheels/sieve"
	"github.com/go-wheels/sieve/adapters/sieveecho"
	"github.com/go-wheels/sieve/adapters/sievehttp"
	"github.com/labstack/echo/v5"
	"github.com/redis/go-redis/v9"
)

func TestMountGroup(t *testing.T) {
	e := echo.New()
	group := e.Group("/apps/:app", func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(c *echo.Context) error {
			c.Response().Header().Set("X-App", c.Param("app"))
			return next(c)
		}
	})
	captcha := sieveecho.Mount(group, "/captcha/", sieve.New())
	widgetPath := "/captcha/" + sieve.WidgetFilename()
	group.POST("/login", func(c *echo.Context) error {
		t.Fatal("business handler called without a token")
		return nil
	}, captcha.Require("login"))
	for _, tc := range []struct {
		method, path string
		status       int
	}{
		{"GET", widgetPath, 200},
		{"HEAD", widgetPath, 200},
		{"POST", "/captcha/key", 200},
		{"POST", "/captcha/challenge", 200},
		{"POST", "/captcha/verify", 415},
		{"POST", "/login", 403},
	} {
		req := httptest.NewRequest(tc.method, "/apps/demo"+tc.path, strings.NewReader(`{"action":"login"}`))
		req.Header.Set("Content-Type", "application/json")
		res := httptest.NewRecorder()
		e.ServeHTTP(res, req)
		if res.Code != tc.status || res.Header().Get("X-App") != "demo" {
			t.Errorf("%s %s: HTTP %d, group header %q", tc.method, tc.path, res.Code, res.Header().Get("X-App"))
		}
		if tc.path == widgetPath && res.Header().Get("Cache-Control") != "public, max-age=31536000, immutable" {
			t.Errorf("%s %s: unexpected Cache-Control %q", tc.method, tc.path, res.Header().Get("Cache-Control"))
		}
	}
}

func TestNativeLoginRedis(t *testing.T) {
	addr := os.Getenv("SIEVE_TEST_REDIS_ADDR")
	if addr == "" {
		t.Skip("set SIEVE_TEST_REDIS_ADDR to run real Redis integration")
	}
	db := redis.NewClient(&redis.Options{Addr: addr})
	t.Cleanup(func() { db.Close() })
	namespace := "sieve-adapter-test:" + rand.Text()
	service := sieve.New(sieve.WithRedis(db, namespace))
	mux := http.NewServeMux()
	sievehttp.Mount(mux, "/captcha", service)
	e := echo.New()
	captcha := sieveecho.Mount(e, "/captcha", service)
	calls := 0
	e.POST("/login/:site", func(c *echo.Context) error {
		calls++
		if c.Param("site") != "demo" || c.FormValue("locale") != "zh-CN" {
			t.Fatal("Echo path or form value lost")
		}
		return echo.NewHTTPError(422, "login declined")
	}, captcha.Require("login"))

	// Seed only the already-verified, single-use login token in this test namespace.
	token := rand.Text()
	if err := db.Set(t.Context(), namespace+":token:login:"+token, "1", time.Minute).Err(); err != nil {
		t.Fatal(err)
	}
	key := httptest.NewRecorder()
	mux.ServeHTTP(key, httptest.NewRequest("POST", "/captcha/key", nil))
	var jwk jose.JSONWebKey
	if key.Code != 200 || json.Unmarshal(key.Body.Bytes(), &jwk) != nil || !jwk.IsPublic() {
		t.Fatalf("invalid public key: HTTP %d", key.Code)
	}
	enc, err := jose.NewEncrypter(jose.A256GCM, jose.Recipient{Algorithm: jose.ECDH_ES, Key: jwk.Key, KeyID: jwk.KeyID}, nil)
	if err != nil {
		t.Fatal(err)
	}
	claims, err := json.Marshal(map[string]string{"action": "login", "token": token})
	if err != nil {
		t.Fatal(err)
	}
	jwe, err := enc.Encrypt(claims)
	if err != nil {
		t.Fatal(err)
	}
	header, err := jwe.CompactSerialize()
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []int{422, 403} {
		req := httptest.NewRequest("POST", "/login/demo", strings.NewReader("locale=zh-CN"))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.Header.Set("X-Sieve-Token", header)
		res := httptest.NewRecorder()
		e.ServeHTTP(res, req)
		if res.Code != want || calls != 1 {
			t.Fatalf("HTTP %d, want %d, business calls %d", res.Code, want, calls)
		}
	}
}
