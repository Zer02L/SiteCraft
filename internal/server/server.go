package server

import (
	"bufio"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"sitecraft/internal/ai"
	"sitecraft/internal/checker"
	"sitecraft/internal/data"
	"sitecraft/internal/db"
	"sitecraft/internal/events"
	"sitecraft/internal/i18n"
	"sitecraft/internal/importer"
	"sitecraft/internal/media"
	"sitecraft/internal/models"
	"sitecraft/internal/modules"
	"sitecraft/internal/notifications"
	"sitecraft/ui"
	"sitecraft/ui/pages"

	"github.com/alexedwards/scs/v2"
	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
)

// Server represents the independent Chi-based SiteCraft HTTP server.
type Server struct {
	Router                     chi.Router
	DB                         *sql.DB
	Queries                    *db.Queries
	Repo                       *data.Repository
	Media                      *media.Service
	SessionMgr                 *scs.SessionManager
	EventBus                   *events.MemoryBus
	AdminModules               *AdminModuleRegistry
	Checker                    *checker.Service
	Importer                   *importer.Importer
	MCPServer                  *ai.MCPServer
	mcpMu                      sync.RWMutex
	mcpTokenHash               string
	bootstrapAdminPasswordHash string
	authMu                     sync.RWMutex
	loginLimiter               *ipRateLimiter
	formLimiter                *ipRateLimiter
	lookupLimiter              *ipRateLimiter
	webhookLimiter             *ipRateLimiter
	sseKeepaliveInterval       time.Duration
	paymentProviderFactory     func(models.SiteSettings) modules.PaymentProvider
	turnstileVerifyURL         string
}

// Config holds runtime server options.
type Config struct {
	DSN        string
	UploadsDir string
	Port       string
}

// New creates and configures the SiteCraft server with routing, middlewares, and services.
func New(database *sql.DB, queries *db.Queries, mediaSvc *media.Service, sessionMgr *scs.SessionManager) (*Server, error) {
	bus := events.Default()

	repo := data.NewRepository(database, queries)
	data.SetGlobalRepository(repo)
	notifications.RegisterSubscribersWithRepo(bus, repo)

	s := &Server{
		Router:                 chi.NewRouter(),
		DB:                     database,
		Queries:                queries,
		Repo:                   repo,
		Media:                  mediaSvc,
		SessionMgr:             sessionMgr,
		EventBus:               bus,
		Importer:               importer.New(repo, mediaSvc),
		loginLimiter:           newIPRateLimiter(5, time.Minute),
		formLimiter:            newIPRateLimiter(10, time.Minute),
		lookupLimiter:          newIPRateLimiter(30, time.Minute),
		webhookLimiter:         newIPRateLimiter(60, time.Minute),
		sseKeepaliveInterval:   25 * time.Second,
		paymentProviderFactory: modules.NewPaymentProvider,
	}
	s.MCPServer = ai.NewMCPServer(repo, s.GetAIProvider)
	s.MCPServer.SetAuthCheck(s.verifyAgentBearerToken)
	s.initBootstrapAdminPassword()

	s.initAdminModules()
	s.Checker = checker.NewService(database, repo, bus, func(id string, st models.SiteSettings) bool {
		return s.AdminModules.IsActive(id, st)
	})
	s.MCPServer.SetChecklistFunc(func(ctx context.Context, st models.SiteSettings) interface{} {
		return s.Checker.GetChecklist(ctx, st)
	})
	s.MCPServer.SetMediaLister(func(ctx context.Context) []ai.MCPMediaItem {
		files := s.scanMediaFilesWithMeta(ctx)
		out := make([]ai.MCPMediaItem, len(files))
		for i, f := range files {
			out[i] = ai.MCPMediaItem{
				Filename:   f.Filename,
				URL:        f.URL,
				ThumbURL:   f.ThumbURL,
				SizeStr:    f.SizeStr,
				Dimensions: f.Dimensions,
				AltText:    f.AltText,
				UsageCount: f.UsageCount,
			}
		}
		return out
	})
	s.setupMiddlewares()
	s.setupRoutes()
	return s, nil
}

func (s *Server) setupMiddlewares() {
	// Standard production middleware stack
	s.Router.Use(middleware.RequestID)
	s.Router.Use(TrustedProxyRealIP)
	s.Router.Use(middleware.Recoverer)
	s.Router.Use(HTTPMaxBodySizeMiddleware)
	s.Router.Use(middleware.Compress(5))
	s.Router.Use(HTTPRequestLoggerMiddleware)

	// Session management
	s.Router.Use(s.SessionMgr.LoadAndSave)

	// SiteCraft core middlewares
	s.Router.Use(HTTPSecurityHeadersMiddleware)
	s.Router.Use(s.HTTPRedirectMiddleware)
	s.Router.Use(HTTPCacheControlMiddleware)
	s.Router.Use(HTTPUTMMiddleware)
	s.Router.Use(HTTPABTestingMiddleware)
	s.Router.Use(i18n.HTTPMiddleware)
}

func (s *Server) setupRoutes() {
	// Static assets from embedded UI
	assetsFS := http.FileServer(http.FS(ui.AssetsFS()))
	s.Router.Handle("/assets/*", http.StripPrefix("/assets/", assetsFS))

	// Media pipeline routes
	if s.Media != nil {
		s.Router.Get("/media/*", s.Media.ServeMediaHandler())
	}

	// 1. Public SSR Pages
	s.Router.Get("/", s.HandleHome)
	s.Router.Get("/blog", s.HandleBlogList)
	s.Router.Get("/blog/{slug}", s.HandleBlogPost)
	s.Router.Get("/sitemap.xml", s.HandleSitemap)
	s.Router.Get("/robots.txt", s.HandleRobotsTxt)
	s.Router.Get("/favicon.ico", s.HandleFavicon)
	s.Router.With(s.lookupLimiter.Middleware).Get("/track", s.HandleTrackerPage)
	s.Router.With(s.lookupLimiter.Middleware).Get("/track/{code}", s.HandleTrackOrder)
	s.Router.Get("/privacy", s.HandlePrivacy)
	s.Router.Get("/terms", s.HandleTerms)
	s.Router.Get("/careers", s.HandleCareers)
	s.Router.With(s.lookupLimiter.Middleware).Get("/invoice", s.HandleInvoice)
	s.Router.With(s.lookupLimiter.Middleware).Get("/invoice/{code}", s.HandleInvoice)
	s.Router.Get("/shop", s.HandleShop)
	s.Router.Get("/vip", s.HandleVIPClub)
	s.Router.Get("/payment/success", s.HandlePaymentSuccess)

	// Health & Liveness probes for Watchdog & Zero-downtime fleet deployments
	s.Router.Get("/health", s.HandleHealth)

	// 2. Interactive HTMX & API Endpoints
	s.Router.Route("/api", func(r chi.Router) {
		r.Get("/health", s.HandleHealth)
		r.Get("/map-frame", s.HandleMapFrame)
		r.Get("/slots", s.HandleSlots)
		r.Get("/resources", s.HandleResources)
		r.Get("/branches", s.HandleBranches)
		r.Get("/booking/calendar.ics", s.HandleDownloadICS)
		r.Get("/booking/action", s.HandleBookingAction)
		r.With(s.lookupLimiter.Middleware).Get("/payment/modal", s.HandlePaymentModal)
		r.Get("/recent-activity", s.HandleRecentActivity)
		r.Get("/lang/{code}", i18n.HandleSetLang)

		crossOriginGuard := http.NewCrossOriginProtection()
		r.Group(func(pub chi.Router) {
			pub.Use(crossOriginGuard.Handler)
			pub.With(s.formLimiter.Middleware).Post("/leads", s.HandleCreateLead)
			pub.With(s.formLimiter.Middleware).Post("/careers/apply", s.HandleApplyVacancy)
			pub.With(s.formLimiter.Middleware).Post("/reviews", s.HandleSubmitReview)
			pub.With(s.formLimiter.Middleware).Post("/cart/checkout", s.HandleCheckout)
			pub.With(s.formLimiter.Middleware).Post("/cart/validate-coupon", s.HandleValidateCoupon)
			pub.With(s.formLimiter.Middleware).Post("/payment/create", s.HandleCreatePayment)
			pub.With(s.formLimiter.Middleware).Post("/chat/send", s.HandleChatMessageSend)
		})
		r.With(s.webhookLimiter.Middleware).Post("/payment/webhook", s.HandlePaymentWebhook)

		// Live chat
		r.Get("/chat/history", s.HandleChatHistory)
		r.Get("/chat/sse", s.HandleChatSSE)

		// Order Tracker
		r.With(s.lookupLimiter.Middleware).Get("/track/status/{code}", s.HandleTrackStatusPartial)
		r.With(s.lookupLimiter.Middleware).Get("/track/sse/{code}", s.HandleTrackSSE)
	})

	// 3. Model Context Protocol (MCP) & Universal AI Agent API (Feature 4)
	s.Router.Group(func(r chi.Router) {
		r.Use(s.RequireAgentAuth)
		r.Get("/api/v1/mcp", s.MCPServer.HandleSSE)
		r.Post("/api/v1/mcp", s.MCPServer.HandleMessage)
		r.Post("/api/v1/mcp/message", s.MCPServer.HandleMessage)
		r.Get("/api/v1/agent/openapi.json", ai.HandleOpenAPI)
		r.Get("/api/v1/agent/info", s.HandleAgentInfo)
		r.Get("/api/v1/agent/articles", s.HandleAgentListArticles)
		r.Post("/api/v1/agent/articles", s.HandleAgentCreateArticle)
		r.Post("/api/v1/agent/seo/generate", s.HandleAgentGenerateSEO)
	})

	// 4. Admin & Client Management Panel
	s.setupAdminRoutes()

	// 5. Custom Multi-Page SEO catch-all (registered last so built-in routes always win)
	s.Router.Get("/{slug}", s.HandleCustomPage)
}

// SetSSEKeepaliveInterval overrides the SSE heartbeat interval (primarily for deterministic tests).
func (s *Server) SetSSEKeepaliveInterval(d time.Duration) {
	if d > 0 {
		s.sseKeepaliveInterval = d
	}
}

// SetPaymentProviderFactory overrides payment provider creation (primarily for testing).
func (s *Server) SetPaymentProviderFactory(fn func(models.SiteSettings) modules.PaymentProvider) {
	if fn != nil {
		s.paymentProviderFactory = fn
	}
}

// SetTurnstileVerifyURL overrides Cloudflare Turnstile siteverify URL (primarily for testing).
func (s *Server) SetTurnstileVerifyURL(u string) {
	s.turnstileVerifyURL = strings.TrimSpace(u)
}

func (s *Server) newPaymentProvider(settings models.SiteSettings) modules.PaymentProvider {
	if s.paymentProviderFactory != nil {
		return s.paymentProviderFactory(settings)
	}
	return modules.NewPaymentProvider(settings)
}

func parseSiteEnvFile(path string) map[string]string {
	f, err := os.Open(filepath.Clean(path)) //nolint:gosec // G703: server-controlled fleet directory path
	if err != nil {
		return nil
	}
	defer f.Close()

	env := make(map[string]string)
	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		k = strings.TrimSpace(k)
		v = strings.TrimSpace(v)
		v = strings.Trim(v, `"'`)
		env[k] = v
	}
	return env
}

func isFleetPIDAlive(pidPath string) (string, bool) {
	raw, err := os.ReadFile(filepath.Clean(pidPath)) //nolint:gosec // G703: server-controlled fleet directory path
	if err != nil {
		return "", false
	}
	pidStr := strings.TrimSpace(string(raw))
	pid, err := strconv.Atoi(pidStr)
	if err != nil || pid <= 0 {
		return "", false
	}
	err = syscall.Kill(pid, 0)
	if err == nil || errors.Is(err, syscall.EPERM) {
		return pidStr, true
	}
	return "", false
}

func (s *Server) loadFleetState() ([]models.FleetSite, models.FleetStats) {
	fleetDir := strings.TrimSpace(os.Getenv("SITECRAFT_FLEET_DIR"))
	if fleetDir == "" {
		fleetDir = "fleet_sites"
	}

	entries, err := os.ReadDir(fleetDir)
	if err != nil {
		return []models.FleetSite{}, models.FleetStats{}
	}

	var sites []models.FleetSite
	var stats models.FleetStats
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		sitePath := filepath.Join(fleetDir, entry.Name())
		env := parseSiteEnvFile(filepath.Join(sitePath, "site.env"))
		if env == nil {
			continue
		}

		siteID := env["SITE_ID"]
		if siteID == "" {
			siteID = entry.Name()
		}
		port := env["PORT"]
		status := "stopped"
		pidStr, alive := isFleetPIDAlive(filepath.Join(sitePath, "app.pid"))
		if alive {
			status = "running"
			stats.RunningSites++
		} else {
			stats.StoppedSites++
		}

		var siteURL, adminURL string
		if port != "" {
			siteURL = "http://127.0.0.1:" + port
			adminURL = siteURL + "/admin"
		}

		sites = append(sites, models.FleetSite{
			SiteID:     siteID,
			Preset:     env["PRESET"],
			Theme:      env["THEME"],
			Port:       port,
			AdminEmail: env["ADMIN_EMAIL"],
			CreatedAt:  env["CREATED_AT"],
			Status:     status,
			PID:        pidStr,
			URL:        siteURL,
			AdminURL:   adminURL,
		})
	}

	sort.Slice(sites, func(i, j int) bool {
		return sites[i].SiteID < sites[j].SiteID
	})
	stats.TotalSites = len(sites)
	return sites, stats
}

func (s *Server) HandleFleetDashboard(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	settings, _ := s.Repo.GetSiteSettings(ctx)
	sites, stats := s.loadFleetState()
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_ = pages.FleetDashboardPage(settings, sites, stats).Render(ctx, w)
}

var serverStartTime = time.Now()

// HandleHealth returns HTTP 200 OK if server and database are healthy.
func (s *Server) HandleHealth(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()

	if err := s.DB.PingContext(ctx); err != nil {
		slog.Error("health check database ping failed", "error", err)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusServiceUnavailable)
		_ = json.NewEncoder(w).Encode(map[string]interface{}{
			"status":   "error",
			"database": "disconnected",
		})
		return
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(map[string]interface{}{
		"status":    "ok",
		"database":  "connected",
		"timestamp": time.Now().UTC().Format(time.RFC3339),
		"uptime":    time.Since(serverStartTime).String(),
	})
}

// NewHTTPServer builds the configured *http.Server with defensive header/idle timeouts
// while preserving zero WriteTimeout so long-lived SSE streams stay uninterrupted.
func (s *Server) NewHTTPServer(addr string) *http.Server {
	if addr == "" {
		addr = ":8090"
	}
	return &http.Server{
		Addr:              addr,
		Handler:           s.Router,
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       120 * time.Second,
		MaxHeaderBytes:    1 << 20,
	}
}

// Start runs the HTTP listener on the configured address.
func (s *Server) Start(addr string) error {
	return s.StartWithContext(context.Background(), addr)
}

// StartWithContext runs the HTTP listener with graceful shutdown on context cancellation.
func (s *Server) StartWithContext(ctx context.Context, addr string) error {
	httpServer := s.NewHTTPServer(addr)

	errChan := make(chan error, 1)
	go func() {
		slog.Info("Starting SiteCraft HTTP Server (Chi + SQLite/Postgres + Templ)", "addr", addr)
		if err := httpServer.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			errChan <- err
		}
		close(errChan)
	}()

	select {
	case err := <-errChan:
		return err
	case <-ctx.Done():
		slog.Info("Shutting down HTTP server gracefully...")
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()

		var shutdownErr error
		if err := httpServer.Shutdown(shutdownCtx); err != nil {
			slog.Error("HTTP server shutdown error", "error", err)
			shutdownErr = err
		}

		if s.EventBus != nil {
			if err := s.EventBus.Shutdown(shutdownCtx); err != nil {
				slog.Error("EventBus shutdown error", "error", err)
			}
		}

		return shutdownErr
	}
}

// GetAIProvider returns an initialized LLMProvider based on current site settings.
func (s *Server) GetAIProvider(ctx context.Context) (ai.LLMProvider, error) {
	settings, err := s.Repo.GetSiteSettings(ctx)
	if err != nil {
		return nil, err
	}

	apiKey := settings.AIAPIKeyEncrypted
	if apiKey != "" {
		if strings.HasPrefix(apiKey, "enc:v1:") {
			decrypted, err := ai.Decrypt(apiKey)
			if err != nil {
				return nil, fmt.Errorf("failed to decrypt AI API key: %w", err)
			}
			apiKey = decrypted
		} else if decrypted, err := ai.Decrypt(apiKey); err == nil {
			apiKey = decrypted
		}
	}

	return ai.NewProvider(ai.Config{
		Provider:  settings.AIProvider,
		BaseURL:   settings.AIBaseURL,
		APIKey:    apiKey,
		ModelName: settings.AIModelName,
		ProxyURL:  settings.AIProxyURL,
		FolderID:  settings.AIFolderID,
	})
}

