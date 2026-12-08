package onec

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"unicode/utf8"

	"rms/internal/domain/models"

	"github.com/google/uuid"
)

// goodsProduct maps the 1C identifier without changing the public product JSON format.
type goodsProduct struct {
	models.Product
	UID      uuid.UUID `json:"uid"`
	ParentID string    `json:"parent_id"`
}

type goodsGroup struct {
	models.ProductHierarchy
	UID      string `json:"uid"`
	ParentID string `json:"parent_id"`
	Level    *int   `json:"level"`
}

type goodsResponse struct {
	Items     []goodsProduct `json:"items"`
	Hierarchy []goodsGroup   `json:"hierarchy"`
}

func goodsUUID(value string) (uuid.UUID, error) {
	if value == "" {
		return uuid.Nil, nil
	}
	return uuid.Parse(value)
}

func (s *Service) GetGoods(ctx context.Context) (models.Goods, error) {
	resp, err := s.Do(ctx, http.MethodGet, "v1/GetGoods", nil)
	if err != nil {
		return models.Goods{}, err
	}
	defer resp.Body.Close()
	var goods goodsResponse
	decoder := json.NewDecoder(resp.Body)
	if err := decoder.Decode(&goods); err != nil {
		return models.Goods{}, fmt.Errorf("decode 1C goods: %w", err)
	}
	if goods.Items == nil || goods.Hierarchy == nil {
		return models.Goods{}, fmt.Errorf("1C goods response must contain items and hierarchy arrays")
	}
	var extra any
	if err := decoder.Decode(&extra); err != io.EOF {
		return models.Goods{}, fmt.Errorf("unexpected data after 1C goods")
	}
	products := make([]models.Product, len(goods.Items))
	seen := make(map[uuid.UUID]struct{}, len(goods.Items))
	for i, item := range goods.Items {
		v := item.Product
		v.ID = item.UID
		v.ParentID, err = goodsUUID(item.ParentID)
		if err != nil {
			return models.Goods{}, fmt.Errorf("invalid 1C product at index %d: parent_id: %w", i, err)
		}
		if v.ID == uuid.Nil {
			return models.Goods{}, fmt.Errorf("invalid 1C product at index %d: uid is missing or zero UUID", i)
		}
		if length := utf8.RuneCountInString(v.Code); length > 11 {
			return models.Goods{}, fmt.Errorf("invalid 1C product at index %d (%s): code length %d exceeds 11 characters", i, v.ID, length)
		}
		if length := utf8.RuneCountInString(v.Name); length > 100 {
			return models.Goods{}, fmt.Errorf("invalid 1C product at index %d (%s): name length %d exceeds 100 characters", i, v.ID, length)
		}
		if _, ok := seen[v.ID]; ok {
			return models.Goods{}, fmt.Errorf("duplicate 1C product %s", v.ID)
		}
		seen[v.ID] = struct{}{}
		products[i] = v
	}
	groups := make([]models.ProductHierarchy, len(goods.Hierarchy))
	seen = make(map[uuid.UUID]struct{}, len(groups))
	for i, item := range goods.Hierarchy {
		v := item.ProductHierarchy
		if item.Level == nil || *item.Level < 0 {
			return models.Goods{}, fmt.Errorf("invalid 1C group at index %d: level must be a non-negative integer", i)
		}
		v.Level = *item.Level
		v.ID, err = goodsUUID(item.UID)
		if err != nil {
			return models.Goods{}, fmt.Errorf("invalid 1C group at index %d: uid: %w", i, err)
		}
		if v.ID == uuid.Nil {
			return models.Goods{}, fmt.Errorf("invalid 1C group at index %d: uid is missing or zero UUID", i)
		}
		v.ParentID, err = goodsUUID(item.ParentID)
		if err != nil {
			return models.Goods{}, fmt.Errorf("invalid 1C group at index %d: parent_id: %w", i, err)
		}
		if _, ok := seen[v.ID]; ok {
			return models.Goods{}, fmt.Errorf("duplicate 1C group %s", v.ID)
		}
		seen[v.ID] = struct{}{}
		groups[i] = v
	}
	return models.Goods{Items: products, Hierarchy: groups}, nil
}
