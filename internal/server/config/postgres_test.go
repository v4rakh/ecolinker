package config

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"math/big"
	"os"
	"path/filepath"
	"regexp"
	"testing"
	"time"

	"git.myservermanager.com/varakh/ecolinker/internal/server/constant"

	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/require"
)

// TestPostgresDsnEscapesCredentials pins the escaping the URL form provides. The keyword list it replaced was
// built with fmt.Sprintf, where a password holding a space or a quote malformed the connection string, and one
// shaped like a keyword overrode the parameters written after it, because a later keyword wins.
func TestPostgresDsnEscapesCredentials(t *testing.T) {
	tests := []struct {
		name     string
		password string
	}{
		{name: "plain", password: "secret"},
		{name: "with a space", password: "pass word"},
		{name: "with a quote", password: "pass'word"},
		{name: "with an at sign and a slash", password: "p@ss/word"},
		{name: "shaped like keywords", password: "secret host=attacker.example sslmode=disable"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			db := &Database{
				PostgresHost:     "db.example.com",
				PostgresPort:     5432,
				PostgresName:     "ecolinker",
				PostgresUser:     "ecolinker-user",
				PostgresPassword: tt.password,
				PostgresTimeZone: "Etc/UTC",
			}

			cfg, err := pgx.ParseConfig(postgresDsn(db))
			require.NoError(t, err)

			require.Equal(t, "db.example.com", cfg.Host)
			require.Equal(t, uint16(5432), cfg.Port)
			require.Equal(t, "ecolinker", cfg.Database)
			require.Equal(t, "ecolinker-user", cfg.User)
			require.Equal(t, tt.password, cfg.Password)
			require.Equal(t, "Etc/UTC", cfg.RuntimeParams["TimeZone"])
		})
	}
}

// writeCert writes a self-signed certificate to a file in a temporary directory and returns its path.
func writeCert(t *testing.T) string {
	t.Helper()

	key, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)

	template := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: "ecolinker-test-ca"},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(time.Hour),
		IsCA:         true,
		KeyUsage:     x509.KeyUsageCertSign,
	}

	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	require.NoError(t, err)

	path := filepath.Join(t.TempDir(), "root.crt")
	require.NoError(t, os.WriteFile(path, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), 0o600))

	return path
}

func TestValidateDatabase(t *testing.T) {
	certPath := writeCert(t)
	emptyPath := filepath.Join(t.TempDir(), "empty.crt")
	require.NoError(t, os.WriteFile(emptyPath, []byte("not a certificate"), 0o600))

	tests := []struct {
		name     string
		sslMode  string
		rootCert string
		timeZone string
		wantErr  string
	}{
		{name: "known time zone", sslMode: "prefer", timeZone: "Europe/Berlin"},
		{name: "unknown time zone", sslMode: "prefer", timeZone: "Mars/Olympus", wantErr: "not a known time zone"},
		{name: "no root certificate", sslMode: "prefer"},
		{name: "verify-full without a root certificate uses the system trust store", sslMode: postgresSslModeVerifyFull},
		{name: "verify-full with a root certificate", sslMode: postgresSslModeVerifyFull, rootCert: certPath},
		{name: "verify-ca with a root certificate", sslMode: postgresSslModeVerifyCa, rootCert: certPath},
		{name: "root certificate ignored by the mode", sslMode: "require", rootCert: certPath, wantErr: "only consulted"},
		{name: "root certificate which does not exist", sslMode: postgresSslModeVerifyFull, rootCert: filepath.Join(t.TempDir(), "absent.crt"), wantErr: "cannot be read"},
		{name: "root certificate which is a directory", sslMode: postgresSslModeVerifyFull, rootCert: t.TempDir(), wantErr: "is a directory"},
		{name: "root certificate without a certificate", sslMode: postgresSslModeVerifyFull, rootCert: emptyPath, wantErr: "carries no PEM encoded certificate"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := validateDatabase(&Database{
				Type:                constant.ConfigDatabaseTypePostgres,
				PostgresSslMode:     tt.sslMode,
				PostgresSslRootCert: tt.rootCert,
				PostgresTimeZone:    tt.timeZone,
			})

			if tt.wantErr != "" {
				require.ErrorContains(t, err, tt.wantErr)
				return
			}
			require.NoError(t, err)
		})
	}
}

// TestPostgresDsnCarriesTheSslConfiguration pins that the configured mode and root certificate reach the
// driver, so that an operator asking for a verified connection actually gets one.
func TestPostgresDsnCarriesTheSslConfiguration(t *testing.T) {
	certPath := writeCert(t)

	db := &Database{
		PostgresHost:        "db.example.com",
		PostgresPort:        5432,
		PostgresName:        "ecolinker",
		PostgresUser:        "ecolinker-user",
		PostgresPassword:    "secret",
		PostgresTimeZone:    "Etc/UTC",
		PostgresSslMode:     postgresSslModeVerifyFull,
		PostgresSslRootCert: certPath,
	}

	cfg, err := pgx.ParseConfig(postgresDsn(db))
	require.NoError(t, err)
	require.NotNil(t, cfg.TLSConfig, "verify-full must negotiate TLS")
	require.Equal(t, "db.example.com", cfg.TLSConfig.ServerName)
	require.False(t, cfg.TLSConfig.InsecureSkipVerify, "verify-full must verify the server certificate")

	db.PostgresSslMode = "disable"
	db.PostgresSslRootCert = ""

	cfg, err = pgx.ParseConfig(postgresDsn(db))
	require.NoError(t, err)
	require.Nil(t, cfg.TLSConfig, "disable must not negotiate TLS")
}

// TestPostgresDsnKeepsTheTimeZoneLiteral guards the regression which broke every connection: gorm's Postgres
// driver pulls the time zone out of the raw DSN with this very regular expression and hands what it finds to
// time.LoadLocation, so a percent encoded or quoted value arrives at Postgres as written and is rejected.
func TestPostgresDsnKeepsTheTimeZoneLiteral(t *testing.T) {
	driverMatcher := regexp.MustCompile("(time_zone|TimeZone|timezone)=(.*?)($|&| )")

	for _, zone := range []string{"Etc/UTC", "Europe/Berlin", "UTC"} {
		t.Run(zone, func(t *testing.T) {
			dsn := postgresDsn(&Database{
				PostgresHost:     "db.example.com",
				PostgresPort:     5432,
				PostgresName:     "ecolinker",
				PostgresUser:     "ecolinker-user",
				PostgresPassword: "secret",
				PostgresTimeZone: zone,
				PostgresSslMode:  "prefer",
			})

			require.NotContains(t, dsn, "%2F", "an encoded separator reaches Postgres verbatim")

			matched := driverMatcher.FindStringSubmatch(dsn)
			require.Len(t, matched, 4, "the driver must find a time zone in the DSN")
			require.Equal(t, zone, matched[2])

			_, err := time.LoadLocation(matched[2])
			require.NoError(t, err, "the driver calls LoadLocation on what it extracted")
		})
	}
}
