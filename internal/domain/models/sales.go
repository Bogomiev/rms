package models

import (
	"encoding/json"

	"github.com/google/uuid"
)

type Sales struct {
	Orders             []EcomOrder         `json:"orders"`
	OrderItems         []EcomOrderItem     `json:"ordersItems"`
	Receipts           []SalesReceipt      `json:"receipts"`
	ReceiptItems       []ReceiptItem       `json:"receiptsItems"`
	RetailSalesReports []RetailSalesReport `json:"retailSalesReports"`
}

type EcomOrder struct {
	ID                uuid.UUID   `json:"id"`
	Number            string      `json:"number"`
	Source            string      `json:"source"`
	ExternalID        string      `json:"external_id"`
	StoreID           uuid.UUID   `json:"store_id"`
	ShipmentStoreName string      `json:"shipment_store_name"`
	Status            string      `json:"status"`
	Address           string      `json:"address"`
	DeliveryMethod    string      `json:"deliveryMethod"`
	OrderCreatedAt    string      `json:"order_created_at"`
	DeliveryDate      string      `json:"delivery_date"`
	DeliveryTime      string      `json:"delivery_time"`
	DeliveryTimeBy    string      `json:"delivery_time_by"`
	Comment           string      `json:"comment"`
	NumberItems       int         `json:"number_items"`
	Amount            json.Number `json:"amount"`
}

type EcomOrderItem struct {
	OrderID   uuid.UUID   `json:"order_id"`
	ProductID uuid.UUID   `json:"product_id"`
	StoreID   uuid.UUID   `json:"store_id"`
	Quantity  json.Number `json:"quantity"`
	Price     json.Number `json:"price"`
	Amount    json.Number `json:"amount"`
	Canceled  bool        `json:"canceled"`
	Line      int         `json:"line"`
}

type SalesReceipt struct {
	ID                        uuid.UUID   `json:"id"`
	Number                    string      `json:"numbr"`
	Date                      string      `json:"date"`
	StoreID                   uuid.UUID   `json:"store_id"`
	CashRegisterReceiptNumber int         `json:"cashRegisterReceiptNumber"`
	ShiftDate                 string      `json:"shiftDate"`
	ShiftNumber               int         `json:"shiftNumber"`
	Cashier                   string      `json:"cashier"`
	NumberItems               int         `json:"number_items"`
	Amount                    json.Number `json:"amount"`
}

type ReceiptItem struct {
	ReceiptID uuid.UUID   `json:"receipt_id"`
	ProductID uuid.UUID   `json:"product_id"`
	StoreID   uuid.UUID   `json:"store_id"`
	Quantity  json.Number `json:"quantity"`
	Price     json.Number `json:"price"`
	Amount    json.Number `json:"amount"`
	Line      int         `json:"line"`
}

type RetailSalesReport struct {
	OrderID     uuid.UUID   `json:"order_id"`
	StoreID     uuid.UUID   `json:"store_id"`
	Number      string      `json:"number"`
	Date        string      `json:"date"`
	ShiftDate   string      `json:"shiftDate"`
	ShiftNumber int         `json:"shiftNumber"`
	Amount      json.Number `json:"amount"`
}
