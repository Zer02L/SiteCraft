package server

import (
	"context"
	"net/http"
	"sort"

	"sitecraft/internal/models"
)

// AdminModule defines an independent pluggable client admin panel module.
type AdminModule struct {
	ID         string
	Title      string
	Order      int
	Route      string
	BadgeClass string
	IsEnabled  func(s models.SiteSettings) bool
	Badge      func(ctx context.Context, s *Server) (int, string)
	TabHandler http.HandlerFunc
}

// AdminModuleRegistry manages registered administrative modules.
type AdminModuleRegistry struct {
	modules   map[string]AdminModule
	overrides map[string]bool
}

// NewAdminModuleRegistry creates an empty registry.
func NewAdminModuleRegistry() *AdminModuleRegistry {
	return &AdminModuleRegistry{
		modules:   make(map[string]AdminModule),
		overrides: make(map[string]bool),
	}
}

// Register adds a module to the registry.
func (r *AdminModuleRegistry) Register(m AdminModule) {
	if m.Route == "" {
		m.Route = "/client/tab/" + m.ID
	}
	r.modules[m.ID] = m
}

// SetEnabled explicitly enables or disables a module programmatically or via configuration.
func (r *AdminModuleRegistry) SetEnabled(id string, enabled bool) {
	r.overrides[id] = enabled
}

// Get finds a module by its identifier.
func (r *AdminModuleRegistry) Get(id string) (AdminModule, bool) {
	m, ok := r.modules[id]
	return m, ok
}

// IsActive checks if a module is registered and enabled for the given settings.
func (r *AdminModuleRegistry) IsActive(id string, settings models.SiteSettings) bool {
	m, ok := r.modules[id]
	if !ok {
		return false
	}
	if enabled, exists := r.overrides[id]; exists && !enabled {
		return false
	}
	if !settings.IsModuleActive(id) {
		return false
	}
	if m.IsEnabled != nil && !m.IsEnabled(settings) {
		return false
	}
	return true
}

// GetActive returns a sorted list of active UI tab modules for rendering.
func (r *AdminModuleRegistry) GetActive(ctx context.Context, s *Server, settings models.SiteSettings) []models.AdminTabModule {
	return r.GetActiveWithCounts(ctx, s, settings, nil)
}

// GetActiveWithCounts returns sorted active modules, reusing precomputed badge counts when supplied.
func (r *AdminModuleRegistry) GetActiveWithCounts(ctx context.Context, s *Server, settings models.SiteSettings, counts map[string]int) []models.AdminTabModule {
	var list []models.AdminTabModule
	for _, m := range r.modules {
		if !r.IsActive(m.ID, settings) {
			continue
		}

		badgeCount := 0
		badgeClass := ""
		if precomputed, ok := counts[m.ID]; ok {
			badgeCount = precomputed
			badgeClass = m.BadgeClass
		} else if m.Badge != nil {
			badgeCount, badgeClass = m.Badge(ctx, s)
		}

		list = append(list, models.AdminTabModule{
			ID:         m.ID,
			Title:      m.Title,
			Route:      m.Route,
			BadgeCount: badgeCount,
			BadgeClass: badgeClass,
			Order:      m.Order,
		})
	}

	sort.Slice(list, func(i, j int) bool {
		return list[i].Order < list[j].Order
	})

	return list
}

// initAdminModules registers the default built-in client modules.
func (s *Server) initAdminModules() {
	if s.AdminModules == nil {
		s.AdminModules = NewAdminModuleRegistry()
	}

	// 1. Leads
	const leadsBadgeClass = "bg-admin-warning-muted text-admin-warning border-admin-warning-border"
	const ordersBadgeClass = "bg-admin-accent-muted text-admin-accent border-admin-accent-border"
	const neutralBadgeClass = "bg-admin-surface-muted text-admin-content-muted border-admin-border"

	s.AdminModules.Register(AdminModule{
		ID:         "leads",
		Title:      "Входящие заявки",
		Order:      10,
		BadgeClass: leadsBadgeClass,
		Badge: func(ctx context.Context, s *Server) (int, string) {
			count, err := s.Queries.CountLeads(ctx)
			if err != nil {
				return 0, ""
			}
			return int(count), leadsBadgeClass
		},
		TabHandler: s.HandleAdminTabLeads,
	})

	// 2. Orders & Tracker (On-Demand)
	s.AdminModules.Register(AdminModule{
		ID:         "orders",
		Title:      "Заказы и трекер",
		Order:      14,
		BadgeClass: ordersBadgeClass,
		IsEnabled: func(st models.SiteSettings) bool {
			return st.EnableCart || st.EnableTracker || st.EnablePayment
		},
		Badge: func(ctx context.Context, s *Server) (int, string) {
			count, err := s.Queries.CountOrders(ctx)
			if err != nil {
				return 0, ""
			}
			return int(count), ordersBadgeClass
		},
		TabHandler: s.HandleAdminTabOrders,
	})

	// 2b. Visual Editor & Blocks (Конструктор & Дизайн)
	s.AdminModules.Register(AdminModule{
		ID:         "blocks",
		Title:      "Конструктор & Дизайн",
		Order:      15,
		TabHandler: s.HandleAdminTabBlocks,
	})

	// 3. Contacts
	s.AdminModules.Register(AdminModule{
		ID:         "contacts",
		Title:      "Контакты и реквизиты",
		Order:      45,
		TabHandler: s.HandleAdminTabContacts,
	})

	// 4. Services
	s.AdminModules.Register(AdminModule{
		ID:         "services",
		Title:      "Услуги и цены",
		Order:      30,
		BadgeClass: neutralBadgeClass,
		Badge: func(ctx context.Context, s *Server) (int, string) {
			count, err := s.Queries.CountServices(ctx)
			if err != nil {
				return 0, ""
			}
			return int(count), neutralBadgeClass
		},
		TabHandler: s.HandleAdminTabServices,
	})

	// 4b. Coupons (On-Demand)
	s.AdminModules.Register(AdminModule{
		ID:         "coupons",
		Title:      "Промокоды",
		Order:      32,
		BadgeClass: neutralBadgeClass,
		IsEnabled: func(st models.SiteSettings) bool {
			return st.EnableCart
		},
		Badge: func(ctx context.Context, s *Server) (int, string) {
			count, err := s.Queries.CountCoupons(ctx)
			if err != nil {
				return 0, ""
			}
			return int(count), neutralBadgeClass
		},
		TabHandler: s.HandleAdminTabCoupons,
	})

	// 5. Articles / Blog
	s.AdminModules.Register(AdminModule{
		ID:         "articles",
		Title:      "Блог и статьи",
		Order:      40,
		BadgeClass: neutralBadgeClass,
		IsEnabled: func(st models.SiteSettings) bool {
			return st.EnableBlog
		},
		Badge: func(ctx context.Context, s *Server) (int, string) {
			count, err := s.Queries.CountArticles(ctx)
			if err != nil {
				return 0, ""
			}
			return int(count), neutralBadgeClass
		},
		TabHandler: s.HandleAdminTabArticles,
	})

	// 6. Media Library
	s.AdminModules.Register(AdminModule{
		ID:         "media",
		Title:      "Медиатека",
		Order:      42,
		TabHandler: s.HandleAdminTabMedia,
	})

	// 6b. Careers / Vacancies (On-Demand)
	s.AdminModules.Register(AdminModule{
		ID:         "careers",
		Title:      "Вакансии",
		Order:      44,
		BadgeClass: neutralBadgeClass,
		IsEnabled: func(st models.SiteSettings) bool {
			return st.EnableCareers
		},
		Badge: func(ctx context.Context, s *Server) (int, string) {
			count, err := s.Queries.CountVacancies(ctx)
			if err != nil {
				return 0, ""
			}
			return int(count), neutralBadgeClass
		},
		TabHandler: s.HandleAdminTabCareers,
	})

	// 7. Reviews
	s.AdminModules.Register(AdminModule{
		ID:         "reviews",
		Title:      "Отзывы клиентов",
		Order:      12,
		BadgeClass: neutralBadgeClass,
		Badge: func(ctx context.Context, s *Server) (int, string) {
			count, err := s.Queries.CountReviews(ctx)
			if err != nil {
				return 0, ""
			}
			return int(count), neutralBadgeClass
		},
		TabHandler: s.HandleAdminTabReviews,
	})

	// 8. AI Engine & Universal MCP (Feature 4)
	s.AdminModules.Register(AdminModule{
		ID:    "ai",
		Title: "ИИ Ассистент & MCP",
		Order: 50,
		Badge: func(ctx context.Context, s *Server) (int, string) {
			settings, err := s.Repo.GetSiteSettings(ctx)
			if err != nil || settings.AIProvider == "" {
				return 0, ""
			}
			return 1, "bg-admin-success-muted text-admin-success border-admin-success-border"
		},
		TabHandler: s.HandleAdminTabAI,
	})

	// 9. WordPress Importer & 301 Redirects (Feature 3)
	s.AdminModules.Register(AdminModule{
		ID:    "importer",
		Title: "Миграция & Редиректы",
		Order: 60,
		Badge: func(ctx context.Context, s *Server) (int, string) {
			count, err := s.Repo.CountRedirects(ctx)
			if err != nil || count == 0 {
				return 0, ""
			}
			return int(count), "bg-admin-accent-muted text-admin-accent border-admin-accent-border"
		},
		TabHandler: s.HandleAdminTabImporter,
	})

	// 10. Site Settings & SEO
	s.AdminModules.Register(AdminModule{
		ID:         "settings",
		Title:      "Настройки и SEO",
		Order:      65,
		TabHandler: s.HandleAdminTabSettings,
	})

	// 11. Security
	s.AdminModules.Register(AdminModule{
		ID:         "security",
		Title:      "Безопасность",
		Order:      70,
		TabHandler: s.HandleAdminTabSecurity,
	})

	// 12. Fleet / Cluster Integrations
	s.AdminModules.Register(AdminModule{
		ID:    "fleet",
		Title: "Интеграции и Fleet",
		Order: 75,
		IsEnabled: func(st models.SiteSettings) bool {
			return st.EnableFleet
		},
		TabHandler: s.HandleAdminTabFleet,
	})
}

// RequireModule wraps an HTTP handler and checks if the given module is enabled.
// Returns 404 Not Found if disabled, hiding the module existence for security.
func (s *Server) RequireModule(moduleID string, handler http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		settings, err := s.Repo.GetSiteSettings(r.Context())
		if err != nil || !s.AdminModules.IsActive(moduleID, settings) {
			http.NotFound(w, r)
			return
		}
		handler(w, r)
	}
}

// RequireModuleGroup returns a Chi middleware ensuring the module is active.
func (s *Server) RequireModuleGroup(moduleID string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			settings, err := s.Repo.GetSiteSettings(r.Context())
			if err != nil || !s.AdminModules.IsActive(moduleID, settings) {
				http.NotFound(w, r)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

// ResolveActiveTab selects the requested tab if active, or falls back to the first available active module.
func (s *Server) ResolveActiveTab(requested string, active []models.AdminTabModule) string {
	for _, m := range active {
		if m.ID == requested {
			return requested
		}
	}
	if len(active) > 0 {
		return active[0].ID
	}
	return "leads"
}
