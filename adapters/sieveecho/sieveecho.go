// Package sieveecho integrates Sieve with Echo v5 routers and route groups.
package sieveecho

import (
	"net/http"

	"github.com/go-wheels/sieve"
	"github.com/labstack/echo/v5"
)

// Router is implemented by both *echo.Echo and *echo.Group.
type Router interface {
	Add(method, path string, handler echo.HandlerFunc, middleware ...echo.MiddlewareFunc) echo.RouteInfo
}

// Adapter protects native Echo handlers using the mounted captcha service.
type Adapter struct {
	service *sieve.Service
}

// Mount registers the captcha routes under prefix on an Echo instance or group.
// Routes mounted on a group inherit its prefix and middleware.
func Mount(router Router, prefix string, service *sieve.Service) *Adapter {
	service.RegisterRoutes(prefix, func(method, route string, handler http.Handler) {
		h := echo.WrapHandler(handler)
		router.Add(method, route, h)
		if method == http.MethodGet {
			router.Add(http.MethodHead, route, h)
		}
	})
	return &Adapter{service: service}
}

// Require accepts the encrypted X-Sieve-Token produced by client.tokenHeaders and
// consumes it for action before calling the Echo handler.
func (a *Adapter) Require(action string) echo.MiddlewareFunc {
	return echo.WrapMiddleware(a.service.RequireEncryptedToken(action))
}
