package models

// GoodsReceipt is a receipt of goods of a store in 1C (GetGoodsReceipts): a document of a type (RECEIPT, TRANSFER,
// ACCEPTANCE_ON_CONSIGNMENT) with its status — NEW, SHIPPED (the store is to accept it), ACCEPTED.
type GoodsReceipt struct {
	Type      string  `json:"type"`
	ID        string  `json:"id"`
	Number    string  `json:"number"`
	Status    string  `json:"status"`
	CreatedAt string  `json:"created_at"`
	Sender    string  `json:"sender"`
	Amount    float64 `json:"amount"`
}

// The statuses of a receipt in 1C that make it a task of the store: shipped to accept, accepted.
const (
	ReceiptShipped  = "SHIPPED"
	ReceiptAccepted = "ACCEPTED"
)
