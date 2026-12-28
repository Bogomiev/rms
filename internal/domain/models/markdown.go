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
	// The request of «АРМ товароведа»: its kind (a markdown, a return or a write-off), the reason the store gives, the
	// message of the office with its decision, who checked a markdown approved automatically and when.
	Kind      string `json:"kind"`
	Reason    string `json:"reason"`
	Decision  string `json:"decision"`
	CheckedBy string `json:"checked_by"`
	CheckedAt string `json:"checked_at"`
	// Manual: the office cancelled its approval — it waits for the office, RMS does not approve it automatically.
	Manual bool `json:"manual"`
	// AutoAt: when RMS approves the pending request automatically if the office does not decide it (a moment of RMS),
	// Rule — the code of the rule that approves it then or approved it, Review — the approval is shown for the check;
	// given to the office only, the store is not told that the approval is automatic.
	AutoAt string `json:"auto_at,omitempty"`
	Rule   string `json:"rule,omitempty"`
	Review bool   `json:"review"`
	// Judged: the rules looked at the request and left it to the office.
	Judged bool `json:"-"`
	// Marked: the product is marked (Честный ЗНАК); Marks — the marking codes of its units sent with the request.
	Marked bool     `json:"marked"`
	Marks  []string `json:"marks"`
	// A return or a write-off sent (done): the return request it went to 1C with and its status there, the document — the
	// number of the document of 1C for a return (empty until 1C gives it), the one entered by the store for a write-off.
	ReturnRequestID string `json:"return_request_id"`
	ReturnStatus    string `json:"return_status"`
	// ReturnQueue: the sending of the return to 1C — pending, processing, done or failed (empty for another request).
	ReturnQueue string `json:"return_queue"`
	Document        string `json:"document"`
}

// The kinds of the requests of the stores (markdowns keeps all of them).
const (
	RequestMarkdown = "markdown"
	RequestReturn   = "return"
	RequestWriteOff = "writeoff"
)

// GoodsRequestDecision approves or rejects a request: the discount of an approved markdown (%), the message to the
// store (required to reject).
type GoodsRequestDecision struct {
	Discount *int   `json:"discount"`
	Message  string `json:"message"`
}

// MarkdownInput sends a batch for approval: a markdown (by default), a return or a write-off.
type MarkdownInput struct {
	Kind      string  `json:"kind"`
	StoreID   string  `json:"store_id"`
	ProductID string  `json:"product_id"`
	Quantity  float64 `json:"quantity"`
	Produced  string  `json:"produced"`
	Expires   string  `json:"expires"`
	ShelfLife string  `json:"shelf_life"`
	Comment   string  `json:"comment"`
	// Marks: the marking codes of a marked product, one per unit (none for another product).
	Marks []string `json:"marks"`
	// ReasonID: the typical reason (nil — not chosen: the rules are off, or an old page of the site; the office decides).
	ReasonID *int64 `json:"reason_id"`
}

// GoodsSend sends the approved returns of a store to 1C (Seller — the seller of the store sending them) or writes off its
// approved write-offs (Document — the document of the write-off).
type GoodsSend struct {
	StoreID  string  `json:"store_id"`
	Kind     string  `json:"kind"`
	IDs      []int64 `json:"ids"`
	Seller   string  `json:"seller"`
	Document string  `json:"document"`
}

// MarkdownProduct is a product found by a scanned barcode with the quantity the scan adds: 1 for a piece, the
// weight in kg from a weighed barcode.
type MarkdownProduct struct {
	ID       string  `json:"id"`
	Code     string  `json:"code"`
	Name     string  `json:"name"`
	Barcode  string  `json:"barcode"`
	IsWeight bool    `json:"is_weight"`
	Marked   bool    `json:"marked"`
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

// RequestStores is the assignment of the stores in «АРМ товароведа»: the stores (the archived and those closed in 1C
// left out) with their managers, the managers of the department (the users given the application and those assigned)
// and the user asking with their settings (nil — not changed yet).
type RequestStores struct {
	Stores   []RequestStore   `json:"stores"`
	Managers []RequestManager `json:"managers"`
	Me       int64            `json:"me"`
	Settings *RequestSettings `json:"settings"`
}

// RequestSettings are the personal settings of a user in «Заявки»: whose stores are shown (my, fav, none, all, m<id> of
// a manager; empty — not chosen), the favourite stores, whether the finished requests are shown and for how many days.
type RequestSettings struct {
	Scope     string   `json:"scope"`
	Favorites []string `json:"favorites"`
	ShowDone  bool     `json:"show_done"`
	Depth     int      `json:"depth"`
}

// RequestSearch is what the number of a request or of a document finds, however old: the requests (with the others of
// the same document) and the returns of 1C made without a request.
type RequestSearch struct {
	Requests []Markdown    `json:"requests"`
	Returns  []StoreReturn `json:"returns"`
}

// RequestStore is a store with the manager handling its requests (nil — not assigned).
type RequestStore struct {
	ID           string `json:"id"`
	Code         string `json:"code"`
	Name         string `json:"name"`
	Merchandiser *int64 `json:"merchandiser_id"`
}

// RequestManager is a manager of the department.
type RequestManager struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}

// StoreMerchandiser assigns a store to a manager (nil — not assigned).
type StoreMerchandiser struct {
	Merchandiser *int64 `json:"merchandiser_id"`
}

// RequestEvent is a change of a request: the status it got (held — the automatic approval was stopped), who changed it
// (empty — RMS), when (a moment of RMS) and the code of the rule that approved it.
type RequestEvent struct {
	Status string `json:"status"`
	By     string `json:"by"`
	At     string `json:"at"`
	Rule   string `json:"rule,omitempty"`
}
