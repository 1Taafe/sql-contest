package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"sqlcontest/internal/config"
	"sqlcontest/internal/mail"
	"sqlcontest/internal/sandbox"
	"sqlcontest/internal/server"
)

func main() {
	if err := run(); err != nil {
		slog.Error("fatal", "err", err)
		os.Exit(1)
	}
}

// connect waits for the application database: in Docker Compose it may still be starting.
func connect(ctx context.Context, cfg *config.Config) (*pgxpool.Pool, error) {
	pcfg, err := pgxpool.ParseConfig(cfg.AppDatabaseURL)
	if err != nil {
		return nil, err
	}
	pcfg.MaxConns = int32(cfg.AppDBMaxConns)
	pcfg.MaxConnIdleTime = 5 * time.Minute
	pool, err := pgxpool.NewWithConfig(ctx, pcfg)
	if err != nil {
		return nil, err
	}
	for attempt := 1; ; attempt++ {
		pctx, cancel := context.WithTimeout(ctx, 5*time.Second)
		err = pool.Ping(pctx)
		cancel()
		if err == nil {
			return pool, nil
		}
		if attempt == 30 || ctx.Err() != nil {
			pool.Close()
			return nil, err
		}
		slog.Info("waiting for the application database", "err", err)
		time.Sleep(2 * time.Second)
	}
}

func run() error {
	cfg := config.Load()
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	db, err := connect(ctx, cfg)
	if err != nil {
		return err
	}
	defer db.Close()
	if err := server.Migrate(ctx, db); err != nil {
		return err
	}

	sb := sandbox.NewManager(sandbox.Options{
		PGAdminURL: cfg.PGSandboxAdminURL, PGReaderUser: cfg.PGReaderUser, PGReaderPassword: cfg.PGReaderPassword, PGWriterUser: cfg.PGWriterUser,
		OraAdminURL: cfg.OracleAdminURL, OraReaderUser: cfg.OracleReaderUser, OraReaderPassword: cfg.OracleReaderPassword,
		MaxConns: cfg.SandboxMaxConns, Timeout: cfg.QueryTimeout, MaxRows: cfg.MaxRows,
		ScriptSlots: cfg.ScriptSlots, ScriptTimeout: cfg.ScriptTimeout,
	})

	var mailer mail.Mailer = mail.LogMailer{}
	if cfg.SMTPHost != "" {
		mailer = mail.NewSMTPMailer(cfg.SMTPHost, cfg.SMTPPort, cfg.SMTPUser, cfg.SMTPPassword, cfg.SMTPFrom)
		slog.Info("outgoing email uses SMTP", "host", cfg.SMTPHost, "port", cfg.SMTPPort, "from", cfg.SMTPFrom)
	} else if cfg.EmailVerification {
		slog.Warn("EMAIL_VERIFICATION is enabled, but SMTP_HOST is empty: letters are only written to the log")
	}

	srv := server.New(cfg, db, sb, mailer)
	// Bootstrap applies the limits saved by administrators, so the sandbox
	// connects to the DBMS after it, with the limits in force.
	if err := srv.Bootstrap(ctx); err != nil {
		return err
	}
	sb.Start(ctx)

	httpSrv := &http.Server{
		Addr:              cfg.ListenAddr,
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       60 * time.Second,
		WriteTimeout:      5 * time.Minute, // deploying a large schema script takes a while
		IdleTimeout:       2 * time.Minute,
	}
	errCh := make(chan error, 1)
	go func() { errCh <- httpSrv.ListenAndServe() }()
	slog.Info("server started", "addr", cfg.ListenAddr, "dbms", sb.Names())

	select {
	case err := <-errCh:
		return err
	case <-ctx.Done():
	}
	slog.Info("shutting down")
	sctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if err := httpSrv.Shutdown(sctx); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}
