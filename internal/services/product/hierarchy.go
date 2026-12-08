package product

import (
	"context"
	"fmt"

	"rms/internal/domain/models"

	"github.com/google/uuid"
)

type GoodsSource interface {
	GetGoods(context.Context) (models.Goods, error)
}

func (s *ProductService) SyncGoods(ctx context.Context, source GoodsSource) error {
	goods, err := source.GetGoods(ctx)
	if err != nil {
		return err
	}
	if err := s.storage.SaveGoods(ctx, goods); err != nil {
		return fmt.Errorf("save 1C goods and hierarchy: %w", err)
	}
	return nil
}

// ProductHierarchy lists the entire tree for nil or direct children for a parent ID.
// uuid.Nil selects groups with no parent.
func (s *ProductService) ProductHierarchy(ctx context.Context, parentID *uuid.UUID) ([]models.ProductHierarchy, error) {
	return s.storage.ProductHierarchy(ctx, parentID)
}

func (s *ProductService) SearchProductHierarchy(ctx context.Context, id *uuid.UUID) ([]models.ProductHierarchy, error) {
	return s.storage.SearchProductHierarchy(ctx, id)
}

func (s *ProductService) AddProductHierarchy(ctx context.Context, groups ...models.ProductHierarchy) error {
	return s.storage.AddProductHierarchy(ctx, groups)
}

func (s *ProductService) UpdateProductHierarchy(ctx context.Context, groups ...models.ProductHierarchy) error {
	return s.storage.UpdateProductHierarchy(ctx, groups)
}

func (s *ProductService) DeleteProductHierarchy(ctx context.Context, ids ...uuid.UUID) error {
	return s.storage.DeleteProductHierarchy(ctx, ids)
}
