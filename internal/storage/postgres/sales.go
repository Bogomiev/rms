package postgres

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"

	"rms/internal/domain/models"

	"github.com/google/uuid"
	"github.com/lib/pq"
)

// SaveSales replaces all items for each order and receipt represented in the response. since is the start of the period
// the response was asked for ("2006-01-02T15:04:05", the time of 1C): 1C stops sending a cancelled order, so the orders
// created in the period and absent from the response are removed. A response without orders removes nothing.
func (s *Storage) SaveSales(ctx context.Context, sales models.Sales, since string) error {
	deliveryDates := make([]string, len(sales.Orders))
	for i := range sales.Orders {
		date, err := time.Parse("02.01.2006", sales.Orders[i].DeliveryDate)
		if err != nil {
			return fmt.Errorf("invalid delivery_date for order %s: %w", sales.Orders[i].ID, err)
		}
		deliveryDates[i] = date.Format(time.DateOnly)
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, "SELECT pg_advisory_xact_lock(714206916)"); err != nil {
		return err
	}
	if err := saveSalesRows(ctx, tx, "ecom_orders", `target.id = incoming.id`,
		[]string{"id", "number", "source", "external_id", "store_id", "shipment_store_name", "status", "address", "delivery_method", "order_created_at", "delivery_date", "delivery_time", "delivery_time_by", "comment", "number_items", "amount"}, len(sales.Orders), func(i int) []any {
			row := sales.Orders[i]
			return []any{row.ID, row.Number, row.Source, row.ExternalID, row.StoreID, row.ShipmentStoreName, row.Status, row.Address, row.DeliveryMethod, row.OrderCreatedAt, deliveryDates[i], row.DeliveryTime, row.DeliveryTimeBy, row.Comment, row.NumberItems, row.Amount.String()}
		}); err != nil {
		return fmt.Errorf("save ecom_orders: %w", err)
	}
	orderIDs := make([]uuid.UUID, 0, len(sales.Orders)+len(sales.OrderItems))
	for _, order := range sales.Orders {
		orderIDs = append(orderIDs, order.ID)
	}
	for _, item := range sales.OrderItems {
		orderIDs = append(orderIDs, item.OrderID)
	}
	if len(orderIDs) > 0 {
		if _, err := tx.ExecContext(ctx, "DELETE FROM ecom_order_items WHERE order_id = ANY($1::uuid[])", pq.Array(orderIDs)); err != nil {
			return fmt.Errorf("clear ecom_order_items: %w", err)
		}
	}
	if err := copySnapshotRows(ctx, tx, "ecom_order_items",
		[]string{"order_id", "product_id", "store_id", "quantity", "price", "amount", "canceled", "line"}, len(sales.OrderItems), func(i int) []any {
			row := sales.OrderItems[i]
			return []any{row.OrderID, row.ProductID, row.StoreID, row.Quantity.String(), row.Price.String(), row.Amount.String(), row.Canceled, row.Line}
		}); err != nil {
		return fmt.Errorf("save ecom_order_items: %w", err)
	}
	if len(sales.Orders) > 0 {
		if _, err := tx.ExecContext(ctx, `WITH gone AS (DELETE FROM ecom_orders WHERE order_created_at >= $1::timestamp
 AND id NOT IN (SELECT id FROM ecom_orders_incoming) RETURNING id)
 DELETE FROM ecom_order_items WHERE order_id IN (SELECT id FROM gone)`, since); err != nil {
			return fmt.Errorf("remove the orders gone from 1C: %w", err)
		}
	}
	if err := saveSalesRows(ctx, tx, "receipts", `target.id = incoming.id`,
		[]string{"id", "number", "date", "store_id", "cash_register_receipt_number", "shift_date", "shift_number", "cashier", "number_items", "amount"}, len(sales.Receipts), func(i int) []any {
			row := sales.Receipts[i]
			return []any{row.ID, row.Number, row.Date, row.StoreID, row.CashRegisterReceiptNumber, shiftDate(row.ShiftDate), row.ShiftNumber, row.Cashier, row.NumberItems, row.Amount.String()}
		}); err != nil {
		return fmt.Errorf("save receipts: %w", err)
	}
	receiptIDs := make([]uuid.UUID, 0, len(sales.Receipts)+len(sales.ReceiptItems))
	for _, receipt := range sales.Receipts {
		receiptIDs = append(receiptIDs, receipt.ID)
	}
	for _, item := range sales.ReceiptItems {
		receiptIDs = append(receiptIDs, item.ReceiptID)
	}
	if len(receiptIDs) > 0 {
		if _, err := tx.ExecContext(ctx, "DELETE FROM receipt_items WHERE receipt_id = ANY($1::uuid[])", pq.Array(receiptIDs)); err != nil {
			return fmt.Errorf("clear receipt_items: %w", err)
		}
	}
	if err := copySnapshotRows(ctx, tx, "receipt_items",
		[]string{"receipt_id", "product_id", "store_id", "quantity", "price", "amount", "line"}, len(sales.ReceiptItems), func(i int) []any {
			row := sales.ReceiptItems[i]
			return []any{row.ReceiptID, row.ProductID, row.StoreID, row.Quantity.String(), row.Price.String(), row.Amount.String(), row.Line}
		}); err != nil {
		return fmt.Errorf("save receipt_items: %w", err)
	}
	if err := saveSalesRows(ctx, tx, "retail_sales_reports", `target.order_id IS NOT DISTINCT FROM incoming.order_id AND target.store_id IS NOT DISTINCT FROM incoming.store_id AND target.number IS NOT DISTINCT FROM incoming.number AND target.date IS NOT DISTINCT FROM incoming.date`,
		[]string{"order_id", "store_id", "number", "date", "shift_date", "shift_number", "amount"}, len(sales.RetailSalesReports), func(i int) []any {
			row := sales.RetailSalesReports[i]
			return []any{row.OrderID, row.StoreID, row.Number, row.Date, shiftDate(row.ShiftDate), row.ShiftNumber, row.Amount.String()}
		}); err != nil {
		return fmt.Errorf("save retail_sales_reports: %w", err)
	}
	return tx.Commit()
}

func shiftDate(value string) string {
	date, _, _ := strings.Cut(value, "T")
	return date
}

// The staging table and match expression are defined by SaveSales.
func saveSalesRows(ctx context.Context, tx *sql.Tx, table, match string, columns []string, count int, row func(int) []any) error {
	if count == 0 {
		return nil
	}
	stage := table + "_incoming"
	if _, err := tx.ExecContext(ctx, "CREATE TEMP TABLE "+stage+" (LIKE "+table+") ON COMMIT DROP"); err != nil {
		return err
	}
	if err := copySnapshotRows(ctx, tx, stage, columns, count, row); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM "+table+" AS target USING "+stage+" AS incoming WHERE "+match); err != nil {
		return err
	}
	fields := strings.Join(columns, ", ")
	_, err := tx.ExecContext(ctx, "INSERT INTO "+table+" ("+fields+") SELECT "+fields+" FROM "+stage)
	return err
}
