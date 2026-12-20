// Command thicket-api is the Thicket HTTP API. Subcommands: serve (default),
// migrate, version. Wiring only; logic lives in internal/<domain> (standards §5).
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	thicketdb "github.com/flungster/thicket/db"

	"github.com/flungster/thicket/apps/api/internal/api"
	"github.com/flungster/thicket/apps/api/internal/config"
	"github.com/flungster/thicket/apps/api/internal/database"
	"github.com/flungster/thicket/apps/api/internal/httpx"
	"github.com/flungster/thicket/apps/api/internal/logx"
)

// version is set with -ldflags "-X main.version=..." at build time.
var version = "dev"

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "thicket-api:", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	cmd := "serve"
	if len(args) > 0 && !flagLike(args[0]) {
		cmd = args[0]
		args = args[1:]
	}

	switch cmd {
	case "serve":
		return serve(args)
	case "migrate":
		return migrateOnly(args)
	case "version":
		fmt.Println("thicket-api", version)
		return nil
	default:
		return fmt.Errorf("unknown subcommand %q (serve, migrate, version)", cmd)
	}
}

// flagLike reports whether the argument looks like a flag, meaning no
// subcommand was given.
func flagLike(arg string) bool { return len(arg) > 0 && arg[0] == '-' }

func serve(args []string) error {
	fs := flag.NewFlagSet("serve", flag.ContinueOnError)
	if err := fs.Parse(args); err != nil {
		return err
	}

	cfg, err := config.Load()
	if err != nil {
		return err
	}
	log, _ := logx.New(cfg.LogLevel, cfg.LogFormat, 1000)
	slog.SetDefault(log)

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, os.Interrupt)
	defer stop()

	db, err := database.Connect(ctx, cfg.DatabaseURL, thicketdb.Migrations)
	if err != nil {
		return err
	}
	defer db.Close()

	if cfg.AutoMigrate {
		if err := db.Migrate(); err != nil {
			return err
		}
		log.Info("migrations applied")
	} else if pending, err := db.MigrationsPending(); err == nil && pending > 0 {
		log.Warn("THICKET_AUTO_MIGRATE is off and migrations are pending", "pending", pending)
	}

	router := httpx.NewRouter(httpx.Deps{
		Log:     log,
		Trusted: httpx.ParseTrustedProxies(cfg.TrustedProxies, log),
		Readyz:  db.Ready,
		API:     api.NewServer().Handler(),
	})

	srv := &http.Server{
		Addr:              cfg.Listen,
		Handler:           router,
		ReadHeaderTimeout: 10 * time.Second,
	}

	errCh := make(chan error, 1)
	go func() {
		log.Info("listening", "addr", cfg.Listen, "version", version)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
	}()

	select {
	case err := <-errCh:
		return err
	case <-ctx.Done():
		log.Info("shutting down")
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		return srv.Shutdown(shutdownCtx)
	}
}

// migrateOnly applies migrations and exits (no server).
func migrateOnly(args []string) error {
	fs := flag.NewFlagSet("migrate", flag.ContinueOnError)
	if err := fs.Parse(args); err != nil {
		return err
	}

	cfg, err := config.Load()
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()

	db, err := database.Connect(ctx, cfg.DatabaseURL, thicketdb.Migrations)
	if err != nil {
		return err
	}
	defer db.Close()
	return db.Migrate()
}
