package onec

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"rms/internal/domain/models"
)

// ReceiptsRepository keeps the receipts of goods of the stores (the task «Приёмка» of «АРМ ТУ»).
type ReceiptsRepository interface {
	ReceiptStoreIDs(context.Context) ([]string, error)
	SaveGoodsReceipts(ctx context.Context, store string, items []models.GoodsReceipt, now time.Time) error
}

// The poll of the receipts must not hold up the exchange with 1C: the stores are asked one by one, each answer is
// waited for at most receiptRequestTimeout, and the run stops at the first slow or failed answer (the next run starts
// over). receiptPause spreads the requests.
const (
	receiptRequestTimeout = 20 * time.Second
	receiptPause          = 200 * time.Millisecond
	receiptMaxPages       = 20
)

func (s *Service) ConfigureReceipts(repo ReceiptsRepository) { s.receipts = repo }

// SyncGoodsReceipts polls the receipts of every open store (as the store sees them on its site) and saves them.
func (s *Service) SyncGoodsReceipts(ctx context.Context, now func() time.Time) error {
	if s.receipts == nil {
		return fmt.Errorf("receipts storage not configured")
	}
	stores, err := s.receipts.ReceiptStoreIDs(ctx)
	if err != nil {
		return err
	}
	for i, store := range stores {
		if i > 0 {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(receiptPause):
			}
		}
		items, err := s.GoodsReceipts(ctx, store)
		if err != nil {
			return fmt.Errorf("receipts of store %s (%d of %d): %w", store, i+1, len(stores), err)
		}
		if err := s.receipts.SaveGoodsReceipts(ctx, store, items, now()); err != nil {
			return fmt.Errorf("save receipts of store %s: %w", store, err)
		}
	}
	return nil
}

// GoodsReceipts reads the receipts of a store from 1C (all the pages; usually one).
func (s *Service) GoodsReceipts(ctx context.Context, store string) ([]models.GoodsReceipt, error) {
	out := []models.GoodsReceipt{}
	for page := 1; page <= receiptMaxPages; page++ {
		items, pages, err := s.goodsReceiptsPage(ctx, store, page)
		if err != nil {
			return nil, err
		}
		out = append(out, items...)
		if page >= pages {
			return out, nil
		}
	}
	return nil, fmt.Errorf("1C receipts: more than %d pages", receiptMaxPages)
}

func (s *Service) goodsReceiptsPage(ctx context.Context, store string, page int) ([]models.GoodsReceipt, int, error) {
	ctx, cancel := context.WithTimeout(ctx, receiptRequestTimeout)
	defer cancel()
	query := url.Values{"store": {store}}
	if page > 1 {
		query.Set("page", strconv.Itoa(page))
	}
	resp, err := s.Do(ctx, http.MethodGet, "v1/GetGoodsReceipts?"+query.Encode(), nil)
	if err != nil {
		return nil, 0, err
	}
	defer resp.Body.Close()
	var result struct {
		TotalPages int                    `json:"totalPages"`
		Items      *[]models.GoodsReceipt `json:"items"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 32<<20)).Decode(&result); err != nil {
		return nil, 0, fmt.Errorf("decode 1C receipts: %w", err)
	}
	// No items array is not an empty list: the receipts the store has would be taken as gone.
	if result.Items == nil {
		return nil, 0, errors.New("1C receipts response must contain an items array")
	}
	for i, v := range *result.Items {
		if v.Type == "" || v.ID == "" || len(v.Type) > 40 || len(v.ID) > 128 {
			return nil, 0, fmt.Errorf("invalid 1C receipt at index %d", i)
		}
	}
	return *result.Items, result.TotalPages, nil
}
