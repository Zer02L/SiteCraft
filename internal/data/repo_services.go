package data

import (
	"context"
	"fmt"

	"sitecraft/internal/db"
	"sitecraft/internal/models"

	"github.com/google/uuid"
)

func serviceFromDB(row db.Service) models.ServiceItem {
	return models.ServiceItem{
		ID:          row.ID,
		Title:       row.Title,
		Description: row.Description,
		Price:       row.Price,
		Order:       int(row.OrderIndex),
		Active:      row.Active == 1,
		StockCount:  int(row.StockCount),
		IsPreorder:  row.IsPreorder == 1,
		IsDeleted:   row.IsDeleted == 1,
		DeletedAt:   row.DeletedAt,
	}
}

// GetServices returns active services.
func (r *Repository) GetServices(ctx context.Context) ([]models.ServiceItem, error) {
	c := r.Cache()
	if cached, ok := c.GetServices(); ok {
		return cached, nil
	}

	rows, err := r.queries.ListActiveServices(ctx)
	if err != nil {
		return nil, err
	}

	items := make([]models.ServiceItem, len(rows))
	for i, row := range rows {
		items[i] = serviceFromDB(row)
	}
	c.SetServices(items)
	return items, nil
}

// GetAllServices returns all non-deleted services (active and hidden) for the admin panel.
func (r *Repository) GetAllServices(ctx context.Context) ([]models.ServiceItem, error) {
	rows, err := r.queries.ListServices(ctx)
	if err != nil {
		return nil, err
	}
	items := make([]models.ServiceItem, len(rows))
	for i, row := range rows {
		items[i] = serviceFromDB(row)
	}
	return items, nil
}

// GetTrashedServices returns soft-deleted services in the trash bin.
func (r *Repository) GetTrashedServices(ctx context.Context) ([]models.ServiceItem, error) {
	rows, err := r.queries.ListDeletedServices(ctx)
	if err != nil {
		return nil, err
	}
	items := make([]models.ServiceItem, len(rows))
	for i, row := range rows {
		items[i] = serviceFromDB(row)
	}
	return items, nil
}

// GetServiceByID returns a single service by ID.
func (r *Repository) GetServiceByID(ctx context.Context, id string) (models.ServiceItem, error) {
	row, err := r.queries.GetServiceByID(ctx, id)
	if err != nil {
		return models.ServiceItem{}, err
	}
	return serviceFromDB(row), nil
}

// SaveService creates or updates a service and invalidates services cache.
func (r *Repository) SaveService(ctx context.Context, item models.ServiceItem) error {
	actInt := int64(0)
	if item.Active {
		actInt = 1
	}
	stock := int64(item.StockCount)
	preorder := int64(0)
	if item.IsPreorder {
		preorder = 1
	}

	var err error
	if item.ID != "" {
		_, err = r.queries.UpdateService(ctx, db.UpdateServiceParams{
			ID:          item.ID,
			Title:       item.Title,
			Description: item.Description,
			Price:       item.Price,
			OrderIndex:  int64(item.Order),
			Active:      actInt,
			StockCount:  stock,
			IsPreorder:  preorder,
		})
	} else {
		_, err = r.queries.CreateService(ctx, db.CreateServiceParams{
			ID:          uuid.New().String(),
			Title:       item.Title,
			Description: item.Description,
			Price:       item.Price,
			OrderIndex:  int64(item.Order),
			Active:      actInt,
			StockCount:  stock,
			IsPreorder:  preorder,
		})
	}
	if err != nil {
		return err
	}
	r.Cache().InvalidateServices()
	return nil
}

// ToggleService toggles the active state of a service and invalidates services cache.
func (r *Repository) ToggleService(ctx context.Context, id string) error {
	svc, err := r.queries.GetServiceByID(ctx, id)
	if err != nil {
		return err
	}
	newActive := int64(1)
	if svc.Active == 1 {
		newActive = 0
	}
	_, err = r.queries.UpdateService(ctx, db.UpdateServiceParams{
		ID:          svc.ID,
		Title:       svc.Title,
		Description: svc.Description,
		Price:       svc.Price,
		OrderIndex:  svc.OrderIndex,
		Active:      newActive,
		StockCount:  svc.StockCount,
		IsPreorder:  svc.IsPreorder,
	})
	if err != nil {
		return err
	}
	r.Cache().InvalidateServices()
	return nil
}

// SoftDeleteService marks a service as deleted and invalidates services cache.
func (r *Repository) SoftDeleteService(ctx context.Context, id string) error {
	if err := r.queries.SoftDeleteService(ctx, id); err != nil {
		return err
	}
	r.Cache().InvalidateServices()
	return nil
}

// RestoreService restores a soft-deleted service from trash.
func (r *Repository) RestoreService(ctx context.Context, id string) error {
	if err := r.queries.RestoreService(ctx, id); err != nil {
		return err
	}
	r.Cache().InvalidateServices()
	return nil
}

// DeleteServicePermanent permanently deletes a service by ID.
func (r *Repository) DeleteServicePermanent(ctx context.Context, id string) error {
	if err := r.queries.DeleteService(ctx, id); err != nil {
		return err
	}
	r.Cache().InvalidateServices()
	return nil
}

// EmptyServicesTrash permanently deletes all soft-deleted services.
func (r *Repository) EmptyServicesTrash(ctx context.Context) error {
	if err := r.queries.PurgeDeletedServices(ctx); err != nil {
		return err
	}
	r.Cache().InvalidateServices()
	return nil
}

// SwapServiceOrder swaps the order_index of two services atomically inside a transaction.
func (r *Repository) SwapServiceOrder(ctx context.Context, id1 string, order1 int64, id2 string, order2 int64) error {
	tx, err := r.rawDB.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("failed to begin transaction: %w", err)
	}
	defer tx.Rollback()

	qtx := r.queries.WithTxAware(tx)
	if err := qtx.UpdateServiceOrder(ctx, db.UpdateServiceOrderParams{
		ID:         id1,
		OrderIndex: order2,
	}); err != nil {
		return fmt.Errorf("failed to update service order %s: %w", id1, err)
	}
	if err := qtx.UpdateServiceOrder(ctx, db.UpdateServiceOrderParams{
		ID:         id2,
		OrderIndex: order1,
	}); err != nil {
		return fmt.Errorf("failed to update service order %s: %w", id2, err)
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("failed to commit transaction: %w", err)
	}
	r.Cache().InvalidateServices()
	return nil
}
