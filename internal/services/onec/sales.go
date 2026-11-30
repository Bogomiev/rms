package onec

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"time"

	"rms/internal/domain/models"
)

type SalesRepository interface {
	SaveSales(context.Context, models.Sales) error
}

func (s *Service) ConfigureSales(repo SalesRepository) {
	s.sales = repo
}

func (s *Service) SyncSales(ctx context.Context, now time.Time) error {
	if s.sales == nil {
		return fmt.Errorf("sales storage not configured")
	}
	yesterday := now.AddDate(0, 0, -1)
	midnight := time.Date(yesterday.Year(), yesterday.Month(), yesterday.Day(), 0, 0, 0, 0, now.Location())
	query := url.Values{"date": {midnight.Format("2006-01-02T15:04:05")}}
	resp, err := s.Do(ctx, http.MethodGet, "v1/GetSales?"+query.Encode(), nil)
	if err != nil {
		return fmt.Errorf("fetch 1C sales: %w", err)
	}
	defer resp.Body.Close()

	var result struct {
		Data *models.Sales `json:"data"`
	}
	decoder := json.NewDecoder(resp.Body)
	if err := decoder.Decode(&result); err != nil {
		return fmt.Errorf("decode 1C sales: %w", err)
	}
	if result.Data == nil {
		return fmt.Errorf("1C sales response must contain data")
	}
	var extra any
	if decoder.Decode(&extra) != io.EOF {
		return fmt.Errorf("unexpected data after 1C sales")
	}
	return s.sales.SaveSales(ctx, *result.Data)
}
