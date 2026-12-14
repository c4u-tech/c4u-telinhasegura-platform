// Command api serves the Telinha Segura HTTP API.
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"

	"github.com/c4u-tech/c4u-telinhasegura-platform/backend/internal/config"
	"github.com/c4u-tech/c4u-telinhasegura-platform/backend/internal/curation"
	"github.com/c4u-tech/c4u-telinhasegura-platform/backend/internal/family"
	"github.com/c4u-tech/c4u-telinhasegura-platform/backend/internal/httpapi"
	"github.com/c4u-tech/c4u-telinhasegura-platform/backend/internal/identity"
	"github.com/c4u-tech/c4u-telinhasegura-platform/backend/internal/parental"
	"github.com/c4u-tech/c4u-telinhasegura-platform/backend/internal/platform/accesslog"
	"github.com/c4u-tech/c4u-telinhasegura-platform/backend/internal/platform/appleid"
	"github.com/c4u-tech/c4u-telinhasegura-platform/backend/internal/platform/audit"
	"github.com/c4u-tech/c4u-telinhasegura-platform/backend/internal/platform/db"
	"github.com/c4u-tech/c4u-telinhasegura-platform/backend/internal/platform/errclass"
	"github.com/c4u-tech/c4u-telinhasegura-platform/backend/internal/platform/idtoken"
	"github.com/c4u-tech/c4u-telinhasegura-platform/backend/internal/platform/logging"
	"github.com/c4u-tech/c4u-telinhasegura-platform/backend/internal/platform/mail"
	"github.com/c4u-tech/c4u-telinhasegura-platform/backend/internal/platform/ratelimit"
	"github.com/c4u-tech/c4u-telinhasegura-platform/backend/internal/platform/sweep"
	"github.com/c4u-tech/c4u-telinhasegura-platform/backend/internal/platform/telemetry"
	"github.com/c4u-tech/c4u-telinhasegura-platform/backend/internal/privacy"
	"github.com/c4u-tech/c4u-telinhasegura-platform/backend/internal/screentime"
	"github.com/c4u-tech/c4u-telinhasegura-platform/backend/internal/session"
	"github.com/c4u-tech/c4u-telinhasegura-platform/backend/internal/staff"
)

// version is the build, set with -ldflags "-X main.version=<sha>" and
// reported by /livez and /v1/version.
var version = "dev"

// Bounds of the shutdown phases that are not settings.
const (
	httpGrace  = 5 * time.Second // http.Server.Shutdown, then Close
	flushGrace = 3 * time.Second // the telemetry flush
)

const usage = "usage: api | api healthcheck | api migrate"

func main() {
	cmd, err := command(os.Args[1:])
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	if cmd == "healthcheck" {
		if err := healthcheck(context.Background(), os.Getenv); err != nil {
			fmt.Fprintln(os.Stderr, "api healthcheck:", err)
			os.Exit(1)
		}
		return
	}
	if cmd == "migrate" {
		if err := migrate(context.Background(), os.Getenv); err != nil {
			fmt.Fprintln(os.Stderr, "api migrate:", err)
			os.Exit(1)
		}
		return
	}
	log := logging.New(os.Stdout)
	flush, err := telemetry.Setup(context.Background())
	if err != nil {
		log.Error("telemetry setup failed", "error_class", errclass.Of(err))
		os.Exit(1)
	}
	// The shutdown flushes before the pool closes; a failure that comes
	// earlier never reaches it, so the flush below covers that path. Once
	// makes the second call a no-op.
	var flushOnce sync.Once
	var flushErr error
	flushing := func(ctx context.Context) error {
		flushOnce.Do(func() { flushErr = flush(ctx) })
		return flushErr
	}
	serveErr := serve(log, flushing)
	if err := boundedFlush(flushing, flushGrace); err != nil {
		log.Warn("telemetry flush failed", "error_class", errclass.Of(err))
	}
	if serveErr != nil {
		log.Error("api stopped", stopAttrs(serveErr)...)
		os.Exit(1)
	}
}

// command reads the arguments: none serves the API, "healthcheck" probes it,
// "migrate" applies the pending migrations and exits.
func command(args []string) (string, error) {
	switch {
	case len(args) == 0:
		return "serve", nil
	case len(args) == 1 && args[0] == "healthcheck":
		return "healthcheck", nil
	case len(args) == 1 && args[0] == "migrate":
		return "migrate", nil
	}
	return "", errors.New(usage)
}

// migrate applies the pending migrations and returns: the release command of
// a platform that runs it before the new version starts. It reads only
// DATABASE_URL, since that is all such a command is sure to be given.
func migrate(ctx context.Context, getenv func(string) string) error {
	url := getenv("DATABASE_URL")
	if url == "" {
		return errors.New("DATABASE_URL is required")
	}
	pool, err := db.Open(ctx, url)
	if err != nil {
		return err
	}
	defer pool.Close()
	return db.Migrate(ctx, pool)
}

// healthcheck is the container's HEALTHCHECK: distroless has no shell or
// curl, so the binary asks its own /healthz. It
// reads only HTTP_ADDR.
func healthcheck(ctx context.Context, getenv func(string) string) error {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, probeURL(getenv), nil)
	if err != nil {
		return err
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("/healthz answered %d", res.StatusCode)
	}
	return nil
}

// probeURL is /healthz on the loopback, at the port the server listens on
// (default 8080).
func probeURL(getenv func(string) string) string {
	port := "8080"
	if addr, err := config.ListenAddr(getenv); err == nil {
		if _, p, err := net.SplitHostPort(addr); err == nil && p != "" {
			port = p
		}
	}
	return "http://127.0.0.1:" + port + "/healthz"
}

// stageError tags a startup failure with the stage of serve it came from.
type stageError struct {
	stage string
	err   error
}

func (e *stageError) Error() string { return e.stage + ": " + e.err.Error() }
func (e *stageError) Unwrap() error { return e.err }

func atStage(stage string, err error) error { return &stageError{stage: stage, err: err} }

// stopAttrs are the log fields of a failed serve: the stage and the class
// of the error, and its text only for the configuration stage. Those
// messages are authored in config/: they name the variable and may echo a
// number, a duration or a date of a non-secret setting, never an address,
// a URL, a key or an e-mail. The other stages (database, listener) can
// carry a host, a user or SQL.
func stopAttrs(err error) []any {
	var se *stageError
	if !errors.As(err, &se) {
		return []any{"stage", "unknown", "error_class", errclass.Of(err)}
	}
	attrs := []any{"stage", se.stage, "error_class", errclass.Of(se.err)}
	if se.stage == "config" {
		attrs = append(attrs, "err", se.err)
	}
	return attrs
}

func serve(log *slog.Logger, flush func(context.Context) error) error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	cfg, err := config.LoadLookup(os.LookupEnv)
	if err != nil {
		return atStage("config", err)
	}
	drain, err := config.DrainSeconds(os.Getenv)
	if err != nil {
		return atStage("config", err)
	}
	delay, err := config.ShutdownDelaySeconds(os.Getenv)
	if err != nil {
		return atStage("config", err)
	}
	pool, err := db.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		return atStage("db_open", err)
	}
	defer pool.Close()
	if err := db.Ensure(ctx, pool, cfg.MigrateOnBoot); err != nil {
		return atStage("db_ensure", err)
	}

	now := time.Now
	outbox := mail.Outbox{Pool: pool, Now: now} // every service enqueues; the worker below delivers
	idTokens := idtoken.NewOIDC(&http.Client{Timeout: 5 * time.Second}, now, map[idtoken.Provider]idtoken.ProviderConfig{
		idtoken.Google: idtoken.GoogleConfig(cfg.GoogleClientIDs),
		idtoken.Apple:  idtoken.AppleConfig(cfg.AppleClientIDs),
	})
	auditStore := audit.Store{Pool: pool, Now: now, Log: log}
	access := accesslog.Store{Pool: pool, Now: now}
	var breaches identity.BreachChecker
	if cfg.HIBPEnabled {
		breaches = identity.HIBP{Client: &http.Client{Timeout: 3 * time.Second}, BaseURL: identity.HIBPBaseURL}
	}
	sessions := &session.Service{Pool: pool, Audit: auditStore, Now: now}
	ids := identity.NewService(identity.Deps{
		Store:      identity.Store{Pool: pool},
		Policy:     identity.PasswordPolicy{Breaches: breaches, Log: log},
		Hash:       identity.DefaultHashParams,
		Mail:       outbox,
		Audit:      auditStore,
		Sessions:   sessions,
		IDTokens:   idTokens,
		Now:        now,
		AppBaseURL: cfg.AppBaseURL,
		GraceUntil: cfg.TermsGraceUntil,
	})
	fam := family.NewService(family.Deps{
		Pool:          pool,
		Mail:          outbox,
		Audit:         auditStore,
		Now:           now,
		AppBaseURL:    cfg.AppBaseURL,
		InviteLimiter: ratelimit.New(20, 24*time.Hour, now),
		TokenLimiter:  ratelimit.New(10, time.Minute, now),
		Log:           log,
		GraceUntil:    cfg.LegalGraceUntil,
	})
	par := parental.NewService(parental.Deps{
		Pool:        pool,
		Mail:        outbox,
		Audit:       auditStore,
		Now:         now,
		Hash:        identity.DefaultHashParams,
		AppBaseURL:  cfg.AppBaseURL,
		CodeLimiter: ratelimit.New(20, time.Hour, now),
		Log:         log,
		Consent:     family.ConsentVersion(cfg.LegalGraceUntil),
	})
	var videos curation.VideoSource // nil while YOUTUBE_API_KEY is empty: a YouTube call answers 503
	if cfg.YouTubeAPIKey != "" {
		videos = curation.YouTube{
			Client: &http.Client{
				Timeout: 5 * time.Second,
				// The key rides in the query: never follow a redirect off-host.
				CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
			},
			BaseURL: curation.YouTubeBaseURL,
			Key:     cfg.YouTubeAPIKey,
		}
	}
	var search curation.SearchSource // nil while YOUTUBE_API_KEY is empty: a search answers 503
	if cfg.YouTubeAPIKey != "" {
		search = curation.YouTubeSearch{
			Client: &http.Client{
				Timeout: 5 * time.Second,
				// The key rides in the query: never follow a redirect off-host.
				CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
			},
			BaseURL: curation.YouTubeSearchURL,
			Key:     cfg.YouTubeAPIKey,
		}
	}
	// YouTube's quota day ends at midnight Pacific time.
	pacific, err := time.LoadLocation("America/Los_Angeles")
	if err != nil {
		return atStage("setup", fmt.Errorf("load the quota day's time zone: %w", err))
	}
	thumbs := curation.YouTubeThumbs{
		Client: &http.Client{
			Timeout: 5 * time.Second,
			// A redirect off the image host is a failure, never followed.
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
		BaseURL: curation.ThumbBaseURL,
	}
	cur := curation.NewService(curation.Deps{
		Pool:                      pool,
		Audit:                     auditStore,
		Now:                       now,
		Source:                    videos,
		Search:                    search,
		SearchLimiter:             ratelimit.New(20, 24*time.Hour, now),
		SearchBudget:              ratelimit.NewDaily(cfg.YouTubeSearchDailyLimit, pacific, now),
		SuggestLimiter:            ratelimit.New(10, 24*time.Hour, now),
		MinApprovals:              cfg.CurationMinApprovals,
		MaxDuration:               cfg.CurationMaxDuration,
		YoungestMaxDuration:       cfg.CurationYoungestMaxDuration,
		FamilyMaxDuration:         cfg.CurationFamilyMaxDuration,
		FamilyYoungestMaxDuration: cfg.CurationFamilyYoungestMaxDuration,
		LongFrom:                  cfg.CurationLongFrom,
		RevisitAfter:              time.Duration(cfg.CurationRevisitDays) * 24 * time.Hour,
		Thumbs:                    thumbs,
		ShelfSize:                 cfg.CatalogShelfSize,
		PackMaxDuration:           cfg.PackMaxDuration,
		PackRowSize:               cfg.PackRowSize,
		ReportLimiter:             ratelimit.New(20, 24*time.Hour, now),
		ReportThreshold:           cfg.CurationReportThreshold,
		CheckVideoLimiter:         ratelimit.New(1, time.Hour, now),
		CheckChildLimiter:         ratelimit.New(10, time.Hour, now),
		Log:                       log,
	})
	st := screentime.NewService(screentime.Deps{Pool: pool, Audit: auditStore, Now: now, BeatLimiter: ratelimit.New(20, time.Minute, now), PlayLimiter: ratelimit.New(30, time.Minute, now)})
	stf := staff.NewService(staff.Deps{Pool: pool, Audit: auditStore, Now: now, MFAKey: cfg.StaffMFAKey,
		Mail: outbox, Log: log, // the suspension notices
		Accounts: ids, Sessions: sessions, Families: fam, Devices: par, Content: cur, AuditLog: auditStore,
		LookupLimiter: ratelimit.New(30, time.Hour, now),
		ResetLimiter:  ratelimit.New(3, time.Hour, now),
	})
	// nil when Apple is off: nothing to revoke.
	var appleRevoker privacy.AppleRevoker
	if len(cfg.AppleClientIDs) > 0 {
		appleRevoker = &appleid.Client{HTTP: &http.Client{Timeout: 15 * time.Second}, TeamID: cfg.AppleTeamID, KeyID: cfg.AppleKeyID, Key: cfg.AppleKey, Now: now}
	}
	srv := &httpapi.Server{
		Pool:           pool,
		AllowedOrigins: cfg.AllowedOrigins,
		Log:            log,
		Identity:       ids,
		Sessions:       sessions,
		Family:         fam,
		Parental:       par,
		Access:         access,
		Privacy: privacy.NewService(privacy.Deps{
			Pool:          pool,
			Mail:          outbox,
			Audit:         auditStore,
			Now:           now,
			ExportLimiter: ratelimit.New(5, time.Hour, now),
			Log:           log,
			IDTokens:      idTokens,
			Apple:         appleRevoker,
		}),
		Curation:         cur,
		Staff:            stf,
		StaffMFARequired: cfg.StaffMFARequired,
		ScreenTime:       st,
		IPLimiter:        ratelimit.New(30, time.Minute, now),
		RedeemLimiter:    ratelimit.New(10, time.Minute, now),
		TrustedProxies:   cfg.TrustedProxies,
		Version:          version,
	}
	if len(cfg.AppleClientIDs) > 0 {
		srv.AppleAndroidPackage = cfg.AndroidPackage
	}

	ticker := time.NewTicker(cfg.SweepInterval)
	defer ticker.Stop()
	go sweep.Run(ctx, ticker.C, log,
		sweep.Job{Name: "screentime_retention", Run: st.Sweep},
		sweep.Job{Name: "access_log_retention", Run: access.Sweep},
		sweep.Job{Name: "audit_retention", Run: auditStore.Sweep},
		sweep.Job{Name: "curator_declaration_retention", Run: cur.SweepDeclarations},
		sweep.Job{Name: "consent_retention", Run: fam.SweepConsents},
		sweep.Job{Name: "session_retention", Run: sessions.Sweep},
		sweep.Job{Name: "invitation_retention", Run: fam.SweepInvitations},
		sweep.Job{Name: "device_retention", Run: par.SweepDevices},
		sweep.Job{Name: "email_token_retention", Run: ids.SweepEmailTokens},
		sweep.Job{Name: "youtube_refresh", Run: cur.RefreshSources},
		sweep.Job{Name: "curation_publish_ready", Run: cur.PublishReady},
		sweep.Job{Name: "thumbnail_expiry", Run: cur.ExpireThumbnails},
		sweep.Job{Name: "mail_cleanup", Run: outbox.Cleanup},
	)
	mailTicker := time.NewTicker(cfg.MailPollInterval)
	defer mailTicker.Stop()
	worker := mail.Worker{Pool: pool, Sender: mailSink(cfg, log), Now: now, Log: log, Allowed: cfg.MailAllowed}
	mailDone := make(chan struct{})
	go func() {
		defer close(mailDone)
		sweep.Run(ctx, mailTicker.C, log, sweep.Job{Name: "mail", Run: worker.Drain})
	}()

	count := &inflight{}
	hs := &http.Server{Addr: cfg.Addr, Handler: count.wrap(srv.Handler()), ReadHeaderTimeout: 10 * time.Second}
	seq := shutdownSteps{NotReady: srv.BeginShutdown, Inflight: count, HTTP: hs, MailDone: mailDone, Flush: flush, Log: log}
	times := shutdownTimes{
		Drain: time.Duration(drain) * time.Second,
		Delay: time.Duration(delay) * time.Second,
		HTTP:  httpGrace,
		Mail:  mail.ShutdownGrace,
		Flush: flushGrace,
	}
	drained := make(chan error, 1)
	go func() {
		<-ctx.Done()
		drained <- seq.run(times)
	}()
	log.Info("api listening", "addr", cfg.Addr)
	if err := hs.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
		return atStage("listen", err)
	}
	// ListenAndServe returns as soon as Shutdown starts; wait for the whole
	// sequence so the pool closes only after it.
	if err := <-drained; err != nil {
		return atStage("shutdown", err)
	}
	return nil
}

// waitFor reports whether done closed within d.
func waitFor(done <-chan struct{}, d time.Duration) bool {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-done:
		return true
	case <-t.C:
		return false
	}
}
