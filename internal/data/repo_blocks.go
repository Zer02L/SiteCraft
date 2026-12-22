package data

import (
	"context"
	"encoding/json"
	"fmt"

	"sitecraft/internal/db"
	"sitecraft/internal/models"

	"github.com/google/uuid"
)

func mapPageBlocks(rows []db.PageBlock) []models.PageBlock {
	blocks := make([]models.PageBlock, len(rows))
	for i, row := range rows {
		var payload map[string]interface{}
		if row.Payload != "" {
			_ = json.Unmarshal([]byte(row.Payload), &payload)
		}
		blocks[i] = models.PageBlock{
			ID:      row.ID,
			PageID:  row.PageID,
			Type:    row.Type,
			Title:   row.Title,
			Content: row.Content,
			Order:   int(row.OrderIndex),
			Active:  row.Active == 1,
			Payload: payload,
		}
	}
	return blocks
}

func mapCustomPage(row db.Page) models.CustomPage {
	return models.CustomPage{
		ID:             row.ID,
		Slug:           row.Slug,
		Title:          row.Title,
		SEOTitle:       row.SeoTitle,
		SEODescription: row.SeoDescription,
		IsPublished:    row.IsPublished == 1,
		CreatedAt:      row.CreatedAt,
		UpdatedAt:      row.UpdatedAt,
	}
}

func normalizeCachePageID(pageID string) string {
	if pageID == "home" {
		return ""
	}
	return pageID
}

// GetPageBlocks returns active home page blocks ordered by index.
func (r *Repository) GetPageBlocks(ctx context.Context) ([]models.PageBlock, error) {
	c := r.Cache()
	if cached, ok := c.GetBlocksForPage(""); ok {
		return cached, nil
	}

	rows, err := r.queries.ListHomePageBlocks(ctx)
	if err != nil {
		return nil, err
	}

	blocks := mapPageBlocks(rows)
	c.SetBlocksForPage("", blocks)
	return blocks, nil
}

// GetPageBlocksByPageID returns active blocks strictly belonging to pageID ("" or "home" selects home page).
func (r *Repository) GetPageBlocksByPageID(ctx context.Context, pageID string) ([]models.PageBlock, error) {
	cacheKey := normalizeCachePageID(pageID)
	if cacheKey == "" {
		return r.GetPageBlocks(ctx)
	}
	c := r.Cache()
	if cached, ok := c.GetBlocksForPage(cacheKey); ok {
		return cached, nil
	}

	rows, err := r.queries.ListPageBlocksByPageID(ctx, pageID)
	if err != nil {
		return nil, err
	}
	blocks := mapPageBlocks(rows)
	c.SetBlocksForPage(cacheKey, blocks)
	return blocks, nil
}

// GetAllPageBlocks returns all home page blocks (both active and inactive) ordered by index for admin panel.
func (r *Repository) GetAllPageBlocks(ctx context.Context) ([]models.PageBlock, error) {
	rows, err := r.queries.ListAllHomePageBlocks(ctx)
	if err != nil {
		return nil, err
	}
	return mapPageBlocks(rows), nil
}

// GetAllPageBlocksByPageID returns all blocks (active and inactive) for the given pageID.
func (r *Repository) GetAllPageBlocksByPageID(ctx context.Context, pageID string) ([]models.PageBlock, error) {
	if normalizeCachePageID(pageID) == "" {
		return r.GetAllPageBlocks(ctx)
	}
	rows, err := r.queries.ListAllPageBlocksByPageID(ctx, pageID)
	if err != nil {
		return nil, err
	}
	return mapPageBlocks(rows), nil
}

// GetPageBlockByID retrieves a page block by ID.
func (r *Repository) GetPageBlockByID(ctx context.Context, id string) (models.PageBlock, error) {
	row, err := r.queries.GetPageBlockByID(ctx, id)
	if err != nil {
		return models.PageBlock{}, err
	}
	var payload map[string]interface{}
	if row.Payload != "" {
		_ = json.Unmarshal([]byte(row.Payload), &payload)
	}
	return models.PageBlock{
		ID:      row.ID,
		PageID:  row.PageID,
		Type:    row.Type,
		Title:   row.Title,
		Content: row.Content,
		Order:   int(row.OrderIndex),
		Active:  row.Active == 1,
		Payload: payload,
	}, nil
}

// CreatePageBlock inserts a page block and invalidates blocks cache.
func (r *Repository) CreatePageBlock(ctx context.Context, block models.PageBlock) (models.PageBlock, error) {
	if block.ID == "" {
		block.ID = uuid.New().String()
	}
	if block.Type == "rich_text" || block.Type == "html" {
		block.Content = SanitizeArticleHTML(block.Content)
	}
	payloadBytes, _ := json.Marshal(block.Payload)
	act := int64(1)
	if !block.Active {
		act = 0
	}
	_, err := r.queries.CreatePageBlock(ctx, db.CreatePageBlockParams{
		ID:         block.ID,
		PageID:     block.PageID,
		Type:       block.Type,
		Title:      block.Title,
		Content:    block.Content,
		OrderIndex: int64(block.Order),
		Active:     act,
		Payload:    string(payloadBytes),
	})
	if err != nil {
		return block, err
	}
	r.Cache().InvalidateBlocksForPage(block.PageID)
	return block, nil
}

// CreatePage inserts a new page into the pages table.
func (r *Repository) CreatePage(ctx context.Context, slug, title, seoTitle, seoDescription string, isPublished int64) (db.Page, error) {
	return r.queries.CreatePage(ctx, db.CreatePageParams{
		ID:             uuid.New().String(),
		Slug:           slug,
		Title:          title,
		SeoTitle:       seoTitle,
		SeoDescription: seoDescription,
		IsPublished:    isPublished,
	})
}

// ListPages returns all custom pages ordered by creation date descending.
func (r *Repository) ListPages(ctx context.Context) ([]models.CustomPage, error) {
	rows, err := r.queries.ListPages(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]models.CustomPage, len(rows))
	for i, row := range rows {
		out[i] = mapCustomPage(row)
	}
	return out, nil
}

// GetPageBySlug loads a custom page by its URL slug.
func (r *Repository) GetPageBySlug(ctx context.Context, slug string) (models.CustomPage, error) {
	row, err := r.queries.GetPageBySlug(ctx, slug)
	if err != nil {
		return models.CustomPage{}, err
	}
	return mapCustomPage(row), nil
}

// GetPageByID loads a custom page by ID.
func (r *Repository) GetPageByID(ctx context.Context, id string) (models.CustomPage, error) {
	row, err := r.queries.GetPageByID(ctx, id)
	if err != nil {
		return models.CustomPage{}, err
	}
	return mapCustomPage(row), nil
}

// UpdatePage updates a custom page's metadata and publish status.
func (r *Repository) UpdatePage(ctx context.Context, page models.CustomPage) (models.CustomPage, error) {
	pub := int64(0)
	if page.IsPublished {
		pub = 1
	}
	row, err := r.queries.UpdatePage(ctx, db.UpdatePageParams{
		ID:             page.ID,
		Slug:           page.Slug,
		Title:          page.Title,
		SeoTitle:       page.SEOTitle,
		SeoDescription: page.SEODescription,
		IsPublished:    pub,
	})
	if err != nil {
		return models.CustomPage{}, err
	}
	return mapCustomPage(row), nil
}

// DeletePage deletes a custom page and all of its blocks atomically.
func (r *Repository) DeletePage(ctx context.Context, id string) error {
	tx, err := r.rawDB.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("failed to begin transaction: %w", err)
	}
	defer tx.Rollback()

	qtx := r.queries.WithTxAware(tx)
	if err := qtx.DeletePageBlocksByPageID(ctx, id); err != nil {
		return fmt.Errorf("failed to delete page blocks: %w", err)
	}
	if err := qtx.DeletePage(ctx, id); err != nil {
		return fmt.Errorf("failed to delete page: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("failed to commit transaction: %w", err)
	}
	r.Cache().InvalidateBlocksForPage(id)
	return nil
}

// SaveBlockRevision saves a snapshot of a page block and trims history to the latest 10 entries.
func (r *Repository) SaveBlockRevision(ctx context.Context, existing db.PageBlock) error {
	_, err := r.queries.CreateBlockRevision(ctx, db.CreateBlockRevisionParams{
		ID:      uuid.New().String(),
		BlockID: existing.ID,
		Title:   existing.Title,
		Content: existing.Content,
		Payload: existing.Payload,
	})
	if err != nil {
		return err
	}
	return r.queries.DeleteOldBlockRevisions(ctx, db.DeleteOldBlockRevisionsParams{
		BlockID:   existing.ID,
		BlockID_2: existing.ID,
	})
}

// ListBlockRevisions returns up to 10 most recent historical snapshots for blockID.
func (r *Repository) ListBlockRevisions(ctx context.Context, blockID string) ([]models.PageBlockRevision, error) {
	rows, err := r.queries.ListBlockRevisions(ctx, blockID)
	if err != nil {
		return nil, err
	}
	out := make([]models.PageBlockRevision, len(rows))
	for i, row := range rows {
		var payload map[string]interface{}
		if row.Payload != "" {
			_ = json.Unmarshal([]byte(row.Payload), &payload)
		}
		out[i] = models.PageBlockRevision{
			ID:        row.ID,
			BlockID:   row.BlockID,
			Title:     row.Title,
			Content:   row.Content,
			Payload:   payload,
			CreatedAt: row.CreatedAt,
		}
	}
	return out, nil
}

// RevertBlockToRevision restores a block's title, content, and payload from a saved revision
// after saving the current state as a new revision so Undo itself is reversible.
func (r *Repository) RevertBlockToRevision(ctx context.Context, blockID, revID string) (models.PageBlock, error) {
	rev, err := r.queries.GetBlockRevisionByID(ctx, db.GetBlockRevisionByIDParams{
		ID:      revID,
		BlockID: blockID,
	})
	if err != nil {
		return models.PageBlock{}, err
	}
	existing, err := r.queries.GetPageBlockByID(ctx, blockID)
	if err != nil {
		return models.PageBlock{}, err
	}
	if err := r.SaveBlockRevision(ctx, existing); err != nil {
		return models.PageBlock{}, err
	}
	updated, err := r.queries.UpdatePageBlock(ctx, db.UpdatePageBlockParams{
		ID:         existing.ID,
		Type:       existing.Type,
		Title:      rev.Title,
		Content:    rev.Content,
		OrderIndex: existing.OrderIndex,
		Active:     existing.Active,
		Payload:    rev.Payload,
	})
	if err != nil {
		return models.PageBlock{}, err
	}
	r.Cache().InvalidateBlocksForPage(existing.PageID)
	var payload map[string]interface{}
	if updated.Payload != "" {
		_ = json.Unmarshal([]byte(updated.Payload), &payload)
	}
	return models.PageBlock{
		ID:      updated.ID,
		PageID:  updated.PageID,
		Type:    updated.Type,
		Title:   updated.Title,
		Content: updated.Content,
		Order:   int(updated.OrderIndex),
		Active:  updated.Active == 1,
		Payload: payload,
	}, nil
}

// TogglePageBlock toggles block visibility and invalidates blocks cache.
func (r *Repository) TogglePageBlock(ctx context.Context, id string) error {
	block, err := r.queries.GetPageBlockByID(ctx, id)
	if err != nil {
		return err
	}
	newActive := int64(1)
	if block.Active == 1 {
		newActive = 0
	}
	_, err = r.queries.UpdatePageBlock(ctx, db.UpdatePageBlockParams{
		ID:         block.ID,
		Type:       block.Type,
		Title:      block.Title,
		Content:    block.Content,
		OrderIndex: block.OrderIndex,
		Active:     newActive,
		Payload:    block.Payload,
	})
	if err != nil {
		return err
	}
	r.Cache().InvalidateBlocksForPage(block.PageID)
	return nil
}

// UpdatePageBlock updates title, content, type, or payload of a page block, saves a revision, and invalidates cache.
func (r *Repository) UpdatePageBlock(ctx context.Context, block models.PageBlock) error {
	existing, err := r.queries.GetPageBlockByID(ctx, block.ID)
	if err != nil {
		return err
	}
	if err := r.SaveBlockRevision(ctx, existing); err != nil {
		return fmt.Errorf("failed to save block revision: %w", err)
	}
	payloadStr := existing.Payload
	if block.Payload != nil {
		if b, err := json.Marshal(block.Payload); err == nil {
			payloadStr = string(b)
		}
	}
	active := int64(0)
	if block.Active {
		active = 1
	}
	blockType := block.Type
	if blockType == "" {
		blockType = existing.Type
	}
	title := block.Title
	if title == "" {
		title = existing.Title
	}
	content := block.Content
	if blockType == "rich_text" || blockType == "html" {
		content = SanitizeArticleHTML(content)
	}

	_, err = r.queries.UpdatePageBlock(ctx, db.UpdatePageBlockParams{
		ID:         block.ID,
		Type:       blockType,
		Title:      title,
		Content:    content,
		OrderIndex: existing.OrderIndex,
		Active:     active,
		Payload:    payloadStr,
	})
	if err != nil {
		return err
	}
	r.Cache().InvalidateBlocksForPage(existing.PageID)
	return nil
}

// SwapPageBlockOrder swaps order of two blocks atomically inside a transaction and invalidates cache.
func (r *Repository) SwapPageBlockOrder(ctx context.Context, id1 string, order1 int64, id2 string, order2 int64) error {
	tx, err := r.rawDB.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("failed to begin transaction: %w", err)
	}
	defer tx.Rollback()

	qtx := r.queries.WithTxAware(tx)
	if err := qtx.UpdatePageBlockOrder(ctx, db.UpdatePageBlockOrderParams{
		ID:         id1,
		OrderIndex: order2,
	}); err != nil {
		return fmt.Errorf("failed to update block order %s: %w", id1, err)
	}
	if err := qtx.UpdatePageBlockOrder(ctx, db.UpdatePageBlockOrderParams{
		ID:         id2,
		OrderIndex: order1,
	}); err != nil {
		return fmt.Errorf("failed to update block order %s: %w", id2, err)
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("failed to commit transaction: %w", err)
	}

	r.Cache().InvalidateBlocks()
	return nil
}

// ReorderPageBlocks updates block order_index values strictly within the target page atomically inside a transaction.
func (r *Repository) ReorderPageBlocks(ctx context.Context, orderedIDs []string) error {
	if len(orderedIDs) == 0 {
		return nil
	}

	tx, err := r.rawDB.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("failed to begin transaction: %w", err)
	}
	defer tx.Rollback()

	qtx := r.queries.WithTxAware(tx)
	var targetPageID string
	foundTarget := false
	for _, id := range orderedIDs {
		if blk, err := qtx.GetPageBlockByID(ctx, id); err == nil {
			targetPageID = blk.PageID
			foundTarget = true
			break
		}
	}
	if !foundTarget {
		return nil
	}

	var existing []db.PageBlock
	if normalizeCachePageID(targetPageID) == "" {
		existing, err = qtx.ListAllHomePageBlocks(ctx)
	} else {
		existing, err = qtx.ListAllPageBlocksByPageID(ctx, targetPageID)
	}
	if err != nil {
		return fmt.Errorf("failed to list page blocks: %w", err)
	}

	valid := make(map[string]struct{}, len(existing))
	for _, b := range existing {
		valid[b.ID] = struct{}{}
	}

	finalOrder := make([]string, 0, len(existing))
	seen := make(map[string]struct{}, len(existing))
	for _, id := range orderedIDs {
		if _, ok := valid[id]; !ok {
			continue
		}
		if _, dup := seen[id]; dup {
			continue
		}
		seen[id] = struct{}{}
		finalOrder = append(finalOrder, id)
	}
	for _, b := range existing {
		if _, ok := seen[b.ID]; !ok {
			seen[b.ID] = struct{}{}
			finalOrder = append(finalOrder, b.ID)
		}
	}

	for i, id := range finalOrder {
		if err := qtx.UpdatePageBlockOrder(ctx, db.UpdatePageBlockOrderParams{
			ID:         id,
			OrderIndex: int64(i + 1),
		}); err != nil {
			return fmt.Errorf("failed to update block order %s: %w", id, err)
		}
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("failed to commit transaction: %w", err)
	}

	r.Cache().InvalidateBlocksForPage(targetPageID)
	return nil
}

// DeletePageBlock deletes a block by ID and invalidates cache.
func (r *Repository) DeletePageBlock(ctx context.Context, id string) error {
	existing, err := r.queries.GetPageBlockByID(ctx, id)
	if err != nil {
		return err
	}
	if err := r.queries.DeletePageBlock(ctx, id); err != nil {
		return err
	}
	r.Cache().InvalidateBlocksForPage(existing.PageID)
	return nil
}
