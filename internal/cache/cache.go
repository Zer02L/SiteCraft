package cache

import (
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
	settings              models.SiteSettings
	content               models.SiteContent
	services              []models.ServiceItem
	blocksByPage          map[string][]models.PageBlock
	articles              []models.ArticleItem
	recentActivity        []models.RecentActivityItem
	recentActivityExpires time.Time
	redirectsPtr          atomic.Pointer[redirectSnapshot]
	settingsSet           bool
	contentSet            bool
	servicesSet           bool
	articlesSet           bool
}

var defaultStore = &Store{}

func GetStore() *Store {
	return defaultStore
}

func (s *Store) GetSettings() (models.SiteSettings, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.settings, s.settingsSet
}

func (s *Store) SetSettings(settings models.SiteSettings) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.settings = settings
	s.settingsSet = true
}

func (s *Store) InvalidateSettings() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.settingsSet = false
}

func (s *Store) GetContent() (models.SiteContent, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.content, s.contentSet
}

func (s *Store) SetContent(content models.SiteContent) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.content = content
	s.contentSet = true
}

func (s *Store) InvalidateContent() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.contentSet = false
}

func (s *Store) GetServices() ([]models.ServiceItem, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if !s.servicesSet {
		return nil, false
	}
	out := make([]models.ServiceItem, len(s.services))
	copy(out, s.services)
	return out, true
}

func (s *Store) SetServices(services []models.ServiceItem) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.services = make([]models.ServiceItem, len(services))
	copy(s.services, services)
	s.servicesSet = true
}

func (s *Store) InvalidateServices() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.servicesSet = false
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

// GetBlocksForPage returns a copy of cached blocks for the given pageID ("" for home).
func (s *Store) GetBlocksForPage(pageID string) ([]models.PageBlock, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.blocksByPage == nil {
		return nil, false
	}
	src, ok := s.blocksByPage[pageID]
	if !ok {
		return nil, false
	}
	out := make([]models.PageBlock, len(src))
	copy(out, src)
	return out, true
}

// SetBlocksForPage stores a defensive copy of blocks under pageID ("" for home).
func (s *Store) SetBlocksForPage(pageID string, blocks []models.PageBlock) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.blocksByPage == nil {
		s.blocksByPage = make(map[string][]models.PageBlock)
	}
	cp := make([]models.PageBlock, len(blocks))
	copy(cp, blocks)
	s.blocksByPage[pageID] = cp
}

// InvalidateBlocksForPage clears cached blocks for a single pageID ("" or "home" clears home).
func (s *Store) InvalidateBlocksForPage(pageID string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.blocksByPage == nil {
		return
	}
	if pageID == "home" {
		pageID = ""
	}
	delete(s.blocksByPage, pageID)
}

func (s *Store) GetArticles() ([]models.ArticleItem, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if !s.articlesSet {
		return nil, false
	}
	out := make([]models.ArticleItem, len(s.articles))
	copy(out, s.articles)
	return out, true
}

func (s *Store) SetArticles(articles []models.ArticleItem) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.articles = make([]models.ArticleItem, len(articles))
	copy(s.articles, articles)
	s.articlesSet = true
}

func (s *Store) InvalidateArticles() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.articlesSet = false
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
	s.mu.Lock()
	defer s.mu.Unlock()
	s.settingsSet = false
	s.contentSet = false
	s.servicesSet = false
	s.blocksByPage = nil
	s.articlesSet = false
	s.redirectsPtr.Store(nil)
	s.recentActivity = nil
	s.recentActivityExpires = time.Time{}
}
