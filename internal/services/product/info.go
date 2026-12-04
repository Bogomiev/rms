package product

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/google/uuid"
	"math/big"
	"rms/internal/domain/models"
)

func (s *ProductService) ProductInfo(ctx context.Context, store uuid.UUID, f models.ProductFilter) (result []models.ProductInfo, err error) {
	stage := "search products"
	defer func() {
		if err != nil {
			s.logger.ErrorContext(ctx, "product_info failed", "stage", stage, "store_id", store, "error", err)
		}
	}()
	limit := 10
	if f.RMSOnly {
		limit = 100
	}
	products, err := s.info.SearchProducts(ctx, f, limit)
	if err != nil {
		return nil, err
	}
	result = make([]models.ProductInfo, 0, len(products))
	if len(products) == 0 {
		return result, nil
	}
	ids := make([]uuid.UUID, len(products))
	for i, p := range products {
		ids[i] = p.ID
	}
	stage = "marketplace data"
	var market models.MarketplaceResponse
	var types []uuid.UUID
	if f.RMSOnly {
		if cache, ok := s.marketplaces.(interface {
			CachedMarketplaceData() (models.MarketplaceResponse, bool)
		}); ok {
			if cached, ok := cache.CachedMarketplaceData(); ok {
				// Store prices and stock remain available if reference data is incomplete.
				types, _ = marketplacePriceTypes(cached)
			}
		}
		stage = "product prices and stocks"
		values, err := s.info.ProductValues(ctx, store, ids, types, s.timezone)
		if err != nil {
			return nil, err
		}
		for _, p := range products {
			result = append(result, models.ProductInfo{Product: p, ProductValues: values[p.ID], Receipts: []models.Receipt{}})
		}
		return result, nil
	}
	market, err = s.marketplaces.MarketplaceData(ctx)
	if err != nil {
		return nil, err
	}
	types, err = marketplacePriceTypes(market)
	if err != nil {
		return nil, err
	}
	stage = "1C product info"
	if s.onecInfo == nil {
		return nil, fmt.Errorf("product info service not configured")
	}
	parallelCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	type valuesResult struct {
		values map[uuid.UUID]models.ProductValues
		err    error
	}
	valuesDone := make(chan valuesResult, 1)
	go func() {
		values, e := s.info.ProductValues(parallelCtx, store, ids, types, s.timezone)
		if e != nil {
			cancel()
		}
		valuesDone <- valuesResult{values, e}
	}()
	onecInfo, onecErr := s.onecInfo.GetProductInfo(parallelCtx, store, ids)
	if onecErr != nil {
		cancel()
	}
	loaded := <-valuesDone
	// Prefer the originating error over cancellation caused by the other branch.
	if loaded.err != nil && !(errors.Is(loaded.err, context.Canceled) && onecErr != nil) {
		stage = "product prices and stocks"
		return nil, loaded.err
	}
	if onecErr != nil {
		return nil, onecErr
	}
	values := loaded.values
	byProduct := make(map[uuid.UUID][]models.Receipt)
	for _, receipt := range onecInfo.Receipts {
		if receipt.StoreID == store {
			byProduct[receipt.ProductID] = append(byProduct[receipt.ProductID], receipt)
		}
	}
	salesByProduct := make(map[uuid.UUID]models.ProductSales)
	for _, sale := range onecInfo.Sales {
		if sale.StoreID == store {
			salesByProduct[sale.ProductID] = sale
		}
	}
	for _, p := range products {
		v, ok := values[p.ID]
		if !ok {
			v.Stock = "0"
		}
		productReceipts := byProduct[p.ID]
		if productReceipts == nil {
			productReceipts = []models.Receipt{}
		}
		info := models.ProductInfo{
			Product: p, ProductValues: v, Receipts: productReceipts,
			SoldYesterdayQuantity: "0.000", SoldWeekQuantity: "0.000",
			ReceiptsYesterdayQuantity: "0.000", ReceiptsWeekQuantity: "0.000",
		}
		if sale, ok := salesByProduct[p.ID]; ok {
			if sale.SoldYesterdayQuantity != "" {
				info.SoldYesterdayQuantity = sale.SoldYesterdayQuantity
			}
			if sale.SoldWeekQuantity != "" {
				info.SoldWeekQuantity = sale.SoldWeekQuantity
			}
			if sale.ReceiptsYesterdayQuantity != "" {
				info.ReceiptsYesterdayQuantity = sale.ReceiptsYesterdayQuantity
			}
			if sale.ReceiptsWeekQuantity != "" {
				info.ReceiptsWeekQuantity = sale.ReceiptsWeekQuantity
			}
		}
		info.StockDays = stockDays(info.Stock, info.SoldWeekQuantity)
		result = append(result, info)
	}
	return result, nil
}

func marketplacePriceTypes(market models.MarketplaceResponse) ([]uuid.UUID, error) {
	if market.ResultCode != 0 {
		return nil, fmt.Errorf("marketplaces returned code %d", market.ResultCode)
	}
	types := make([]uuid.UUID, 0, 6)
	for _, key := range []string{"Eshop", "Cooper", "Yandex_Eats"} {
		var m struct {
			PriceType uuid.UUID `json:"price_type"`
			Promo     uuid.UUID `json:"price_type_promo"`
		}
		raw, ok := market.Data[key]
		if !ok {
			return nil, fmt.Errorf("missing marketplace %s", key)
		}
		if err := json.Unmarshal(raw, &m); err != nil {
			return nil, fmt.Errorf("marketplace %s: %w", key, err)
		}
		types = append(types, m.PriceType, m.Promo)
	}
	return types, nil
}

// stockDays returns the number of full days covered by the current stock.
// Missing or nonpositive weekly sales have no defined coverage and return zero.
func stockDays(stock, soldWeek json.Number) int64 {
	quantity, ok := new(big.Rat).SetString(string(stock))
	if !ok || quantity.Sign() <= 0 {
		return 0
	}
	sales, ok := new(big.Rat).SetString(string(soldWeek))
	if !ok || sales.Sign() <= 0 {
		return 0
	}
	days := new(big.Rat).Quo(new(big.Rat).Mul(quantity, big.NewRat(7, 1)), sales)
	whole := new(big.Int).Quo(days.Num(), days.Denom())
	if !whole.IsInt64() {
		return 0
	}
	return whole.Int64()
}
