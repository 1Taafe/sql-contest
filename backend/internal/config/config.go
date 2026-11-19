// Package config reads the application settings from environment variables.
package config

import (
	"os"
	"strconv"
	"time"
)

type Config struct {
	ListenAddr     string
	AppDatabaseURL string
	AppDBMaxConns  int

	// Sandbox DBMS used to run participants' queries. An empty admin URL disables the DBMS.
	PGSandboxAdminURL    string
	PGReaderUser         string
	PGReaderPassword     string
	PGWriterUser         string // prefix of the roles running scripts of control works
	OracleAdminURL       string
	OracleReaderUser     string
	OracleReaderPassword string

	SandboxMaxConns int           // concurrent queries per DBMS
	QueryTimeout    time.Duration // limit for a single participant query
	MaxRows         int           // rows read from a query result
	ScriptSlots     int           // copies of each schema: scripts running at the same time per DBMS
	ScriptTimeout   time.Duration // limit for a whole participant script

	RunInterval    time.Duration // min pause between "run" requests of one user
	SubmitInterval time.Duration // min pause between submissions of one user

	SessionTTL        time.Duration
	CookieSecure      bool
	TrustProxy        bool
	EmailVerification bool
	PublicURL         string

	// Sign-in with Google. Empty values disable the feature (the button is hidden).
	GoogleClientID     string
	GoogleClientSecret string
}

func Load() *Config {
	return &Config{
		ListenAddr:           str("LISTEN_ADDR", ":8080"),
		AppDatabaseURL:       str("APP_DATABASE_URL", "postgres://contest:contest@localhost:5432/contest_app"),
		AppDBMaxConns:        num("APP_DB_MAX_CONNS", 10),
		PGSandboxAdminURL:    str("PG_SANDBOX_ADMIN_URL", ""),
		PGReaderUser:         str("PG_SANDBOX_READER_USER", "contest_reader"),
		PGReaderPassword:     str("PG_SANDBOX_READER_PASSWORD", "contest_reader"),
		PGWriterUser:         str("PG_SANDBOX_WRITER_USER", "contest_writer"),
		OracleAdminURL:       str("ORACLE_ADMIN_URL", ""),
		OracleReaderUser:     str("ORACLE_READER_USER", "CONTEST_READER"),
		OracleReaderPassword: str("ORACLE_READER_PASSWORD", "ContestReader1"),
		SandboxMaxConns:      num("SANDBOX_MAX_CONNS", 8),
		QueryTimeout:         dur("QUERY_TIMEOUT", 5*time.Second),
		MaxRows:              num("MAX_ROWS", 1000),
		ScriptSlots:          num("SANDBOX_SCRIPT_SLOTS", 4),
		ScriptTimeout:        dur("SCRIPT_TIMEOUT", 15*time.Second),
		RunInterval:          dur("RUN_INTERVAL", 2*time.Second),
		SubmitInterval:       dur("SUBMIT_INTERVAL", 5*time.Second),
		SessionTTL:           dur("SESSION_TTL", 14*24*time.Hour),
		CookieSecure:         boolean("COOKIE_SECURE", false),
		TrustProxy:           boolean("TRUST_PROXY", false),
		EmailVerification:    boolean("EMAIL_VERIFICATION", false),
		PublicURL:            str("PUBLIC_URL", "http://localhost:8080"),
		GoogleClientID:       str("GOOGLE_CLIENT_ID", ""),
		GoogleClientSecret:   str("GOOGLE_CLIENT_SECRET", ""),
	}
}

func str(key, def string) string {
	if v, ok := os.LookupEnv(key); ok {
		return v
	}
	return def
}

func num(key string, def int) int {
	if v, err := strconv.Atoi(os.Getenv(key)); err == nil && v > 0 {
		return v
	}
	return def
}

func dur(key string, def time.Duration) time.Duration {
	if v, err := time.ParseDuration(os.Getenv(key)); err == nil && v > 0 {
		return v
	}
	return def
}

func boolean(key string, def bool) bool {
	if v, err := strconv.ParseBool(os.Getenv(key)); err == nil {
		return v
	}
	return def
}
