package postgres

import (
	"context"
	"testing"

	"github.com/google/uuid"

	"rms/internal/domain/models"
)

func TestSaveSalesReplacesDocumentItems(t *testing.T) {
	s := authTestStorage(t)
	ctx := context.Background()
	orderID, receiptID, otherID := uuid.New(), uuid.New(), uuid.New()
	sales := models.Sales{}
	for line := 1; line <= 7; line++ {
		sales.OrderItems = append(sales.OrderItems, models.EcomOrderItem{
			OrderID: orderID, Line: line, Quantity: "1", Price: "10", Amount: "10",
		})
		sales.ReceiptItems = append(sales.ReceiptItems, models.ReceiptItem{
			ReceiptID: receiptID, Line: line, Quantity: "1", Price: "10", Amount: "10",
		})
	}
	if err := s.SaveSales(ctx, sales, "2026-01-01T00:00:00"); err != nil {
		t.Fatal(err)
	}
	otherOrderItem, otherReceiptItem := sales.OrderItems[0], sales.ReceiptItems[0]
	otherOrderItem.OrderID, otherReceiptItem.ReceiptID = otherID, otherID
	if err := s.SaveSales(ctx, models.Sales{
		OrderItems:   []models.EcomOrderItem{otherOrderItem},
		ReceiptItems: []models.ReceiptItem{otherReceiptItem},
	}, "2026-01-01T00:00:00"); err != nil {
		t.Fatal(err)
	}

	assertCount := func(query string, id uuid.UUID, want int) {
		t.Helper()
		var got int
		if err := s.db.QueryRowContext(ctx, query, id).Scan(&got); err != nil {
			t.Fatal(err)
		}
		if got != want {
			t.Fatalf("%s for %s: got %d rows, want %d", query, id, got, want)
		}
	}
	const countOrder = "SELECT count(*) FROM ecom_order_items WHERE order_id = $1"
	const countReceipt = "SELECT count(*) FROM receipt_items WHERE receipt_id = $1"

	sales.OrderItems, sales.ReceiptItems = sales.OrderItems[:6], sales.ReceiptItems[:6]
	if err := s.SaveSales(ctx, sales, "2026-01-01T00:00:00"); err != nil {
		t.Fatal(err)
	}
	assertCount(countOrder, orderID, 6)
	assertCount(countReceipt, receiptID, 6)

	if err := s.SaveSales(ctx, models.Sales{
		Orders:   []models.EcomOrder{{ID: orderID, OrderCreatedAt: "2026-01-01", DeliveryDate: "01.01.2026", Amount: "0"}},
		Receipts: []models.SalesReceipt{{ID: receiptID, Date: "2026-01-01", ShiftDate: "2026-01-01", Amount: "0"}},
	}, "2026-01-01T00:00:00"); err != nil {
		t.Fatal(err)
	}
	assertCount(countOrder, orderID, 0)
	assertCount(countReceipt, receiptID, 0)
	assertCount(countOrder, otherID, 1)
	assertCount(countReceipt, otherID, 1)
}

// 1C stops sending a cancelled order: it goes from the sales with its lines, the orders before the period stay.
func TestSaveSalesRemovesOrdersGoneFrom1C(t *testing.T) {
	s := authTestStorage(t)
	ctx := context.Background()
	const since = "2026-12-23T00:00:00"
	store := uuid.New()
	order := func(created string) models.EcomOrder {
		return models.EcomOrder{ID: uuid.New(), StoreID: store, Status: "READY", OrderCreatedAt: created, DeliveryDate: "24.12.2026", NumberItems: 1, Amount: "100"}
	}
	before, cancelled, sold := order("2026-12-22T23:59:59"), order(since), order("2026-12-23T18:37:20")
	save := func(orders ...models.EcomOrder) {
		t.Helper()
		sales := models.Sales{Orders: orders}
		for _, o := range orders {
			sales.OrderItems = append(sales.OrderItems, models.EcomOrderItem{OrderID: o.ID, StoreID: store, Line: 1, Quantity: "1", Price: "100", Amount: "100"})
		}
		if err := s.SaveSales(ctx, sales, since); err != nil {
			t.Fatal(err)
		}
	}
	check := func(step string, want ...models.EcomOrder) {
		t.Helper()
		for _, table := range []string{"SELECT id FROM ecom_orders WHERE store_id=$1", "SELECT order_id FROM ecom_order_items WHERE store_id=$1"} {
			rows, err := s.db.QueryContext(ctx, table, store)
			if err != nil {
				t.Fatal(err)
			}
			got := map[uuid.UUID]int{}
			for rows.Next() {
				var id uuid.UUID
				if err := rows.Scan(&id); err != nil {
					t.Fatal(err)
				}
				got[id]++
			}
			rows.Close()
			if len(got) != len(want) {
				t.Fatalf("%s: %s: got %d orders, want %d", step, table, len(got), len(want))
			}
			for _, o := range want {
				if got[o.ID] != 1 {
					t.Fatalf("%s: %s: order of %s: %d rows", step, table, o.OrderCreatedAt, got[o.ID])
				}
			}
		}
	}
	save(before, cancelled, sold)
	check("all", before, cancelled, sold)
	save()
	check("a response without orders", before, cancelled, sold)
	save(sold)
	check("cancelled", before, sold)
	// It is back in 1C.
	save(cancelled, sold)
	check("back", before, cancelled, sold)
}
