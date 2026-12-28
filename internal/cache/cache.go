package cache

import (
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"sitecraft/internal/models"
)

type redirectSnapshot struct {
	rules map[string]models.RedirectRule
}

type Store struct {
	mu                    sync.RWMutex
	settingsPtr           atomic.Pointer[models.SiteSettings]
	contentPtr            atomic.Pointer[models.SiteContent]
	servicesPtr           atomic.Pointer[[]models.ServiceItem]
	articlesPtr           atomic.Pointer[[]models.ArticleItem]
	blocksByPage          map[string][]models.PageBlock
	recentActivity        []models.RecentActivityItem
	recentActivityExpires time.Time
	redirectsPtr          atomic.Pointer[redirectSnapshot]
}

func normalizePageKey(pageID string) string {
	if pageID == "home" {
		return ""
	}
	return pageID
}

var defaultStore = &Store{}

func GetStore() *Store {
	return defaultStore
}

func (s *Store) GetSettings() (models.SiteSettings, bool) {
	if ptr := s.settingsPtr.Load(); ptr != nil {
		return *ptr, true
	}
	return models.SiteSettings{}, false
}

func (s *Store) SetSettings(settings models.SiteSettings) {
	cp := settings
	s.settingsPtr.Store(&cp)
}

func (s *Store) InvalidateSettings() {
	s.settingsPtr.Store(nil)
}

func (s *Store) GetContent() (models.SiteContent, bool) {
	if ptr := s.contentPtr.Load(); ptr != nil {
		return *ptr, true
	}
	return models.SiteContent{}, false
}

func (s *Store) SetContent(content models.SiteContent) {
	cp := content
	s.contentPtr.Store(&cp)
}

func (s *Store) InvalidateContent() {
	s.contentPtr.Store(nil)
}

func (s *Store) GetServices() ([]models.ServiceItem, bool) {
	ptr := s.servicesPtr.Load()
	if ptr == nil {
		return nil, false
	}
	return slices.Clone(*ptr), true
}

func (s *Store) SetServices(services []models.ServiceItem) {
	cp := slices.Clone(services)
	s.servicesPtr.Store(&cp)
}

func (s *Store) InvalidateServices() {
	s.servicesPtr.Store(nil)
}

func (s *Store) GetBlocks() ([]models.PageBlock, bool) {
	return s.GetBlocksForPage("")
}

func (s *Store) SetBlocks(blocks []models.PageBlock) {
	s.SetBlocksForPage("", blocks)
}

func (s *Store) InvalidateBlocks() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.blocksByPage = nil
}

// GetBlocksForPage returns a copy of cached blocks for the given pageID ("" or "home" for home).
func (s *Store) GetBlocksForPage(pageID string) ([]models.PageBlock, bool) {
	key := normalizePageKey(pageID)
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.blocksByPage == nil {
		return nil, false
	}
	src, ok := s.blocksByPage[key]
	if !ok {
		return nil, false
	}
	return slices.Clone(src), true
}

// SetBlocksForPage stores a defensive copy of blocks under pageID ("" or "home" for home).
func (s *Store) SetBlocksForPage(pageID string, blocks []models.PageBlock) {
	key := normalizePageKey(pageID)
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.blocksByPage == nil {
		s.blocksByPage = make(map[string][]models.PageBlock)
	}
	s.blocksByPage[key] = slices.Clone(blocks)
}

// InvalidateBlocksForPage clears cached blocks for a single pageID ("" or "home" clears home).
func (s *Store) InvalidateBlocksForPage(pageID string) {
	key := normalizePageKey(pageID)
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.blocksByPage == nil {
		return
	}
	delete(s.blocksByPage, key)
}

func (s *Store) GetArticles() ([]models.ArticleItem, bool) {
	ptr := s.articlesPtr.Load()
	if ptr == nil {
		return nil, false
	}
	return slices.Clone(*ptr), true
}

func (s *Store) SetArticles(articles []models.ArticleItem) {
	cp := slices.Clone(articles)
	s.articlesPtr.Store(&cp)
}

func (s *Store) InvalidateArticles() {
	s.articlesPtr.Store(nil)
}

func (s *Store) GetRecentActivity() ([]models.RecentActivityItem, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if time.Now().After(s.recentActivityExpires) || len(s.recentActivity) == 0 {
		return nil, false
	}
	out := make([]models.RecentActivityItem, len(s.recentActivity))
	copy(out, s.recentActivity)
	return out, true
}

func (s *Store) SetRecentActivity(items []models.RecentActivityItem, ttl time.Duration) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.recentActivity = make([]models.RecentActivityItem, len(items))
	copy(s.recentActivity, items)
	s.recentActivityExpires = time.Now().Add(ttl)
}

func (s *Store) InvalidateRecentActivity() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.recentActivity = nil
	s.recentActivityExpires = time.Time{}
}

func (s *Store) GetRedirects() (map[string]models.RedirectRule, bool) {
	snap := s.redirectsPtr.Load()
	if snap == nil {
		return nil, false
	}
	out := make(map[string]models.RedirectRule, len(snap.rules))
	for k, v := range snap.rules {
		out[k] = v
	}
	return out, true
}

// RedirectsStats reports whether the redirect cache has been populated and how many keys are indexed.
func (s *Store) RedirectsStats() (loaded bool, count int) {
	snap := s.redirectsPtr.Load()
	if snap == nil {
		return false, 0
	}
	return true, len(snap.rules)
}

// LookupRedirect performs a lock-free, zero-copy read against the immutable redirect snapshot.
func (s *Store) LookupRedirect(keys ...string) (rule models.RedirectRule, found bool, loaded bool) {
	snap := s.redirectsPtr.Load()
	if snap == nil {
		return models.RedirectRule{}, false, false
	}
	if len(snap.rules) == 0 {
		return models.RedirectRule{}, false, true
	}
	for _, k := range keys {
		if k == "" {
			continue
		}
		if r, ok := snap.rules[k]; ok {
			return r, true, true
		}
	}
	return models.RedirectRule{}, false, true
}

func (s *Store) SetRedirects(rules map[string]models.RedirectRule) {
	cp := make(map[string]models.RedirectRule, len(rules))
	for k, v := range rules {
		cp[k] = v
	}
	s.redirectsPtr.Store(&redirectSnapshot{rules: cp})
}

func (s *Store) InvalidateRedirects() {
	s.redirectsPtr.Store(nil)
}

func (s *Store) InvalidateAll() {
	s.settingsPtr.Store(nil)
	s.contentPtr.Store(nil)
	s.servicesPtr.Store(nil)
	s.articlesPtr.Store(nil)
	s.redirectsPtr.Store(nil)
	s.mu.Lock()
	defer s.mu.Unlock()
	s.blocksByPage = nil
	s.recentActivity = nil
	s.recentActivityExpires = time.Time{}
}
