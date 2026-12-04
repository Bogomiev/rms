package models

// SalesPlanStore is a store in the table of plans.
type SalesPlanStore struct {
	ID   string `json:"id"`
	Code string `json:"code"`
	Name string `json:"name"`
}

// SalesPlanUpload is an entry of the journal: a file upload (kind "file") or a manual edit (kind "edit").
// Active marks the file upload in force for its month. Reason: why the plan of a closed month was uploaded; Retro:
// the upload came after its month was over.
type SalesPlanUpload struct {
	ID        int64  `json:"id"`
	Year      int    `json:"year"`
	Month     int    `json:"month"`
	Kind      string `json:"kind"`
	File      string `json:"file"`
	StoreID   string `json:"store_id"`
	StoreName string `json:"store_name"`
	OldAmount *int64 `json:"old_amount"`
	NewAmount *int64 `json:"new_amount"`
	Stores    int    `json:"stores"`
	Amount    int64  `json:"amount"`
	User      string `json:"user"`
	At        string `json:"at"`
	Active    bool   `json:"active"`
	Reason    string `json:"reason"`
	Retro     bool   `json:"retro"`
}

// SalesPlanPeriod is a part of a month in the file of a plan: the days From..To and the plan of the store for them.
// The periods of a store cover the month day by day; the plan of a day is the share of its period in the plan of the
// month spread evenly over the days of the period.
type SalesPlanPeriod struct {
	From   int   `json:"from"`
	To     int   `json:"to"`
	Amount int64 `json:"amount"`
}

// SalesPlan is the plan of a store for a month: Amount is in force (nil: removed by hand), FileAmount came from the
// file (nil: the store was not in it); EditedBy and EditedAt are set when the plan was corrected by hand. Periods
// come from the file (empty: the plan of the month is spread evenly over its days). DayMethod: how the plan is split by
// day (even, week, custom, file; "" — not split).
type SalesPlan struct {
	StoreID    string            `json:"store_id"`
	Month      int               `json:"month"`
	Amount     *int64            `json:"amount"`
	FileAmount *int64            `json:"file_amount"`
	EditedBy   string            `json:"edited_by"`
	EditedAt   string            `json:"edited_at"`
	Periods    []SalesPlanPeriod `json:"periods"`
	DayMethod  string            `json:"day_method"`
}

// SalesPlanYear is the table of a year: the stores, the upload in force of each month (nil: no plan) and the plans.
type SalesPlanYear struct {
	Year    int                `json:"year"`
	Stores  []SalesPlanStore   `json:"stores"`
	Months  []*SalesPlanUpload `json:"months"`
	Plans   []SalesPlan        `json:"plans"`
	Current string             `json:"current"`
}

type SalesPlanRow struct {
	StoreID string            `json:"store_id"`
	Amount  int64             `json:"amount"`
	Periods []SalesPlanPeriod `json:"periods,omitempty"`
}

// SalesPlanImport replaces the plan of a month with the rows of a file. A closed (past) month takes ConfirmPast, with
// the Reason of the change.
type SalesPlanImport struct {
	Year        int            `json:"year"`
	Month       int            `json:"month"`
	File        string         `json:"file"`
	Rows        []SalesPlanRow `json:"rows"`
	ConfirmPast bool           `json:"confirm_past"`
	Reason      string         `json:"reason"`
}

// SalesPlanEdit corrects the plan of a store for a month; Amount nil removes it.
type SalesPlanEdit struct {
	Year    int    `json:"year"`
	Month   int    `json:"month"`
	StoreID string `json:"store_id"`
	Amount  *int64 `json:"amount"`
}

// SalesPlanDayStore is a store in the stats of a month by day: the plan of each day (nil: no plan for the month) and
// the sales of each day in the store (receipts) and in e-com (orders by the delivery date), in rubles. Day 1 is [0].
// Method: how the plan is split by day ("" — not split).
type SalesPlanDayStore struct {
	StoreID string    `json:"store_id"`
	Method  string    `json:"method"`
	Plan    []float64 `json:"plan"`
	Retail  []float64 `json:"retail"`
	Ecom    []float64 `json:"ecom"`
}

// SalesPlanDays is the stats of a month by day: the stores with a plan or sales in the month; Current is today.
type SalesPlanDays struct {
	Year    int                 `json:"year"`
	Month   int                 `json:"month"`
	Days    int                 `json:"days"`
	Current string              `json:"current"`
	Stores  []SalesPlanDayStore `json:"stores"`
}

// SalesPlanSplitStore is the coefficients of the days of a month for a store (day 1 first).
type SalesPlanSplitStore struct {
	StoreID string    `json:"store_id"`
	Weights []float64 `json:"weights"`
}

// SalesPlanSplit spreads the plans of stores for a month over its days: the method (even, week, custom, file), the
// coefficients of Monday..Sunday for "week" and the coefficients of the days of each store.
type SalesPlanSplit struct {
	Year   int                   `json:"year"`
	Month  int                   `json:"month"`
	Method string                `json:"method"`
	Week   []float64             `json:"week"`
	Stores []SalesPlanSplitStore `json:"stores"`
}

// SalesPlanGenerate forms the plan of a month from the plan in force of another month: the plan of each store times
// K (Overrides: the coefficient of a store), rounded to a thousand rubles. Stores: only these stores (their plans are
// replaced, the others stay); none — every store of the base month (the plan of the month is replaced as a whole).
// Days: split the new plans by day the way the base month is split (evenly or by the days of the week). File is the
// label of the upload in the journal.
type SalesPlanGenerate struct {
	Year      int                `json:"year"`
	Month     int                `json:"month"`
	BaseYear  int                `json:"base_year"`
	BaseMonth int                `json:"base_month"`
	K         float64            `json:"k"`
	Overrides map[string]float64 `json:"overrides"`
	Stores    []string           `json:"stores"`
	Days      bool               `json:"days"`
	File      string             `json:"file"`
}

// SalesWeekdays is how the sales of the network spread over the days of the week in the last Weeks weeks: the
// coefficient of each day Monday..Sunday to the average day (nil: too little history).
type SalesWeekdays struct {
	Weeks int       `json:"weeks"`
	Coef  []float64 `json:"coef"`
}

// SalesChannel is the sales of a channel for a day: the sum in rubles, receipts (orders for e-com) and their lines.
type SalesChannel struct {
	Sum   float64 `json:"sum"`
	Count int     `json:"count"`
	Lines int     `json:"lines"`
}

// StoreSalesDay is the sales of a store for a day against its plan (the plan of the month spread over its days,
// by the periods of the file when it has them; nil: no plan). Report tells whether the retail sales report of the day is in (yesterday only).
type StoreSalesDay struct {
	Date   string       `json:"date"`
	Plan   *float64     `json:"plan"`
	Retail SalesChannel `json:"retail"`
	Ecom   SalesChannel `json:"ecom"`
	Report *bool        `json:"report"`
}

// StoreSales is the dashboard widget of a store: today and yesterday. Pace is the share of a day's retail sales
// usually made by Now (from the last four weeks; nil: too little history); LastReceipt is the time of the last
// receipt today ("" when there is none); Month is the month to date and the place in the network (nil: a store closed
// in 1C).
type StoreSales struct {
	Now         string        `json:"now"`
	LastReceipt string        `json:"last_receipt"`
	Pace        *float64      `json:"pace"`
	Today       StoreSalesDay `json:"today"`
	Yesterday   StoreSalesDay `json:"yesterday"`
	Month       *SalesMonth   `json:"month"`
}
