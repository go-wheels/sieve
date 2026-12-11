// Package sievehttp integrates Sieve with net/http.ServeMux.
package sievehttp

import (
	"net/http"

	"github.com/go-wheels/sieve"
)

// Adapter protects business handlers using the mounted captcha service.
type Adapter struct {
	service *sieve.Service
}

// Mount registers the captcha endpoints on mux and returns their adapter.
func Mount(mux *http.ServeMux, prefix string, service *sieve.Service) *Adapter {
	service.RegisterRoutes(prefix, func(method, route string, handler http.Handler) {
		mux.Handle(method+" "+route, handler)
	})
	return &Adapter{service: service}
}

// Protect consumes the encrypted token for action before calling next.
func (a *Adapter) Protect(action string, next http.Handler) http.Handler {
	return a.service.RequireEncryptedToken(action)(next)
}

// ProtectFunc wraps a handler function for use with ServeMux.HandleFunc.
func (a *Adapter) ProtectFunc(action string, next http.HandlerFunc) http.HandlerFunc {
	return a.Protect(action, next).ServeHTTP
}
