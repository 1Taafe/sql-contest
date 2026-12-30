// Package config reads the application settings from environment variables.
package config

import (
	"os"
	"strconv"
	"strings"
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

	// Outgoing e-mail over SMTP. Empty SMTPHost keeps the log-only mailer.
	SMTPHost     string
	SMTPPort     int
	SMTPUser     string
	SMTPPassword string
	SMTPFrom     string

	// Participant self-registration. RegistrationMode is open, domain or invite.
	// In domain mode only e-mails of RegistrationDomains may register; in invite
	// mode self-registration is disabled and accounts are created by invite codes.
	RegistrationMode    string
	RegistrationDomains []string

	// Sign-in with Google. Empty values disable the feature (the button is hidden).
	GoogleClientID     string
	GoogleClientSecret string

	// Proctoring screen snapshots are kept on disk for ProctoringRetentionDays
	// days after a contest ends, then deleted together with their metadata.
	ProctoringDir           string
	ProctoringRetentionDays int
	DeployMetricsFile       string
}

func Load() *Config {
	return &Config{
		ListenAddr:              str("LISTEN_ADDR", ":8080"),
		AppDatabaseURL:          str("APP_DATABASE_URL", "postgres://contest:contest@localhost:5432/contest_app"),
		AppDBMaxConns:           num("APP_DB_MAX_CONNS", 10),
		PGSandboxAdminURL:       str("PG_SANDBOX_ADMIN_URL", ""),
		PGReaderUser:            str("PG_SANDBOX_READER_USER", "contest_reader"),
		PGReaderPassword:        str("PG_SANDBOX_READER_PASSWORD", "contest_reader"),
		PGWriterUser:            str("PG_SANDBOX_WRITER_USER", "contest_writer"),
		OracleAdminURL:          str("ORACLE_ADMIN_URL", ""),
		OracleReaderUser:        str("ORACLE_READER_USER", "CONTEST_READER"),
		OracleReaderPassword:    str("ORACLE_READER_PASSWORD", "ContestReader1"),
		SandboxMaxConns:         num("SANDBOX_MAX_CONNS", 8),
		QueryTimeout:            dur("QUERY_TIMEOUT", 5*time.Second),
		MaxRows:                 num("MAX_ROWS", 1000),
		ScriptSlots:             num("SANDBOX_SCRIPT_SLOTS", 4),
		ScriptTimeout:           dur("SCRIPT_TIMEOUT", 15*time.Second),
		RunInterval:             dur("RUN_INTERVAL", 2*time.Second),
		SubmitInterval:          dur("SUBMIT_INTERVAL", 5*time.Second),
		SessionTTL:              dur("SESSION_TTL", 14*24*time.Hour),
		CookieSecure:            boolean("COOKIE_SECURE", false),
		TrustProxy:              boolean("TRUST_PROXY", false),
		EmailVerification:       boolean("EMAIL_VERIFICATION", false),
		PublicURL:               str("PUBLIC_URL", "http://localhost:8080"),
		SMTPHost:                str("SMTP_HOST", ""),
		SMTPPort:                num("SMTP_PORT", 587),
		SMTPUser:                str("SMTP_USER", ""),
		SMTPPassword:            str("SMTP_PASS", ""),
		SMTPFrom:                str("SMTP_FROM", ""),
		RegistrationMode:        registrationMode("REGISTRATION_MODE", "invite"),
		RegistrationDomains:     emailDomains("REGISTRATION_EMAIL_DOMAINS", ""),
		GoogleClientID:          str("GOOGLE_CLIENT_ID", ""),
		GoogleClientSecret:      str("GOOGLE_CLIENT_SECRET", ""),
		ProctoringDir:           str("PROCTOR_DATA_DIR", "data/proctoring"),
		ProctoringRetentionDays: num("PROCTOR_RETENTION_DAYS", 3),
		DeployMetricsFile:       str("DEPLOY_METRICS_FILE", "/app/deploy/metrics.json"),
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

func registrationMode(key, def string) string {
	switch v := strings.ToLower(strings.TrimSpace(str(key, def))); v {
	case "open", "domain", "invite":
		return v
	default:
		// A misconfigured value must not open registration unexpectedly.
		return "invite"
	}
}

// emailDomains splits a comma-separated list of allowed e-mail domains.
func emailDomains(key, def string) []string {
	var out []string
	seen := map[string]bool{}
	for _, part := range strings.Split(str(key, def), ",") {
		d := strings.TrimSuffix(strings.TrimPrefix(strings.ToLower(strings.TrimSpace(part)), "@"), ".")
		if d == "" || strings.ContainsAny(d, " \t\r\n@/") || seen[d] {
			continue
		}
		seen[d] = true
		out = append(out, d)
	}
	return out
}
