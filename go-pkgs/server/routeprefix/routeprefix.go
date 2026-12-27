// Package routeprefix normalizes and mounts HTTP handlers below a URL prefix.
package routeprefix

import (
	"net/http"
	"net/url"
	"path"
	"strings"
)

// NormalizeRoutePrefix converts values like "my-app" and "/my-app/" to
// "/my-app". Empty and "/" mean the app is mounted at the host root.
func NormalizeRoutePrefix(prefix string) string {
	prefix = strings.TrimSpace(prefix)
	if prefix == "" || prefix == "/" {
		return ""
	}
	prefix = path.Clean("/" + strings.Trim(prefix, "/"))
	if prefix == "/" {
		return ""
	}
	return prefix
}

// MountRoutePrefix mounts handler below routePrefix, stripping it before the
// request reaches handler. Empty and root prefixes leave handler unchanged.
func MountRoutePrefix(routePrefix string, handler http.Handler) http.Handler {
	routePrefix = NormalizeRoutePrefix(routePrefix)
	if routePrefix == "" {
		return handler
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == routePrefix {
			http.Redirect(w, r, routePrefix+"/", http.StatusTemporaryRedirect)
			return
		}
		if !strings.HasPrefix(r.URL.Path, routePrefix+"/") {
			http.NotFound(w, r)
			return
		}

		r2 := new(http.Request)
		*r2 = *r
		u2 := new(url.URL)
		*u2 = *r.URL
		u2.Path = strings.TrimPrefix(r.URL.Path, routePrefix)
		if u2.Path == "" {
			u2.Path = "/"
		}
		if u2.RawPath != "" {
			u2.RawPath = strings.TrimPrefix(u2.RawPath, routePrefix)
			if u2.RawPath == "" {
				u2.RawPath = "/"
			}
		}
		r2.URL = u2
		handler.ServeHTTP(w, r2)
	})
}
