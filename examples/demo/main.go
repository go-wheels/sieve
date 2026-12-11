package main

import (
	"embed"
	"encoding/json"
	"errors"
	"io/fs"
	"log"
	"net/http"
	"os"
	"path"

	"github.com/go-wheels/sieve"
	"github.com/go-wheels/sieve/adapters/sievehttp"
	"github.com/redis/go-redis/v9"
)

//go:embed public
var pages embed.FS

func main() {
	var options []sieve.Option
	if addr := os.Getenv("SIEVE_REDIS_ADDR"); addr != "" {
		client := redis.NewClient(&redis.Options{Addr: addr})
		defer client.Close()
		options = append(options, sieve.WithRedis(client, "sieve-demo"))
	}
	mux := http.NewServeMux()
	captcha := sievehttp.Mount(mux, "/api/sieve", sieve.New(options...))
	login := func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]bool{"accepted": true})
	}
	mux.HandleFunc("POST /login", captcha.ProtectFunc("login", login))
	public, err := fs.Sub(pages, "public")
	if err != nil {
		log.Fatal(err)
	}
	files := http.FileServer(http.FS(public))
	mux.HandleFunc("GET /", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/" || path.Ext(r.URL.Path) == ".html" {
			w.Header().Set("Cache-Control", "no-cache")
		}
		files.ServeHTTP(w, r)
	})
	if err = http.ListenAndServe("127.0.0.1:8080", mux); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Fatal(err)
	}
}
