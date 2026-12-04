package server

import (
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"slices"
	"strings"

	"git.myservermanager.com/varakh/ecolinker/internal/api"
	httpcommons "git.myservermanager.com/varakh/ecolinker/internal/http"
	"git.myservermanager.com/varakh/ecolinker/internal/service_error"
	"github.com/rs/zerolog/log"
)

// browserProtection keeps websites from using a visitor's browser to access a server without credentials.
// Reading responses from another origin is already prevented by browsers unless CORS allows it.
func browserProtection(next http.Handler, allowedHosts []string, trustedOrigins []string) (http.Handler, error) {
	crossOrigin := http.NewCrossOriginProtection()
	for _, origin := range trustedOrigins {
		if err := crossOrigin.AddTrustedOrigin(origin); err != nil {
			return nil, fmt.Errorf("origin '%s' in CORS_ALLOW_ORIGINS is not valid: %w", origin, err)
		}
	}
	crossOrigin.SetDenyHandler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		log.Warn().Str("path", r.URL.Path).Str("origin", r.Header.Get("Origin")).Msg("Rejected cross-origin request")
		writeForbidden(w, "cross-origin request rejected")
	}))
	next = crossOrigin.Handler(next)

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !isAllowedHost(r.Host, allowedHosts) {
			log.Warn().Str("path", r.URL.Path).Str("host", r.Host).Msg("Rejected request for unknown host")
			writeForbidden(w, fmt.Sprintf("host %q is not allowed, add it to SERVER_ALLOWED_HOSTS", r.Host))
			return
		}
		next.ServeHTTP(w, r)
	}), nil
}

// isAllowedHost rejects domains which a website could point at this server to pass as the same origin (DNS rebinding).
// IP addresses, localhost and names without a dot can't be used for that.
func isAllowedHost(hostPort string, allowed []string) bool {
	host, _, err := net.SplitHostPort(hostPort)
	if err != nil {
		host = strings.Trim(hostPort, "[]")
	}
	host = strings.ToLower(strings.TrimSuffix(host, "."))

	if _, err := netip.ParseAddr(host); err == nil {
		return true
	}
	return !strings.Contains(host, ".") || strings.HasSuffix(host, ".localhost") ||
		slices.ContainsFunc(allowed, func(name string) bool { return strings.EqualFold(strings.TrimSpace(name), host) })
}

func writeForbidden(w http.ResponseWriter, message string) {
	w.Header().Set(httpcommons.HeaderContentType, httpcommons.HeaderContentTypeApplicationJson)
	w.WriteHeader(http.StatusForbidden)
	if err := json.NewEncoder(w).Encode(api.NewErrorResponseWithStatusAndMessage(service_error.ErrCodeForbidden.String(), message)); err != nil {
		log.Error().Err(err).Msg("Failed to encode error response")
	}
}
