package onec

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"time"

	"rms/internal/domain/models"
)

// resyncDays is how many days before today ResyncOrders reads every night.
const resyncDays = 7

type SalesRepository interface {
	SaveSales(ctx context.Context, sales models.Sales, since string) error
}

func (s *Service) ConfigureSales(repo SalesRepository) {
	s.sales = repo
}

// SyncSales reads the sales since the beginning of yesterday.
func (s *Service) SyncSales(ctx context.Context, now time.Time) error {
	if s.sales == nil {
		return fmt.Errorf("sales storage not configured")
	}
	s.salesMu.Lock()
	defer s.salesMu.Unlock()
	since := salesSince(now, -1)
	resp, err := s.Do(ctx, http.MethodGet, salesPath(since), nil)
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
	return s.sales.SaveSales(ctx, *result.Data, since)
}

// ResyncOrders reads the e-com orders of the last days once more: an order cancelled later than SyncSales looks back
// is gone from 1C and must go from the sales too. The first run after the start of the server also reads the month from
// the 1st, by the sales of which the stores are rated. A failed month is read again the next night.
func (s *Service) ResyncOrders(ctx context.Context, now time.Time) error {
	if s.sales == nil {
		return fmt.Errorf("sales storage not configured")
	}
	err := s.resyncOrders(ctx, salesSince(now, -resyncDays))
	if s.monthRead {
		return err
	}
	if now.Day() > resyncDays+1 {
		if monthErr := s.resyncOrders(ctx, salesSince(now, 1-now.Day())); monthErr != nil {
			return errors.Join(err, fmt.Errorf("orders of the month: %w", monthErr))
		}
	}
	s.monthRead = err == nil
	return err
}

func (s *Service) resyncOrders(ctx context.Context, since string) error {
	s.salesMu.Lock()
	defer s.salesMu.Unlock()
	// A month takes 1C minutes: the time is limited by the job, not by the timeout of an ordinary request.
	slow := Service{baseURL: s.baseURL, client: &http.Client{}}
	resp, err := slow.Do(ctx, http.MethodGet, salesPath(since), nil)
	if err != nil {
		return fmt.Errorf("fetch 1C orders since %s: %w", since, err)
	}
	defer resp.Body.Close()
	sales, err := decodeOrders(resp.Body)
	if err != nil {
		return fmt.Errorf("decode 1C orders since %s: %w", since, err)
	}
	return s.sales.SaveSales(ctx, sales, since)
}

// salesSince is the beginning of the day that many days from now, as GetSales takes it.
func salesSince(now time.Time, days int) string {
	day := now.AddDate(0, 0, days)
	return time.Date(day.Year(), day.Month(), day.Day(), 0, 0, 0, 0, now.Location()).Format("2006-01-02T15:04:05")
}

func salesPath(since string) string {
	return "v1/GetSales?" + url.Values{"date": {since}}.Encode()
}

// decodeOrders reads the orders and their lines out of a response of GetSales one by one: the receipts of a month are
// hundreds of megabytes and are passed over. The response must be whole — by it the orders gone from 1C are removed.
func decodeOrders(body io.Reader) (models.Sales, error) {
	var out models.Sales
	orders, items := false, false
	decoder := json.NewDecoder(body)
	err := eachField(decoder, func(key string) error {
		if key != "data" {
			return skipValue(decoder)
		}
		return eachField(decoder, func(key string) error {
			switch key {
			case "orders":
				orders = true
				return eachElement(decoder, func() error {
					var v models.EcomOrder
					err := decoder.Decode(&v)
					out.Orders = append(out.Orders, v)
					return err
				})
			case "ordersItems":
				items = true
				return eachElement(decoder, func() error {
					var v models.EcomOrderItem
					err := decoder.Decode(&v)
					out.OrderItems = append(out.OrderItems, v)
					return err
				})
			}
			return skipValue(decoder)
		})
	})
	if err != nil {
		return models.Sales{}, err
	}
	if !orders || !items {
		return models.Sales{}, fmt.Errorf("1C sales response must contain orders and ordersItems")
	}
	if _, err := decoder.Token(); err != io.EOF {
		return models.Sales{}, fmt.Errorf("unexpected data after 1C sales")
	}
	return out, nil
}

// eachField reads an object; field must read the value of the key.
func eachField(decoder *json.Decoder, field func(key string) error) error {
	if err := expectDelim(decoder, '{'); err != nil {
		return err
	}
	for decoder.More() {
		key, err := decoder.Token()
		if err != nil {
			return err
		}
		name, _ := key.(string)
		if err := field(name); err != nil {
			return err
		}
	}
	return expectDelim(decoder, '}')
}

// eachElement reads an array; element must read a value.
func eachElement(decoder *json.Decoder, element func() error) error {
	if err := expectDelim(decoder, '['); err != nil {
		return err
	}
	for decoder.More() {
		if err := element(); err != nil {
			return err
		}
	}
	return expectDelim(decoder, ']')
}

func expectDelim(decoder *json.Decoder, want json.Delim) error {
	token, err := decoder.Token()
	if err == io.EOF {
		return io.ErrUnexpectedEOF
	}
	if err != nil {
		return err
	}
	if token != want {
		return fmt.Errorf("expected %q", want.String())
	}
	return nil
}

// skipValue passes over a value token by token.
func skipValue(decoder *json.Decoder) error {
	for depth := 0; ; {
		token, err := decoder.Token()
		if err == io.EOF {
			return io.ErrUnexpectedEOF
		}
		if err != nil {
			return err
		}
		switch token {
		case json.Delim('{'), json.Delim('['):
			depth++
		case json.Delim('}'), json.Delim(']'):
			depth--
		}
		if depth == 0 {
			return nil
		}
	}
}
