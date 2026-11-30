package models

// Markdown is a position of a markdown request: a batch (a product and its production date) in a store. The
// store sees its active positions and those finished today. Dates are YYYY-MM-DD, moments — YYYY-MM-DDTHH:MM:SS in
// the scheduler timezone. Price is the current regular price of the product in the store (per kg for weighed
// goods), Barcode — its main barcode (a template like 2_PPPPP00000_ for weighed goods). Discount is set on approval
// and kept after the store finishes the position.
// StatusBy is empty when the last change was automatic.
type Markdown struct {
	ID        int64    `json:"id"`
	StoreID   string   `json:"store_id"`
	StoreCode string   `json:"store_code"`
	StoreName string   `json:"store_name"`
	ProductID string   `json:"product_id"`
	Code      string   `json:"code"`
	Name      string   `json:"name"`
	Barcode   string   `json:"barcode"`
	IsWeight  bool     `json:"is_weight"`
	Price     *string  `json:"price"`
	Quantity  float64  `json:"quantity"`
	Produced  string   `json:"produced"`
	Expires   string   `json:"expires"`
	ShelfLife string   `json:"shelf_life"`
	Comment   string   `json:"comment"`
	Status    string   `json:"status"`
	Discount  *int     `json:"discount"`
	CreatedBy string   `json:"created_by"`
	CreatedAt string   `json:"created_at"`
	StatusBy  string   `json:"status_by"`
	StatusAt  string   `json:"status_at"`
	Photos    []string `json:"photos"`
}

// MarkdownInput sends a batch for approval.
type MarkdownInput struct {
	StoreID   string  `json:"store_id"`
	ProductID string  `json:"product_id"`
	Quantity  float64 `json:"quantity"`
	Produced  string  `json:"produced"`
	Expires   string  `json:"expires"`
	ShelfLife string  `json:"shelf_life"`
	Comment   string  `json:"comment"`
}

// MarkdownProduct is a product found by a scanned barcode with the quantity the scan adds: 1 for a piece, the
// weight in kg from a weighed barcode.
type MarkdownProduct struct {
	ID       string  `json:"id"`
	Code     string  `json:"code"`
	Name     string  `json:"name"`
	Barcode  string  `json:"barcode"`
	IsWeight bool    `json:"is_weight"`
	Price    *string `json:"price"`
	Quantity float64 `json:"quantity"`
}

// MarkdownPhoto is a photo of a position stored in S3.
type MarkdownPhoto struct {
	ID          string
	MarkdownID  int64
	Key         string
	ContentType string
	Size        int
}
