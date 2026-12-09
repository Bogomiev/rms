// Package productcategory keeps the own product hierarchy (from a file of Excel, besides the hierarchy of 1C): the code of a
// product of 1C → its category, group and subgroup. The administration loads it from a file of Excel; a load replaces
// the whole hierarchy.
package productcategory

import (
	"context"
	"strings"
	"unicode/utf8"

	"rms/internal/domain/models"
	"rms/internal/services"
)

type Storage interface {
	ProductCategories(context.Context) (models.ProductCategories, error)
	ReplaceProductCategories(context.Context, models.ProductCategoriesInput) error
}

const maxItems, maxCode, maxName, maxFile = 20000, 50, 100, 200

type Service struct{ storage Storage }

func New(s Storage) *Service { return &Service{storage: s} }

func (s *Service) Categories(ctx context.Context) (models.ProductCategories, error) {
	return s.storage.ProductCategories(ctx)
}

// Replace puts a new hierarchy instead of the old one: every product with a code (once) and a category; the names not too
// long. It answers the hierarchy as it is saved.
func (s *Service) Replace(ctx context.Context, in models.ProductCategoriesInput) (models.ProductCategories, error) {
	in.File = strings.TrimSpace(in.File)
	if len(in.Items) == 0 || len(in.Items) > maxItems || utf8.RuneCountInString(in.File) > maxFile {
		return models.ProductCategories{}, services.ErrInvalid
	}
	seen := make(map[string]bool, len(in.Items))
	for i := range in.Items {
		v := &in.Items[i]
		v.Code, v.Category, v.Group, v.Subgroup = strings.TrimSpace(v.Code), strings.TrimSpace(v.Category), strings.TrimSpace(v.Group), strings.TrimSpace(v.Subgroup)
		if v.Code == "" || v.Category == "" || seen[v.Code] || utf8.RuneCountInString(v.Code) > maxCode ||
			utf8.RuneCountInString(v.Category) > maxName || utf8.RuneCountInString(v.Group) > maxName || utf8.RuneCountInString(v.Subgroup) > maxName {
			return models.ProductCategories{}, services.ErrInvalid
		}
		seen[v.Code] = true
	}
	if err := s.storage.ReplaceProductCategories(ctx, in); err != nil {
		return models.ProductCategories{}, err
	}
	return s.storage.ProductCategories(ctx)
}
