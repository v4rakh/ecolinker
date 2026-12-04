package config

import (
	"testing"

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
