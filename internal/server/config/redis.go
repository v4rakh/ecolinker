package config

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"fmt"
	"net"
	"os"
	"strconv"

	"git.myservermanager.com/varakh/ecolinker/internal/service_error"
	"github.com/redis/go-redis/v9"
)

// NewRedisClient creates and verifies a new Redis client connection.
//
// The client options are set directly rather than parsed from a redis:// DSN, so credentials need no URL
// escaping and can never reach a log through a parse error carrying the whole connection string.
func NewRedisClient(name string, lc *Lock) (*redis.Client, error) {
	if name == "" {
		return nil, service_error.ErrValidationNotBlank
	}
	if lc == nil {
		return nil, service_error.ErrValidationNotEmpty
	}

	options, err := redisOptions(name, lc)
	if err != nil {
		return nil, err
	}

	c := redis.NewClient(options)

	if err := c.Ping(context.Background()).Err(); err != nil {
		return nil, fmt.Errorf("failed to connect to REDIS: %w", err)
	}

	return c, nil
}

// redisOptions builds the client options, so that what reaches the client can be asserted without a server.
func redisOptions(name string, lc *Lock) (*redis.Options, error) {
	options := &redis.Options{
		Network:    "tcp",
		Addr:       net.JoinHostPort(lc.RedisHost, strconv.Itoa(lc.RedisPort)),
		Username:   lc.RedisUsername,
		Password:   lc.RedisPassword,
		DB:         lc.RedisDbName,
		ClientName: name,
	}

	if !lc.RedisTlsEnabled {
		return options, nil
	}

	tlsConfig, err := redisTlsConfig(lc)
	if err != nil {
		return nil, err
	}
	options.TLSConfig = tlsConfig

	return options, nil
}

// redisTlsConfig builds the TLS configuration for the Redis connection.
//
// Redis has no in-protocol upgrade: a connection is either TLS from its first byte or plaintext, so this
// cannot mirror the opportunistic Postgres default and stays opt-in. The server name is set from the
// configured host, because go-redis only derives one when the connection comes from a rediss:// URL.
func redisTlsConfig(lc *Lock) (*tls.Config, error) {
	config := &tls.Config{
		ServerName: lc.RedisHost,
		MinVersion: tls.VersionTLS12,
	}

	if lc.RedisTlsRootCert == "" {
		return config, nil
	}

	raw, err := os.ReadFile(lc.RedisTlsRootCert) //nolint:gosec // the path is operator configuration
	if err != nil {
		return nil, fmt.Errorf("LOCK_REDIS_TLS_ROOT_CERT %q cannot be read: %w", lc.RedisTlsRootCert, err)
	}

	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(raw) {
		return nil, fmt.Errorf("LOCK_REDIS_TLS_ROOT_CERT %q carries no PEM encoded certificate", lc.RedisTlsRootCert)
	}
	config.RootCAs = pool

	return config, nil
}
