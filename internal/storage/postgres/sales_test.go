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
	if err := s.SaveSales(ctx, sales); err != nil {
		t.Fatal(err)
	}
	otherOrderItem, otherReceiptItem := sales.OrderItems[0], sales.ReceiptItems[0]
	otherOrderItem.OrderID, otherReceiptItem.ReceiptID = otherID, otherID
	if err := s.SaveSales(ctx, models.Sales{
		OrderItems:   []models.EcomOrderItem{otherOrderItem},
		ReceiptItems: []models.ReceiptItem{otherReceiptItem},
	}); err != nil {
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
	if err := s.SaveSales(ctx, sales); err != nil {
		t.Fatal(err)
	}
	assertCount(countOrder, orderID, 6)
	assertCount(countReceipt, receiptID, 6)

	if err := s.SaveSales(ctx, models.Sales{
		Orders:   []models.EcomOrder{{ID: orderID, OrderCreatedAt: "2026-01-01", DeliveryDate: "01.01.2026", Amount: "0"}},
		Receipts: []models.SalesReceipt{{ID: receiptID, Date: "2026-01-01", ShiftDate: "2026-01-01", Amount: "0"}},
	}); err != nil {
		t.Fatal(err)
	}
	assertCount(countOrder, orderID, 0)
	assertCount(countReceipt, receiptID, 0)
	assertCount(countOrder, otherID, 1)
	assertCount(countReceipt, otherID, 1)
}
