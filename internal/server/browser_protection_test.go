package server

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"git.myservermanager.com/varakh/ecolinker/internal/server/config"
	"github.com/gin-gonic/gin"
	"github.com/sethvargo/go-envconfig/v2"
	"github.com/stretchr/testify/require"
)

func newProtectedHandler(t *testing.T, allowedHosts []string) http.Handler {
	t.Helper()

	var c config.Cors
	require.NoError(t, envconfig.Process(t.Context(), &c))

	e := (&Server{}).newEngine(middlewareCors(&c))
	e.GET("/devices", func(c *gin.Context) { c.Status(http.StatusOK) })
	e.POST("/devices", func(c *gin.Context) { c.Status(http.StatusOK) })

	h, err := browserProtection(e, allowedHosts, c.AllowOrigins)
	require.NoError(t, err)
	return h
}

func TestBrowserProtection(t *testing.T) {
	h := newProtectedHandler(t, []string{"ecolinker.example.com"})

	tests := map[string]struct {
		host    string
		headers map[string]string
		want    int
	}{
		"command-line client":    {"127.0.0.1:8080", nil, http.StatusOK},
		"own origin":             {"localhost:8080", map[string]string{"Origin": "http://localhost:8080"}, http.StatusOK},
		"other website":          {"localhost:8080", map[string]string{"Sec-Fetch-Site": "cross-site"}, http.StatusForbidden},
		"other origin":           {"localhost:8080", map[string]string{"Origin": "http://evil.example"}, http.StatusForbidden},
		"rebound domain":         {"evil.example:8080", map[string]string{"Origin": "http://evil.example:8080"}, http.StatusForbidden},
		"configured domain":      {"ecolinker.example.com", map[string]string{"Origin": "https://ecolinker.example.com"}, http.StatusOK},
		"name in docker network": {"ecolinker:8080", nil, http.StatusOK},
		"ipv6":                   {"[::1]:8080", nil, http.StatusOK},
	}

	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, "/devices", strings.NewReader("{}"))
			req.Host = tt.host
			for key, value := range tt.headers {
				req.Header.Set(key, value)
			}
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)

			require.Equal(t, tt.want, rec.Code)
		})
	}
}

func TestCorsIsOffByDefault(t *testing.T) {
	for _, value := range []string{"unset", ""} {
		t.Run("value "+value, func(t *testing.T) {
			if value != "unset" {
				t.Setenv("CORS_ALLOW_ORIGINS", value)
			}

			req := httptest.NewRequest(http.MethodGet, "/devices", nil)
			req.Host = "localhost:8080"
			req.Header.Set("Origin", "https://evil.example")
			rec := httptest.NewRecorder()
			newProtectedHandler(t, nil).ServeHTTP(rec, req)

			require.Empty(t, rec.Header().Get("Access-Control-Allow-Origin"), "a website must not be able to read responses")
		})
	}
}

// TestAllowedCorsOriginPassesProtection pins that an origin allowed to read is not rejected when it writes.
func TestAllowedCorsOriginPassesProtection(t *testing.T) {
	t.Setenv("CORS_ALLOW_ORIGINS", "https://app.example.com")
	h := newProtectedHandler(t, nil)

	for _, method := range []string{http.MethodOptions, http.MethodPost} {
		req := httptest.NewRequest(method, "/devices", strings.NewReader("{}"))
		req.Host = "localhost:8080"
		req.Header.Set("Origin", "https://app.example.com")
		req.Header.Set("Sec-Fetch-Site", "cross-site")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)

		require.Less(t, rec.Code, http.StatusBadRequest)
		require.Equal(t, "https://app.example.com", rec.Header().Get("Access-Control-Allow-Origin"))
	}
}

func TestBrowserProtectionRejectsInvalidOrigin(t *testing.T) {
	_, err := browserProtection(http.NotFoundHandler(), nil, []string{"https://app.example.com/path"})
	require.ErrorContains(t, err, "CORS_ALLOW_ORIGINS")
}
