package config

import (
	"testing"

	"git.myservermanager.com/varakh/ecolinker/internal/server/constant"
	"git.myservermanager.com/varakh/ecolinker/internal/server/validate"
	"github.com/sethvargo/go-envconfig/v2"
	"github.com/stretchr/testify/require"
)

// TestDatabaseSslDefaults pins the default SSL mode. "prefer" encrypts wherever the server supports TLS and
// falls back where it does not, so no existing deployment breaks, and it rejects a mode it cannot honour.
func TestDatabaseSslDefaults(t *testing.T) {
	var db Database
	require.NoError(t, envconfig.Process(t.Context(), &db))
	require.Equal(t, "prefer", db.PostgresSslMode)
	require.Empty(t, db.PostgresSslRootCert)

	t.Setenv("DB_POSTGRES_SSL_MODE", "yes-please")
	var invalid Database
	require.NoError(t, envconfig.Process(t.Context(), &invalid))
	require.Error(t, validate.ValidOrError(invalid))
}
func TestValidateCors(t *testing.T) {
	tests := []struct {
		name    string
		origins []string
		wantErr bool
	}{
		{name: "allow all", origins: []string{"*"}},
		{name: "single origin", origins: []string{"https://app.example.com"}},
		{name: "several origins", origins: []string{"https://app.example.com", "http://localhost:3000"}},
		{name: "allow all mixed with an origin", origins: []string{"*", "https://app.example.com"}, wantErr: true},
		{name: "wildcard subdomain", origins: []string{"https://*.example.com"}, wantErr: true},
		{name: "wildcard suffix", origins: []string{"https://app.example.*"}, wantErr: true},
		{name: "unanchored regex", origins: []string{`/https://app\.example\.com/`}, wantErr: true},
		{name: "anchored regex", origins: []string{`/^https://app\.example\.com$/`}, wantErr: true},
		{name: "regex with flag", origins: []string{`/https://app\.example\.com/i`}, wantErr: true},
		{name: "one invalid among valid entries", origins: []string{"https://app.example.com", "https://*.example.com"}, wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := validateCors(&Cors{AllowOrigins: tt.origins}, constant.ConfigAuthModeBasicSingle)
			if tt.wantErr {
				require.Error(t, err)
				return
			}
			require.NoError(t, err)
		})
	}
}

func TestBasicAuthCredentialsValidation(t *testing.T) {
	tests := []struct {
		name        string
		credentials string
		wantErr     bool
	}{
		{name: "single entry", credentials: "alice|secret"},
		{name: "multiple entries", credentials: "alice|secret;bob|hunter2"},
		{name: "empty", credentials: "", wantErr: true},
		{name: "missing password", credentials: "alice|", wantErr: true},
		{name: "missing username", credentials: "|secret", wantErr: true},
		{name: "missing username and password", credentials: "|", wantErr: true},
		{name: "blank password", credentials: "alice| ", wantErr: true},
		{name: "blank username", credentials: " |secret", wantErr: true},
		{name: "one invalid among valid entries", credentials: "alice|secret;bob|", wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("AUTH_MODE", "basic_credentials")
			t.Setenv("BASIC_AUTH_CREDENTIALS", tt.credentials)

			var auth Auth
			require.NoError(t, envconfig.Process(t.Context(), &auth))

			err := validate.ValidOrError(auth)
			if tt.wantErr {
				require.Error(t, err)
				return
			}
			require.NoError(t, err)
		})
	}
}

func TestAuthModesWithoutCredentials(t *testing.T) {
	var auth Auth
	require.NoError(t, envconfig.Process(t.Context(), &auth))
	require.NoError(t, validate.ValidOrError(auth))

	t.Setenv("AUTH_MODE", "basic_single")
	t.Setenv("BASIC_AUTH_USER", "alice")
	t.Setenv("BASIC_AUTH_PASSWORD", "secret")
	auth = Auth{}
	require.NoError(t, envconfig.Process(t.Context(), &auth))
	require.NoError(t, validate.ValidOrError(auth))
}

func TestValidateCorsRejectsAllowAllWithoutAuthentication(t *testing.T) {
	require.Error(t, validateCors(&Cors{AllowOrigins: []string{"*"}}, constant.ConfigAuthModeNone))
	require.NoError(t, validateCors(&Cors{AllowOrigins: []string{"https://app.example.com"}}, constant.ConfigAuthModeNone))
	require.NoError(t, validateCors(&Cors{}, constant.ConfigAuthModeNone))
}

// TestListenDefaults pins that only an explicitly empty address, as set in the container image, listens on all interfaces.
func TestListenDefaults(t *testing.T) {
	var s Server
	var p Prometheus
	require.NoError(t, envconfig.Process(t.Context(), &s))
	require.NoError(t, envconfig.Process(t.Context(), &p))
	require.Equal(t, "127.0.0.1", s.Listen)
	require.Equal(t, "127.0.0.1", p.Listen)

	t.Setenv("SERVER_LISTEN", "")
	t.Setenv("PROMETHEUS_LISTEN", "")
	s, p = Server{}, Prometheus{}
	require.NoError(t, envconfig.Process(t.Context(), &s))
	require.NoError(t, envconfig.Process(t.Context(), &p))
	require.Empty(t, s.Listen)
	require.Empty(t, p.Listen)
}
