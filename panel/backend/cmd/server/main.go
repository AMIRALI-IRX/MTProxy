package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/gin-gonic/gin"
	"mtproxy/internal/config"
	"mtproxy/internal/handlers"
	"mtproxy/internal/middleware"
	"mtproxy/internal/repositories"
	"mtproxy/internal/services"
)

func main() {
	log := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))
	slog.SetDefault(log)
	if err := run(log); err != nil {
		log.Error("fatal", "error", err)
		os.Exit(1)
	}
}

func run(log *slog.Logger) error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	db, err := repositories.Connect(ctx, cfg.DatabaseURL, log)
	if err != nil {
		return err // clear error if DB unreachable after retries
	}
	defer db.Close()
	if err := db.Migrate(ctx); err != nil {
		return err
	}
	services.SeedSettings(ctx, db, cfg)

	sessions := services.NewSessionStore(ctx, cfg.RedisURL, cfg.SessionTTL, log)
	backups := &services.BackupService{Dir: cfg.BackupDir, EncKey: cfg.PanelEncKey, DB: db}
	auth := &middleware.Authenticator{Cfg: cfg, DB: db, Sessions: sessions}
	h := &handlers.Handlers{
		Cfg: cfg, DB: db, Sessions: sessions,
		Backups: backups, Auth: auth, Log: log,
		AgentInstallScriptPath: os.Getenv("AGENT_INSTALL_SCRIPT"),
		AgentBinaryPath:        os.Getenv("AGENT_BINARY_PATH"),
	}
	// Local node: keep its endpoint in sync with settings and (re)arm its
	// registration token from .env so the compose agent can register.
	if local, err := db.LocalNode(ctx); err == nil {
		settings := services.LoadSettings(ctx, db, cfg)
		local.PublicIP = settings.ServerIP
		local.PublicDomain = settings.PublicDomain
		local.Enabled = settings.MasterAsProxyNode
		local.Maintenance = !settings.MasterAsProxyNode
		_ = db.UpdateNode(ctx, local)
		if cfg.LocalNodeToken != "" {
			_ = db.SetRegistrationToken(ctx, local.ID, cfg.LocalNodeToken, 365*24*time.Hour)
		}
	}

	if os.Getenv("GIN_MODE") == "" {
		gin.SetMode(gin.ReleaseMode)
	}
	r := gin.New()
	// Never trust X-Forwarded-For by default: a directly reachable backend
	// must not let clients spoof their IP past rate limits/audit. Deployments
	// behind a known reverse proxy can opt in via TRUSTED_PROXIES (comma list).
	if tp := os.Getenv("TRUSTED_PROXIES"); tp != "" {
		if err := r.SetTrustedProxies(strings.Split(tp, ",")); err != nil {
			return err // a typo here silently changes IP trust; fail loudly
		}
	} else {
		_ = r.SetTrustedProxies(nil)
	}
	r.Use(gin.Recovery(), middleware.SecurityHeaders(), middleware.BodyLimit(1<<20), requestLogger(log))
	r.Use(middleware.NewRateLimiter(600, time.Minute).Middleware())
	r.MaxMultipartMemory = 8 << 20
	h.Register(r)

	sampler := &services.Sampler{DB: db, Backups: backups, Cfg: cfg, Log: log}
	go sampler.Run(ctx)

	srv := &http.Server{
		Addr:              cfg.ListenAddr,
		Handler:           r,
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       120 * time.Second,
		MaxHeaderBytes:    1 << 20,
	}
	errCh := make(chan error, 1)
	go func() {
		log.Info("mtproxy panel backend listening",
			"addr", cfg.ListenAddr, "version", config.Version,
			"sessions", sessions.Backend(),
			"env_admin", cfg.EnvAdminEnabled())
		errCh <- srv.ListenAndServe()
	}()

	select {
	case <-ctx.Done():
		log.Info("shutdown signal received")
	case err := <-errCh:
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			return err
		}
		return nil
	}
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		return err
	}
	log.Info("shutdown complete")
	return nil
}

func requestLogger(log *slog.Logger) gin.HandlerFunc {
	return func(c *gin.Context) {
		start := time.Now()
		c.Next()
		log.Info("request",
			"method", c.Request.Method, "path", c.Request.URL.Path,
			"status", c.Writer.Status(), "ip", c.ClientIP(),
			"duration_ms", time.Since(start).Milliseconds())
	}
}
