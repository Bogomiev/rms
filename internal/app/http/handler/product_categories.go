package handler

import (
	"context"
	"net/http"

	"rms/internal/domain/models"
)

// ProductCategoryService keeps the own product hierarchy (from a file of Excel, besides the hierarchy of 1C).
type ProductCategoryService interface {
	Categories(context.Context) (models.ProductCategories, error)
	Replace(context.Context, models.ProductCategoriesInput) (models.ProductCategories, error)
}

func (h *Handler) ConfigureProductCategories(s ProductCategoryService) { h.productCategories = s }

// The own hierarchy is a few thousand products: the body of a load is up to 8 MB.
const maxCategoriesBytes = 8 << 20

// ProductCategories answers the own product hierarchy with the time and the file of its load.
func (h *Handler) ProductCategories(w http.ResponseWriter, r *http.Request) {
	v, err := h.productCategories.Categories(r.Context())
	if err != nil {
		writeServiceError(w, r, err)
		return
	}
	resourceResponse(w, r, v)
}

// ReplaceProductCategories puts a new hierarchy (read by the site from a file of Excel) instead of the old one.
func (h *Handler) ReplaceProductCategories(w http.ResponseWriter, r *http.Request) {
	var in models.ProductCategoriesInput
	if !decodeRequestLimit(w, r, &in, maxCategoriesBytes) {
		return
	}
	v, err := h.productCategories.Replace(r.Context(), in)
	if err != nil {
		writeServiceError(w, r, err)
		return
	}
	resourceResponse(w, r, v)
}
