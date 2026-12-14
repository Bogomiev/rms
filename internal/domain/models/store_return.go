package models

// StoreReturn is a return request of a store as «АРМ товароведа» sees it (read only: the store sends it, RMS keeps it
// and sends it to 1C through the queue). Date — YYYY-MM-DDTHH:MM:SS in the time of the stores; Number — the number 1C
// gave ("" — none yet); Manager — the user who saved it, Seller — the seller of the store (the last name RMS saw).
// Lines — the number of lines, Units — the quantity, Marks — the marking codes, Product — the name of the product of
// the first line.
// The sending to 1C: Queue — the state of the last message ("" — none, pending, processing, done, failed) with its
// attempts, the last error and the time it was queued. Items are given for one request only.
type StoreReturn struct {
	ID          string            `json:"id"`
	Date        string            `json:"date"`
	Number      string            `json:"number"`
	Status      string            `json:"status"`
	StoreID     string            `json:"store_id"`
	StoreCode   string            `json:"store_code"`
	StoreName   string            `json:"store_name"`
	Manager     string            `json:"manager"`
	Seller      string            `json:"seller"`
	Lines       int               `json:"lines"`
	Units       float64           `json:"units"`
	Marks       int               `json:"marks"`
	Product     string            `json:"product"`
	Queue       string            `json:"queue"`
	Attempts    int               `json:"attempts"`
	MaxAttempts int               `json:"max_attempts"`
	Error       string            `json:"error"`
	QueuedAt    string            `json:"queued_at"`
	Items       []StoreReturnLine `json:"items,omitempty"`
}

// StoreReturnLine is a line of a return request: the product, its quantity and the marking codes of its units.
type StoreReturnLine struct {
	Line      int      `json:"line"`
	ProductID string   `json:"product_id"`
	Code      string   `json:"code"`
	Name      string   `json:"name"`
	Amount    float64  `json:"amount"`
	Marks     []string `json:"marks"`
}
