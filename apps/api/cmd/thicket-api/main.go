// Command thicket-api is the Thicket HTTP API. Subcommands: serve (default),
// migrate, user, backup, version. Wiring only; logic lives in internal/<domain> (standards §5).
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	thicketdb "github.com/flungster/thicket/db"

	"github.com/flungster/thicket/apps/api/internal/api"
	"github.com/flungster/thicket/apps/api/internal/auth"
	"github.com/flungster/thicket/apps/api/internal/backup"
	"github.com/flungster/thicket/apps/api/internal/collection"
	"github.com/flungster/thicket/apps/api/internal/config"
	"github.com/flungster/thicket/apps/api/internal/database"
	dbq "github.com/flungster/thicket/apps/api/internal/db"
	"github.com/flungster/thicket/apps/api/internal/file"
	"github.com/flungster/thicket/apps/api/internal/httpx"
	"github.com/flungster/thicket/apps/api/internal/invite"
	"github.com/flungster/thicket/apps/api/internal/job"
	"github.com/flungster/thicket/apps/api/internal/logx"
	"github.com/flungster/thicket/apps/api/internal/page"
	"github.com/flungster/thicket/apps/api/internal/presence"
	"github.com/flungster/thicket/apps/api/internal/ref"
	"github.com/flungster/thicket/apps/api/internal/retention"
	"github.com/flungster/thicket/apps/api/internal/search"
	"github.com/flungster/thicket/apps/api/internal/setting"
	"github.com/flungster/thicket/apps/api/internal/setup"
	"github.com/flungster/thicket/apps/api/internal/share"
	"github.com/flungster/thicket/apps/api/internal/signup"
	"github.com/flungster/thicket/apps/api/internal/space"
	"github.com/flungster/thicket/apps/api/internal/system"
	"github.com/flungster/thicket/apps/api/internal/transfer"
	"github.com/flungster/thicket/apps/api/internal/updates"
	"github.com/flungster/thicket/apps/api/internal/user"
)

// version is set with -ldflags "-X main.version=..." at build time.
var version = "dev"

// commit is set with -ldflags "-X main.commit=..." at build time.
var commit = "dev"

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
	case "user":
		return userCmd(args)
	case "migrate":
		return migrateOnly(args)
	case "backup":
		return backupCmd(args)
	case "restore":
		return restoreCmd(args)
	case "version":
		fmt.Println("thicket-api", version)
		return nil
	default:
		return fmt.Errorf("unknown subcommand %q (serve, migrate, user, backup, restore, version)", cmd)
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
	// The ring of recent lines serves GET /system/logs (specs/api.md §2.11).
	log, logRing := logx.New(cfg.LogLevel, cfg.LogFormat, 1000)
	slog.SetDefault(log)
	startedAt := time.Now()

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, os.Interrupt)
	defer stop()

	// Undo an uncommitted restore left by a crash before anything connects
	// to the live database: while an undo is needed that database may not
	// exist at all (R8-F04). With no running journal the postgres database
	// is not touched.
	if running, err := backup.HasRunningJournal(cfg.DataDir); err != nil {
		return err
	} else if running {
		mu, err := url.Parse(cfg.DatabaseURL)
		if err != nil {
			return fmt.Errorf("parse DATABASE_URL: %w", err)
		}
		mu.Path = "/postgres"
		pg, err := database.Connect(ctx, mu.String(), thicketdb.Migrations) // wait for the server
		if err != nil {
			return err
		}
		pg.Close()
		if err := backup.RecoverJournal(ctx, mu, cfg.DataDir); err != nil {
			return err
		}
	}

	// The restore refuses to run while a server is connected, found by this
	// application_name (API§2.11).
	db, err := database.ConnectAs(ctx, cfg.DatabaseURL, thicketdb.Migrations, "thicket-api-server")
	if err != nil {
		return err
	}
	defer db.Close()

	if cfg.AutoMigrate {
		// A PRE_UPGRADE backup first when an upgrade is due; a failed
		// backup means no migration (API§2.11).
		if info, taken, err := backup.BeforeUpgrade(ctx, cfg.DatabaseURL, cfg.DataDir, version, thicketdb.Migrations); err != nil {
			return fmt.Errorf("pre-upgrade backup: %w", err)
		} else if taken {
			log.Info("pre-upgrade backup taken", "backup", info.Name)
		}
		if err := db.Migrate(); err != nil {
			return err
		}
		backup.RemoveUpgradeState(cfg.DataDir) // the upgrade is complete (R8-F11)
		log.Info("migrations applied")
	} else if pending, err := db.MigrationsPending(); err == nil && pending > 0 {
		log.Warn("THICKET_AUTO_MIGRATE is off and migrations are pending", "pending", pending)
	}

	pool := db.Pool()
	settings := setting.New(dbq.New(pool))
	// Presence is in-memory and single instance (Q-014 decision 7): the
	// heartbeat endpoint and the rename skip rule share this store.
	presenceStore := presence.New()
	defer presenceStore.Stop()
	pageSvc := page.New(pool, presenceStore)
	maxUpload := int64(cfg.MaxUploadMB) * 1024 * 1024
	collectionSvc := collection.New(pool, pageSvc, maxUpload, cfg.DataDir)
	backend := search.NewPostgres(pool)

	if err := createDataDirs(cfg.DataDir); err != nil {
		return err
	}
	blobDir := filepath.Join(cfg.DataDir, "files")
	blobs, err := file.NewLocalStore(blobDir)
	if err != nil {
		return err
	}

	fileSvc := file.New(pool, blobs, maxUpload)
	exporter := transfer.New(pool, blobs, cfg.BaseURL, cfg.ExportURL)
	exportSvc := transfer.NewService(pool, exporter, pageSvc, space.New(pool), fileSvc, collectionSvc, cfg.DataDir, int64(cfg.MaxImportMB)*1024*1024)

	// Maintenance mode (API§2.11 step 2): the gate drives the router's 503
	// and GET /maintenance; the restore endpoint enters it and stops the
	// scheduler and worker, and restarts them when a restore fails.
	backupGate := &backup.Gate{}
	backupJobs := backup.NewJobService(pool, cfg.DatabaseURL, cfg.DataDir, version, settings)
	var worker *job.Worker
	var scheduler *job.Scheduler
	startJobWorkers := func() {
		// The job worker drains the outbox: renames rewrite resolved link
		// text, SEARCH_INDEX pushes pages to the engine (no-op for
		// Postgres, whose index is a generated tsvector), PURGE runs the
		// retention sweep, EXPORT writes Markdown ZIP archives and BACKUP
		// writes the database and files archive. The daily Scheduler
		// enqueues PURGE/BACKUP/EXPORT at their configured times; BACKUP
		// is registered before it starts.
		worker = job.NewWorker(pool)
		worker.Register(ref.JobKindRenameLinks, pageSvc.RenameLinksHandler)
		worker.Register(ref.JobKindSearchIndex, search.IndexHandler(backend))
		worker.Register(ref.JobKindCollectionRetype, collectionSvc.RetypeHandler)
		worker.Register(ref.JobKindCollectionOptionRename, collectionSvc.OptionRenameHandler)
		worker.Register(ref.JobKindTagChange, pageSvc.TagChangeHandler)
		// One IMPORT worker serves both importers: the collection CSV import
		// (COL§7) and the ZIP import (MD§7), routed by their payloads.
		worker.Register(ref.JobKindImport,
			transfer.ImportDispatch(collectionSvc.ImportHandler, exportSvc.ImportJobHandler))
		worker.Register(ref.JobKindExport, exportSvc.ExportHandler)
		worker.Register(ref.JobKindPurge,
			retention.New(pool, blobs, settings, cfg.DataDir).PurgeHandler)
		worker.Register(ref.JobKindBackup, backupJobs.BackupHandler)
		worker.Start()
		scheduler = job.NewScheduler(pool, worker)
		scheduler.Start()
	}
	stopJobWorkers := func() {
		scheduler.Stop()
		stopCtx, cancel := context.WithTimeout(context.Background(), jobGrace)
		defer cancel()
		if err := worker.Stop(stopCtx); err != nil {
			log.Warn("stop job worker during restore", "error", err)
		}
	}
	restoreHandlers := backup.NewRestoreHandlers(cfg.DataDir, cfg.DatabaseURL, version, thicketdb.Migrations, pool,
		backupGate, stopJobWorkers, startJobWorkers)

	apiSrv := newAPIServer(pool, cfg, sharedServices{
		settings:   settings,
		page:       pageSvc,
		file:       fileSvc,
		collection: collectionSvc,
		export:     exportSvc,
		search:     backend,
		restore:    restoreHandlers,
		system: func() *system.Handlers {
			h := system.NewHandlers(pool, cfg.DataDir, settings, logRing, exporter, version, commit, startedAt, db.MigrationsPending)
			// The daily releases check behind GET /system/update
			// (API§2.11); the env switch is ANDed with the setting.
			h.Updates = updates.New(pool, func(ctx context.Context) (bool, error) {
				return settings.GetBool(ctx, updates.CheckEnabledKey)
			}, cfg.UpdateCheck)
			return h
		}(),
	})
	sharePublic := share.NewPublic(pool, fileSvc, settings) // specs/api.md §2.8

	startJobWorkers()
	defer scheduler.Stop()

	router := httpx.NewRouter(httpx.Deps{
		Log:         log,
		Trusted:     httpx.ParseTrustedProxies(cfg.TrustedProxies, log),
		Readyz:      db.Ready,
		API:         apiSrv,
		Share:       sharePublic.Handler(),
		Maintenance: backupGate.Active,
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
		return shutdown(srv, worker.Stop)
	}
}

// How long running requests and running jobs get to finish. The compose file's
// stop_grace_period covers them.
const (
	httpGrace = 10 * time.Second
	jobGrace  = 30 * time.Second
)

// shutdown stops the API and the job worker at the same time, each with its own
// deadline: a long job must not use up the time of running requests.
func shutdown(srv *http.Server, stopJobs func(context.Context) error) error {
	served := make(chan error, 1)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), httpGrace)
		defer cancel()
		served <- srv.Shutdown(ctx)
	}()
	ctx, cancel := context.WithTimeout(context.Background(), jobGrace)
	defer cancel()
	jobsErr := stopJobs(ctx)
	if jobsErr != nil {
		jobsErr = fmt.Errorf("stop job worker: %w", jobsErr)
	}
	return errors.Join(<-served, jobsErr)
}

// createDataDirs makes the folders of the data directory
// (specs/configuration.md §1).
func createDataDirs(dataDir string) error {
	for _, name := range []string{"files", "backups", "exports", "imports"} {
		if err := os.MkdirAll(filepath.Join(dataDir, name), 0o750); err != nil {
			return fmt.Errorf("create data directory: %w", err)
		}
	}
	return nil
}

// sharedServices are the services the API server has in common with the job
// worker or the public share pages. Each is built once, in serve.
type sharedServices struct {
	settings   *setting.Service
	page       *page.Service
	file       *file.Service
	collection *collection.Service
	export     *transfer.Service
	search     *search.Postgres
	restore    *backup.RestoreHandlers
	system     *system.Handlers
}

// newAPIServer builds the services only the API uses and wires them all into
// the OpenAPI server.
func newAPIServer(pool *pgxpool.Pool, cfg *config.Config, svc sharedServices) http.Handler {
	authSvc := auth.New(dbq.New(pool), svc.settings)
	setupSvc := setup.New(pool)
	gate := httpx.NewSetupGate(func() (bool, error) {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		// The gate's lookup answers "is setup complete": Required inverts.
		required, err := setupSvc.Required(ctx)
		return !required, err
	})
	authenticator := auth.NewAuthenticator(authSvc)
	return api.NewServer(api.Deps{
		Auth:              authSvc,
		Authenticator:     authenticator,
		Limiter:           auth.NewLoginLimiter(),
		Setup:             setupSvc,
		Space:             space.New(pool),
		Page:              svc.page,
		File:              svc.file,
		Search:            search.NewHandlers(pool, svc.search, svc.page),
		Settings:          svc.settings,
		UserService:       user.New(pool, authSvc),
		InviteService:     invite.New(pool),
		SignupService:     signup.New(pool, svc.settings),
		ShareService:      share.New(pool),
		CollectionService: svc.collection,
		ExportService:     svc.export,
		MaxUpload:         int64(cfg.MaxUploadMB) * 1024 * 1024,
		MaxImport:         int64(cfg.MaxImportMB) * 1024 * 1024,
		Jobs:              job.NewHandlers(job.New(pool)),
		Backups:           backup.NewHandlers(cfg.DataDir, pool),
		Restore:           svc.restore,
		System:            svc.system,
		BaseURL:           cfg.BaseURL,
		SetupGate:         gate,
	}).Handler()
}

// userCmd implements "thicket-api user <subcommand>".
func userCmd(args []string) error {
	if len(args) == 0 {
		return fmt.Errorf("usage: thicket-api user reset-password <email|username>")
	}
	sub, args := args[0], args[1:]
	if sub != "reset-password" {
		return fmt.Errorf("unknown user subcommand %q (reset-password)", sub)
	}
	fs := flag.NewFlagSet("user reset-password", flag.ContinueOnError)
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 1 {
		return fmt.Errorf("usage: thicket-api user reset-password <email|username>")
	}
	login := fs.Arg(0)

	cfg, err := config.Load()
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	db, err := database.Connect(ctx, cfg.DatabaseURL, thicketdb.Migrations)
	if err != nil {
		return err
	}
	defer db.Close()

	q := dbq.New(db.Pool())
	authSvc := auth.New(q, setting.New(q))
	temp, err := authSvc.ResetPassword(ctx, login)
	if err != nil {
		return err
	}
	fmt.Printf("Temporary password for %s: %s\n", login, temp)
	fmt.Fprintln(os.Stderr, "Sign in with it and change the password immediately.")
	return nil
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

	// A PRE_UPGRADE backup first when an upgrade is due; a failed backup
	// means no migration (API§2.11). The dump gets its own budget, not the
	// 90 s connection limit of this command (R8-F10).
	backupCtx, backupCancel := context.WithTimeout(context.Background(), time.Hour)
	defer backupCancel()
	if _, _, err := backup.BeforeUpgrade(backupCtx, cfg.DatabaseURL, cfg.DataDir, version, thicketdb.Migrations); err != nil {
		return fmt.Errorf("pre-upgrade backup: %w", err)
	}
	if err := db.Migrate(); err != nil {
		return err
	}
	backup.RemoveUpgradeState(cfg.DataDir) // the upgrade is complete (R8-F11)
	return nil
}

// backupCmd takes one manual backup and prints its file name (API§2.11).
func backupCmd(args []string) error {
	fs := flag.NewFlagSet("backup", flag.ContinueOnError)
	if err := fs.Parse(args); err != nil {
		return err
	}

	cfg, err := config.Load()
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Hour)
	defer cancel()

	db, err := database.Connect(ctx, cfg.DatabaseURL, thicketdb.Migrations)
	if err != nil {
		return err
	}
	defer db.Close()

	schemaVersion, err := backup.LatestSchemaVersion(ctx, db.Pool())
	if err != nil {
		return err
	}
	info, err := backup.Create(ctx, backup.Params{
		DatabaseURL:   cfg.DatabaseURL,
		DataDir:       cfg.DataDir,
		Kind:          backup.KindManual,
		AppVersion:    version,
		SchemaVersion: schemaVersion,
	})
	if err != nil {
		return err
	}
	fmt.Println(info.Name)
	return nil
}

// restoreCmd replaces the whole installation from one backup archive
// (API§2.11 "Restore", ADR-0015). It refuses while the server is connected
// and prints nothing but errors; on success the container's restart policy
// brings the api back.
func restoreCmd(args []string) error {
	fs := flag.NewFlagSet("restore", flag.ContinueOnError)
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 1 {
		return fmt.Errorf("usage: thicket-api restore <file>")
	}
	arg := fs.Arg(0)

	cfg, err := config.Load()
	if err != nil {
		return err
	}
	// The argument is a path, or a name in the backup folder.
	archive := arg
	if !filepath.IsAbs(archive) {
		if _, err := os.Stat(archive); err != nil {
			archive = filepath.Join(backup.Dir(cfg.DataDir), arg)
		}
	}
	if err := backup.RefuseServer(context.Background(), cfg.DatabaseURL); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 24*time.Hour)
	defer cancel()
	// A restore killed halfway through leaves an uncommitted journal; undo
	// it before starting a new restore.
	ru, err := url.Parse(cfg.DatabaseURL)
	if err != nil {
		return fmt.Errorf("parse DATABASE_URL: %w", err)
	}
	ru.Path = "/postgres"
	if err := backup.RecoverJournal(ctx, ru, cfg.DataDir); err != nil {
		return err
	}
	return backup.Restore(ctx, backup.RestoreParams{
		ArchivePath: archive,
		AppVersion:  version,
		DatabaseURL: cfg.DatabaseURL,
		DataDir:     cfg.DataDir,
		Migrations:  thicketdb.Migrations,
	})
}
