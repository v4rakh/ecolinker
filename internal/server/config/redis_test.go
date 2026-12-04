package config

import (
	"crypto/tls"
	"os"
	"path/filepath"
	"testing"

	"github.com/sethvargo/go-envconfig/v2"
	"github.com/stretchr/testify/require"
)

// testRedisPassword holds the characters that break URL parsing, which is how the previous DSN based
// construction ended up reporting the whole connection string - credentials included - in its error.
const (
	testRedisUsername = "redis-user"
	testRedisPassword = "p@ss/word?with#specials"
)

func TestNewRedisClient(t *testing.T) {
	// nothing listens on port 1, so the ping is refused immediately rather than waiting for a timeout
	newLock := func() *Lock {
		return &Lock{
			RedisHost:     "127.0.0.1",
			RedisPort:     1,
			RedisDbName:   0,
			RedisUsername: testRedisUsername,
			RedisPassword: testRedisPassword,
		}
	}

	t.Run("blank name", func(t *testing.T) {
		_, err := NewRedisClient("", newLock())
		require.Error(t, err)
	})

	t.Run("missing configuration", func(t *testing.T) {
		_, err := NewRedisClient("ecolinker-test", nil)
		require.Error(t, err)
	})

	t.Run("unreachable server never reports the credentials", func(t *testing.T) {
		_, err := NewRedisClient("ecolinker-test", newLock())

		require.Error(t, err)
		require.Contains(t, err.Error(), "failed to connect to REDIS")
		require.NotContains(t, err.Error(), testRedisPassword)
		require.NotContains(t, err.Error(), testRedisUsername)
		require.NotContains(t, err.Error(), "redis://")
	})

	t.Run("credentials with URL significant characters are accepted", func(t *testing.T) {
		// the DSN form could not represent these without escaping; direct options take them verbatim
		_, err := NewRedisClient("ecolinker-test", newLock())

		require.Error(t, err)
		require.NotContains(t, err.Error(), "parse")
	})
}

func TestRedisTlsConfig(t *testing.T) {
	certPath := writeCert(t)

	t.Run("without a root certificate the system trust store is used", func(t *testing.T) {
		config, err := redisTlsConfig(&Lock{RedisHost: "redis.example.com", RedisTlsEnabled: true})

		require.NoError(t, err)
		require.Equal(t, "redis.example.com", config.ServerName, "go-redis only derives a server name from a rediss:// URL")
		require.Equal(t, uint16(tls.VersionTLS12), config.MinVersion)
		require.False(t, config.InsecureSkipVerify)
		require.Nil(t, config.RootCAs)
	})

	t.Run("with a root certificate", func(t *testing.T) {
		config, err := redisTlsConfig(&Lock{RedisHost: "redis.example.com", RedisTlsEnabled: true, RedisTlsRootCert: certPath})

		require.NoError(t, err)
		require.NotNil(t, config.RootCAs)
		require.False(t, config.InsecureSkipVerify)
	})

	t.Run("root certificate which does not exist", func(t *testing.T) {
		_, err := redisTlsConfig(&Lock{RedisHost: "redis.example.com", RedisTlsEnabled: true, RedisTlsRootCert: filepath.Join(t.TempDir(), "absent.crt")})

		require.ErrorContains(t, err, "cannot be read")
	})

	t.Run("root certificate without a certificate", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "junk.crt")
		require.NoError(t, os.WriteFile(path, []byte("not a certificate"), 0o600))

		_, err := redisTlsConfig(&Lock{RedisHost: "redis.example.com", RedisTlsEnabled: true, RedisTlsRootCert: path})

		require.ErrorContains(t, err, "carries no PEM encoded certificate")
	})
}

// TestTlsStaysOffUnlessEnabled pins that a plain connection is still the default, since Redis cannot
// negotiate TLS within the protocol and enabling it would break every existing deployment.
func TestTlsStaysOffUnlessEnabled(t *testing.T) {
	var lc Lock
	require.NoError(t, envconfig.Process(t.Context(), &lc))
	require.False(t, lc.RedisTlsEnabled)
	require.Empty(t, lc.RedisTlsRootCert)
}

func TestValidateLock(t *testing.T) {
	certPath := writeCert(t)

	tests := []struct {
		name       string
		tlsEnabled bool
		rootCert   string
		wantErr    string
	}{
		{name: "tls off", tlsEnabled: false},
		{name: "tls on without a root certificate", tlsEnabled: true},
		{name: "tls on with a root certificate", tlsEnabled: true, rootCert: certPath},
		{name: "root certificate without tls", tlsEnabled: false, rootCert: certPath, wantErr: "only consulted"},
		{name: "root certificate which does not exist", tlsEnabled: true, rootCert: filepath.Join(t.TempDir(), "absent.crt"), wantErr: "cannot be read"},
		{name: "root certificate which is a directory", tlsEnabled: true, rootCert: t.TempDir(), wantErr: "is a directory"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := validateLock(&Lock{RedisTlsEnabled: tt.tlsEnabled, RedisTlsRootCert: tt.rootCert})

			if tt.wantErr != "" {
				require.ErrorContains(t, err, tt.wantErr)
				return
			}
			require.NoError(t, err)
		})
	}
}

// TestRedisOptionsCarryTls pins that the TLS configuration reaches the client, and that nothing is negotiated
// where it is off. The connection is plaintext by default, so this is the line which turns it on.
func TestRedisOptionsCarryTls(t *testing.T) {
	newLock := func(tlsEnabled bool) *Lock {
		return &Lock{RedisHost: "redis.example.com", RedisPort: 6379, RedisTlsEnabled: tlsEnabled}
	}

	options, err := redisOptions("ecolinker-test", newLock(false))
	require.NoError(t, err)
	require.Nil(t, options.TLSConfig, "a plain connection must not negotiate TLS")
	require.Equal(t, "redis.example.com:6379", options.Addr)

	options, err = redisOptions("ecolinker-test", newLock(true))
	require.NoError(t, err)
	require.NotNil(t, options.TLSConfig, "LOCK_REDIS_TLS_ENABLED must reach the client")
	require.Equal(t, "redis.example.com", options.TLSConfig.ServerName)
}
