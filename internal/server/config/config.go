package config

import (
	"context"
	"crypto/x509"
	"database/sql"
	"embed"
	"errors"
	"fmt"
	golog "log"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"

	"git.myservermanager.com/varakh/ecolinker/internal/server/constant"
	"git.myservermanager.com/varakh/ecolinker/internal/server/validate"
	"github.com/golang-migrate/migrate/v4"
	"github.com/golang-migrate/migrate/v4/database"
	migratepostgres "github.com/golang-migrate/migrate/v4/database/postgres"
	"github.com/golang-migrate/migrate/v4/source"
	"github.com/golang-migrate/migrate/v4/source/iofs"
	"github.com/rs/zerolog"
	"github.com/rs/zerolog/log"
	"github.com/sethvargo/go-envconfig/v2"
	zerologgorm "github.com/skynet2/zerolog-gorm"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

const (
	corsOriginAll = "*"

	// the two SSL modes which consult a root certificate, every other mode ignores one
	postgresSslModeVerifyCa   = "verify-ca"
	postgresSslModeVerifyFull = "verify-full"
)

// corsOriginRegex mirrors the pattern gin-contrib/cors uses to recognise a regular expression origin
var corsOriginRegex = regexp.MustCompile(`^/(.+)/[gimuy]?$`)

//go:embed migrations_postgres/*.sql
var migrationPostgresFS embed.FS

type Logging struct {
	Encoding              constant.ConfigLogEncoding    `env:"LOGGING_ENCODING,default=console"                   validate:"required,oneof=json console"`
	EncodingColorize      bool                          `env:"LOGGING_ENCODING_COLORIZE,default=false"`
	EncodingErrorKey      string                        `env:"LOGGING_ENCODING_ERROR_KEY,default=error"           validate:"required"`
	EncodingFileKey       string                        `env:"LOGGING_ENCODING_FILE_KEY,default=file"             validate:"required"`
	EncodingFuncKey       string                        `env:"LOGGING_ENCODING_FUNC_KEY,default=func"             validate:"required"`
	EncodingLevelKey      string                        `env:"LOGGING_ENCODING_LEVEL_KEY,default=level"           validate:"required"`
	EncodingMessageKey    string                        `env:"LOGGING_ENCODING_MESSAGE_KEY,default=msg"           validate:"required"`
	EncodingStacktraceKey string                        `env:"LOGGING_ENCODING_STACKTRACE_KEY,default=stacktrace" validate:"required"`
	EncodingTimeEncoder   constant.ConfigLogTimeEncoder `env:"LOGGING_ENCODING_TIME_ENCODER,default=rfc3339"      validate:"required,oneof=epoch epochmillis epochnanos iso8601 rfc3339 rfc3339nano"`
	EncodingTimeKey       string                        `env:"LOGGING_ENCODING_TIME_KEY,default=ts"               validate:"required"`
	Level                 string                        `env:"LOGGING_LEVEL,default=info"                         validate:"required,oneof=trace debug info warn error fatal panic disabled"`
	LevelRequests         string                        `env:"LOGGING_LEVEL_REQUESTS,default=disabled"            validate:"required,oneof=trace debug info warn error fatal panic disabled"`
}

type App struct {
	TimeZone    string `env:"TZ,default=Etc/UTC"        validate:"required"`
	Development bool   `env:"DEVELOPMENT,default=false"`
}

type Auth struct {
	AuthMethod           constant.ConfigAuthMode `env:"AUTH_MODE,default=none"                         validate:"required,oneof=none basic_single basic_credentials"`
	BasicAuthUser        string                  `env:"BASIC_AUTH_USER"                                validate:"required_if=AuthMethod basic_single"`
	BasicAuthPassword    string                  `env:"BASIC_AUTH_PASSWORD"                            validate:"required_if=AuthMethod basic_single"`
	BasicAuthCredentials map[string]string       `env:"BASIC_AUTH_CREDENTIALS,separator=|,delimiter=;" validate:"required_if=AuthMethod basic_credentials,dive,keys,required,endkeys,required"`
}

type EcoFlow struct {
	URL                      string        `env:"ECOFLOW_URL,default=https://api-e.ecoflow.com"  validate:"required"`
	AccessKey                string        `env:"ECOFLOW_ACCESS_KEY,required"                    validate:"required"`
	SecretKey                string        `env:"ECOFLOW_SECRET_KEY,required"                    validate:"required"`
	MqttEnabled              bool          `env:"ECOFLOW_MQTT_ENABLED,default=true"`
	MqttMaxReconnectInterval time.Duration `env:"ECOFLOW_MQTT_MAX_RECONNECT_INTERVAL,default=1h" validate:"gte=0"`
	MqttWaitDisconnect       uint          `env:"ECOFLOW_MQTT_WAIT_DISCONNECT,default=1000"      validate:"numeric,gte=0"`
	MqttDebugMessages        bool          `env:"ECOFLOW_MQTT_DEBUG_MESSAGES,default=false"`
}

type MqttForward struct {
	Enabled              bool          `env:"MQTT_FORWARD_ENABLED,default=false"`
	Protocol             string        `env:"MQTT_FORWARD_PROTOCOL,default=tcp"              validate:"required_if=Enabled true,oneof=tcp ssl ws mqtts"`
	Host                 string        `env:"MQTT_FORWARD_HOST"                              validate:"required_if=Enabled true"`
	Port                 int           `env:"MQTT_FORWARD_PORT,default=1883"                 validate:"required_if=Enabled true,gte=1"`
	MaxReconnectInterval time.Duration `env:"MQTT_FORWARD_MAX_RECONNECT_INTERVAL,default=1h" validate:"gte=0"`
	WaitDisconnect       uint          `env:"MQTT_FORWARD_WAIT_DISCONNECT,default=1000"      validate:"numeric,gte=0"`
	Username             string        `env:"MQTT_FORWARD_USERNAME"`
	Password             string        `env:"MQTT_FORWARD_PASSWORD"`
}

type Server struct {
	Port              int           `env:"SERVER_PORT,default=8080"               validate:"gte=1"`
	Listen            string        `env:"SERVER_LISTEN,default=127.0.0.1"`
	AllowedHosts      []string      `env:"SERVER_ALLOWED_HOSTS"`
	MaxBodySize       int64         `env:"SERVER_MAX_BODY_SIZE,default=5242880"   validate:"gte=1"`
	BasePath          string        `env:"SERVER_BASE_PATH,default=/"             validate:"required"`
	TlsEnabled        bool          `env:"SERVER_TLS_ENABLED,default=false"`
	TlsCertPath       string        `env:"SERVER_TLS_CERT_PATH"`
	TlsKeyPath        string        `env:"SERVER_TLS_KEY_PATH"`
	Timeout           time.Duration `env:"SERVER_TIMEOUT,default=10s"             validate:"gte=0"`
	ReadHeaderTimeout time.Duration `env:"SERVER_READ_HEADER_TIMEOUT,default=30s" validate:"gte=0"`
}

type Cors struct {
	AllowCredentials bool     `env:"CORS_ALLOW_CREDENTIALS,default=true"`
	AllowOrigins     []string `env:"CORS_ALLOW_ORIGINS"`
	AllowMethods     []string `env:"CORS_ALLOW_METHODS,default=HEAD,GET,POST,PUT,PATCH,DELETE,OPTIONS"`
	AllowHeaders     []string `env:"CORS_ALLOW_HEADERS,default=Authorization,Content-Type"`
	ExposeHeaders    []string `env:"CORS_EXPOSE_HEADERS,default=*"`
}

type Database struct {
	Type                  constant.ConfigDatabaseType `env:"DB_TYPE,default=postgres"                 validate:"required,oneof=postgres"`
	MigrationEnabled      bool                        `env:"DB_MIGRATION_ENABLED,default=true"`
	PostgresHost          string                      `env:"DB_POSTGRES_HOST,default=localhost"       validate:"required_if=Type postgres"`
	PostgresPort          int                         `env:"DB_POSTGRES_PORT,default=5432"            validate:"required_if=Type postgres"`
	PostgresName          string                      `env:"DB_POSTGRES_NAME"                         validate:"required_if=Type postgres"`
	PostgresTimeZone      string                      `env:"DB_POSTGRES_TZ,default=Etc/UTC"           validate:"required_if=Type postgres"`
	PostgresUser          string                      `env:"DB_POSTGRES_USER"                         validate:"required_if=Type postgres"`
	PostgresPassword      string                      `env:"DB_POSTGRES_PASSWORD"                     validate:"required_if=Type postgres"`
	PostgresSslMode       string                      `env:"DB_POSTGRES_SSL_MODE,default=prefer"      validate:"required_if=Type postgres,oneof=disable allow prefer require verify-ca verify-full"`
	PostgresSslRootCert   string                      `env:"DB_POSTGRES_SSL_ROOT_CERT"`
	PostgresSlowThreshold time.Duration               `env:"DB_POSTGRES_SLOW_THRESHOLD,default=500ms" validate:"gte=0"`
}

type Lock struct {
	RedisEnabled        bool          `env:"LOCK_REDIS_ENABLED,default=false"`
	RedisHost           string        `env:"LOCK_REDIS_HOST,default=localhost"        validate:"required_if=RedisEnabled true"`
	RedisPort           int           `env:"LOCK_REDIS_PORT,default=6379"             validate:"required_if=RedisEnabled true,numeric,gte=1"`
	RedisDbName         int           `env:"LOCK_REDIS_DB_NAME,default=0"             validate:"numeric,gte=0"`
	RedisUsername       string        `env:"LOCK_REDIS_USERNAME"`
	RedisPassword       string        `env:"LOCK_REDIS_PASSWORD"`
	RedisTlsEnabled     bool          `env:"LOCK_REDIS_TLS_ENABLED,default=false"`
	RedisTlsRootCert    string        `env:"LOCK_REDIS_TLS_ROOT_CERT"`
	RedisTaskTries      int           `env:"LOCK_REDIS_TASK_LOCK_TRIES,default=1"     validate:"required_if=RedisEnabled true,numeric,gte=1"`
	RedisTaskLockAtMost time.Duration `env:"LOCK_REDIS_TASK_LOCK_AT_MOST,default=30s" validate:"required_if=RedisEnabled true,gte=0"`
	RedisTaskRetryDelay time.Duration `env:"LOCK_REDIS_TASK_RETRY_DELAY,default=5s"   validate:"required_if=RedisEnabled true,gte=0"`
}

type Prometheus struct {
	Enabled            bool          `env:"PROMETHEUS_ENABLED,default=true"`
	Port               int           `env:"PROMETHEUS_PORT,default=8080"                  validate:"required_if=Enabled true,gte=1"`
	Listen             string        `env:"PROMETHEUS_LISTEN,default=127.0.0.1"`
	BasePath           string        `env:"PROMETHEUS_BASE_PATH,default=/"                validate:"required_if=Enabled true"`
	Path               string        `env:"PROMETHEUS_METRICS_PATH,default=/metrics"      validate:"required_if=Enabled true"`
	SecureTokenEnabled bool          `env:"PROMETHEUS_SECURE_TOKEN_ENABLED,default=false"`
	SecureToken        string        `env:"PROMETHEUS_SECURE_TOKEN"                       validate:"required_if=Enabled true SecureTokenEnabled true"`
	RefreshInterval    time.Duration `env:"PROMETHEUS_REFRESH_INTERVAL,default=30s"       validate:"required,gte=0"`
}

type Configuration struct {
	App         *App
	Auth        *Auth
	Cors        *Cors
	Database    *Database
	EcoFlow     *EcoFlow
	Lock        *Lock
	Logging     *Logging
	MqttForward *MqttForward
	Prometheus  *Prometheus
	Server      *Server
}

func LoadFromEnvironment(ctx context.Context) (*Configuration, *gorm.DB) {
	var err error

	// bootstrap logging (configured independently and required before any other action)
	var lc Logging
	if err = envconfig.Process(ctx, &lc); err != nil {
		golog.Fatalf("Cannot load logging configuration from environment. Reason: %v", err)
	}
	if err = validate.ValidOrError(lc); err != nil {
		golog.Fatalf("Cannot validate logging configuration. Reason: %s", err)
	}

	configureLogger(&lc)

	// load configuration and validate from environment
	var c Configuration
	if err = envconfig.Process(ctx, &c); err != nil {
		log.Fatal().Err(err).Msg("Cannot load configuration from environment")
	}
	if err = validate.ValidOrError(c); err != nil {
		log.Fatal().Err(err).Msg("Cannot validate configuration")
	}

	if err = validateCors(c.Cors, c.Auth.AuthMethod); err != nil {
		log.Fatal().Err(err).Msg("Cannot validate CORS configuration")
	}

	if err = validateDatabase(c.Database); err != nil {
		log.Fatal().Err(err).Msg("Cannot validate database configuration")
	}

	if err = validateLock(c.Lock); err != nil {
		log.Fatal().Err(err).Msg("Cannot validate lock configuration")
	}

	var db *gorm.DB
	var migrationDriver database.Driver
	var migrationDatabaseName string
	var migrationFS source.Driver

	log.Info().Msgf("Using database type '%s'", c.Database.Type)

	if constant.ConfigDatabaseTypePostgres == c.Database.Type {
		migrationDatabaseName = c.Database.PostgresName

		dsn := postgresDsn(c.Database)

		gormLog := zerologgorm.NewLogger(
			zerologgorm.WithDefaultLogLevel(zerolog.DebugLevel),
			zerologgorm.WithSlowThreshold(c.Database.PostgresSlowThreshold),
			zerologgorm.WithLogParams(),
			zerologgorm.WithIgnoreNotFoundError(),
		)

		if db, err = gorm.Open(postgres.Open(dsn), &gorm.Config{Logger: gormLog}); err != nil {
			log.Fatal().Err(err).Msg("Could not setup database")
		}

		var sqlDb *sql.DB
		if sqlDb, err = db.DB(); err != nil {
			log.Fatal().Err(err).Msg("Could not retrieve database")
		}

		if err = sqlDb.PingContext(context.Background()); err != nil {
			log.Fatal().Err(err).Msg("Could not connect to database")
		}

		if migrationDriver, err = migratepostgres.WithInstance(sqlDb, &migratepostgres.Config{}); err != nil {
			log.Fatal().Err(err).Msg("Could not create migration driver")
		}

		if migrationFS, err = iofs.New(migrationPostgresFS, "migrations_postgres"); err != nil {
			log.Fatal().Err(err).Msg("Could not create migration source")
		}
	}

	if db == nil {
		log.Fatal().Msg("Could not setup database")
	}

	if !c.Database.MigrationEnabled {
		log.Warn().Msg("Database schema migration is disabled and not executed automatically. Make sure to run them manually, otherwise the application might misbehave. You can safely ignore this warning if application is started in high availability mode and you're sure necessary database schema already exists.")
	} else {
		var migrator *migrate.Migrate
		if migrator, err = migrate.NewWithInstance("iofs", migrationFS, migrationDatabaseName, migrationDriver); err != nil {
			log.Fatal().Err(err).Msg("Could not create database migration instance")
		}

		var migrationVersion uint
		var migrationVersionDirty bool
		if migrationVersion, migrationVersionDirty, err = migrator.Version(); err != nil {
			if errors.Is(err, migrate.ErrNilVersion) {
				log.Info().Msg("Database migration schema is uninitialized")
			} else {
				log.Fatal().Err(err).Msg("Could not retrieve database migration version")
			}
		} else {
			log.Info().Msgf("Previous database migration version is '%d' (dirty '%v')", migrationVersion, migrationVersionDirty)
		}

		log.Info().Msg("Applying necessary database migration steps...")
		if err = migrator.Up(); err != nil {
			if errors.Is(err, migrate.ErrNoChange) {
				log.Info().Msg("No database schema changes detected")
			} else {
				log.Fatal().Err(err).Msg("Could not migrate database schema")
			}
		}

		log.Info().Msg("Applied all necessary database migration steps successfully")
	}

	log.Info().Msgf("Configuration: App %+v", c.App)
	log.Info().Msg("Configuration: Auth ***REDACTED***")
	log.Info().Msgf("Configuration: Cors %+v", c.Cors)
	log.Info().Msg("Configuration: Database ***REDACTED***")
	log.Info().Msg("Configuration: EcoFlow ***REDACTED***")
	log.Info().Msg("Configuration: Lock ***REDACTED***")
	log.Info().Msgf("Configuration: Logging %+v", lc)
	log.Info().Msg("Configuration: Prometheus ***REDACTED***")
	log.Info().Msg("Configuration: MqttForward ***REDACTED***")
	log.Info().Msgf("Configuration: Server %+v", c.Server)

	return &c, db
}

// validateCertificateFile rejects a root certificate path which would fail in the handshake rather than at
// startup, where the reason is still attributable to the setting which carries it.
func validateCertificateFile(env string, path string) error {
	info, err := os.Stat(path)
	if err != nil {
		return fmt.Errorf("%s %q cannot be read: %w", env, path, err)
	}
	if info.IsDir() {
		return fmt.Errorf("%s %q is a directory, expected a PEM encoded certificate file", env, path)
	}

	raw, err := os.ReadFile(path) //nolint:gosec // the path is operator configuration
	if err != nil {
		return fmt.Errorf("%s %q cannot be read: %w", env, path, err)
	}
	if !x509.NewCertPool().AppendCertsFromPEM(raw) {
		return fmt.Errorf("%s %q carries no PEM encoded certificate", env, path)
	}

	return nil
}

// validateDatabase rejects an SSL configuration which does not mean what it says. A root certificate is
// only consulted in the two verify modes, and a path which cannot be read or carries no certificate would
// otherwise surface as an opaque handshake failure on the first connection.
func validateDatabase(c *Database) error {
	if constant.ConfigDatabaseTypePostgres != c.Type {
		return nil
	}

	// the time zone is the one DSN value which cannot be quoted, and the driver resolves it with LoadLocation
	if _, err := time.LoadLocation(c.PostgresTimeZone); err != nil {
		return fmt.Errorf("DB_POSTGRES_TZ %q is not a known time zone: %w", c.PostgresTimeZone, err)
	}

	if c.PostgresSslRootCert == "" {
		return nil
	}

	if c.PostgresSslMode != postgresSslModeVerifyCa && c.PostgresSslMode != postgresSslModeVerifyFull {
		return fmt.Errorf("DB_POSTGRES_SSL_ROOT_CERT is only consulted with DB_POSTGRES_SSL_MODE %q or %q, not %q", postgresSslModeVerifyCa, postgresSslModeVerifyFull, c.PostgresSslMode)
	}

	return validateCertificateFile("DB_POSTGRES_SSL_ROOT_CERT", c.PostgresSslRootCert)
}

// quotePostgresDsnValue quotes a value for the keyword form, so that one holding a space cannot truncate the
// string and one shaped like a keyword cannot set the parameters after it, since a later keyword wins.
func quotePostgresDsnValue(value string) string {
	escaped := strings.ReplaceAll(value, `\`, `\\`)
	escaped = strings.ReplaceAll(escaped, `'`, `\'`)

	return `'` + escaped + `'`
}

// postgresDsn builds the connection string in the keyword form with every value quoted.
//
// A URL is the tidier shape but cannot be used: gorm.io/driver/postgres reads the time zone straight out of
// the DSN with a regular expression and passes it to time.LoadLocation without decoding it, so a percent
// encoded separator reaches Postgres verbatim and the connection fails. The time zone is therefore the one
// value left literal, which is safe because validateDatabase rejects one LoadLocation cannot resolve.
func postgresDsn(c *Database) string {
	settings := []string{
		"host=" + quotePostgresDsnValue(c.PostgresHost),
		"port=" + strconv.Itoa(c.PostgresPort),
		"user=" + quotePostgresDsnValue(c.PostgresUser),
		"password=" + quotePostgresDsnValue(c.PostgresPassword),
		"dbname=" + quotePostgresDsnValue(c.PostgresName),
		"sslmode=" + quotePostgresDsnValue(c.PostgresSslMode),
	}

	if c.PostgresSslRootCert != "" {
		settings = append(settings, "sslrootcert="+quotePostgresDsnValue(c.PostgresSslRootCert))
	}

	return strings.Join(append(settings, "TimeZone="+c.PostgresTimeZone), " ")
}

// validateLock rejects a Redis TLS configuration which does not mean what it says. Redis has no in-protocol
// upgrade, so a root certificate without TLS enabled is never consulted.
func validateLock(c *Lock) error {
	if c.RedisTlsRootCert == "" {
		return nil
	}

	if !c.RedisTlsEnabled {
		return errors.New("LOCK_REDIS_TLS_ROOT_CERT is only consulted with LOCK_REDIS_TLS_ENABLED=true")
	}

	return validateCertificateFile("LOCK_REDIS_TLS_ROOT_CERT", c.RedisTlsRootCert)
}

// validateCors rejects origin lists which do not mean what they appear to mean. gin-contrib/cors turns
// any "*" entry into allow-all, matches a slash-delimited entry as an UNANCHORED regular expression, and
// ignores a "*" inside an entry entirely unless AllowWildcard is set, which ecolinker does not set.
func validateCors(c *Cors, authMethod constant.ConfigAuthMode) error {
	for _, origin := range c.AllowOrigins {
		if origin == corsOriginAll {
			if len(c.AllowOrigins) > 1 {
				return fmt.Errorf("'%s' in CORS_ALLOW_ORIGINS allows every origin and cannot be combined with other entries", corsOriginAll)
			}
			if authMethod == constant.ConfigAuthModeNone {
				return fmt.Errorf("'%s' in CORS_ALLOW_ORIGINS gives every website access without authentication, set AUTH_MODE or list every origin in full", corsOriginAll)
			}
			continue
		}

		if strings.Contains(origin, corsOriginAll) {
			return fmt.Errorf("origin '%s' in CORS_ALLOW_ORIGINS matches nothing because wildcard origins are not supported, list every origin in full", origin)
		}

		if corsOriginRegex.MatchString(origin) {
			return fmt.Errorf("origin '%s' in CORS_ALLOW_ORIGINS is a regular expression and is matched unanchored, so it also matches any origin merely containing it, list every origin in full", origin)
		}
	}

	return nil
}

func configureLogger(cfg *Logging) {
	var level zerolog.Level
	var err error
	if level, err = zerolog.ParseLevel(cfg.Level); err != nil {
		golog.Fatalf("Cannot parse logging level: %v", err)
	}
	zerolog.SetGlobalLevel(level)

	zerolog.CallerFieldName = cfg.EncodingFuncKey
	zerolog.ErrorFieldName = cfg.EncodingErrorKey
	zerolog.ErrorStackFieldName = cfg.EncodingStacktraceKey
	zerolog.LevelFieldName = cfg.EncodingLevelKey
	zerolog.MessageFieldName = cfg.EncodingMessageKey
	zerolog.TimestampFieldName = cfg.EncodingTimeKey

	var timeEncoders = map[constant.ConfigLogTimeEncoder]string{
		constant.ConfigLogTimeEncoderEpoch:       zerolog.TimeFormatUnix,
		constant.ConfigLogTimeEncoderEpochmillis: zerolog.TimeFormatUnixMs,
		constant.ConfigLogTimeEncoderEpochnanos:  zerolog.TimeFormatUnixNano,
		constant.ConfigLogTimeEncoderIso8601:     "2006-01-02T15:04:05-0700",
		constant.ConfigLogTimeEncoderRfc3339:     time.RFC3339,
		constant.ConfigLogTimeEncoderRfc3339nano: time.RFC3339Nano,
	}
	if enc, ok := timeEncoders[cfg.EncodingTimeEncoder]; ok {
		zerolog.TimeFieldFormat = enc
	}

	if constant.ConfigLogEncodingJson == cfg.Encoding {
		log.Logger = zerolog.New(os.Stdout).With().Timestamp().Caller().Logger()
	} else {
		log.Logger = zerolog.New(zerolog.ConsoleWriter{Out: os.Stdout, TimeFormat: zerolog.TimeFieldFormat, NoColor: !cfg.EncodingColorize}).With().Timestamp().Caller().Logger()
	}
}
