package models

// StoreMonitor is the monitoring of the stores (the office app «Мониторинг магазинов»): every open store (not
// closed in 1C) with its sales today against the plan of the day and its tasks of the day. Now is the time of the
// server in the time zone of the stores, Date is the day shown: today, or yesterday (Day «yesterday»: the day as a whole);
// Day «month» — since From (the 1st) to Date (today) added up.
type StoreMonitor struct {
	Day    string              `json:"day"`
	Now    string              `json:"now"`
	Date   string              `json:"date"`
	From   string              `json:"from,omitempty"`
	Stores []StoreMonitorStore `json:"stores"`
}

// StoreMonitorStore is a store today: Plan — the plan of the day (nil: no plan for the month; the month — of the days
// since the 1st with today, MonthPlan — of the whole month); Retail — the receipts,
// Ecom — the orders delivered today (cancelled aside); LastReceipt — the time of the last receipt ("" — none today);
// Pace — the share of a day's retail sales the store usually makes by now (last four weeks; nil — too little history).
type StoreMonitorStore struct {
	StoreID      string               `json:"store_id"`
	Code         string               `json:"code"`
	Name         string               `json:"name"`
	Address      string               `json:"address"`
	Status       string               `json:"status"`
	Region       string               `json:"region"`
	TU           string               `json:"tu"`
	Opens        string               `json:"opens"`
	Closes       string               `json:"closes"`
	DayOff       bool                 `json:"day_off"`
	Special      string               `json:"special"`
	StatusDate   string               `json:"status_date"`
	Format       string               `json:"format"`
	Owner        string               `json:"owner"`
	OwnerID      int64                `json:"owner_id"`
	LegalEntity  string               `json:"legal_entity"`
	Franchise    bool                 `json:"franchise"`
	Hours        *StoreHours          `json:"hours"`
	SpecialDays  []StoreSpecialDay    `json:"special_days"`
	FirstReceipt string               `json:"first_receipt"`
	Plan         *float64             `json:"plan"`
	MonthPlan    *float64             `json:"month_plan,omitempty"`
	Retail       SalesChannel         `json:"retail"`
	Ecom         SalesChannel         `json:"ecom"`
	LastReceipt  string               `json:"last_receipt"`
	Pace         *float64             `json:"pace"`
	Tasks        []StoreMonitorTask   `json:"tasks"`
	Sellers      []StoreMonitorSeller `json:"sellers"`
	// Report: the retail sales report (ОРП) of yesterday is in — for a store that sold yesterday, in the views of today
	// and yesterday (nil — it did not sell, or the month).
	Report *bool `json:"report,omitempty"`
}

// The store of the monitoring also has (the stores directory): Status — on or opening, Region and TU — the names of
// its region and territorial manager, Opens/Closes — its hours on the day ("" — not set; a special day overrides),
// DayOff — a day off, Special — the reason of a special day; FirstReceipt — the time of the first receipt of the day.
// FranchiseOwner: an owner that is a franchise (the choice of «АРМ УФ» for a user without an owner given).
type FranchiseOwner struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}

// The card of the store: StatusDate — the date of its status, Format, Owner with LegalEntity and Franchise, Hours — the
// usual hours of the week (nil — not set), SpecialDays — the special days from the day shown on.

// StoreHoursSales is the sales of a store by hour on the day: Fact — the receipts of the hour, Usual — the share of the
// sales of a day the store usually makes in that hour (the last four weeks).
type StoreHoursSales struct {
	StoreID string      `json:"store_id"`
	Date    string      `json:"date"`
	Hours   []HourSales `json:"hours"`
}
// StoreDaysSales is the plan and the sales by channel of each day (day 1 first) of the current month of a store;
// Current is today, Plan is nil without a plan.
type StoreDaysSales struct {
	StoreID string    `json:"store_id"`
	Year    int       `json:"year"`
	Month   int       `json:"month"`
	Days    int       `json:"days"`
	Current string    `json:"current"`
	Plan    []float64 `json:"plan"`
	Retail  []float64 `json:"retail"`
	Ecom    []float64 `json:"ecom"`
}

type HourSales struct {
	Hour  int     `json:"hour"`
	Fact  float64 `json:"fact"`
	Usual float64 `json:"usual"`
}

// StoreMonitorSeller is a seller of the store on the day: In — the time of the first «in», Out — of the «out» after the
// last «in» ("" — still in), Active — of the last action on a device of the store ("" — none that day).
type StoreMonitorSeller struct {
	SellerID string `json:"seller_id"`
	Name     string `json:"name"`
	In       string `json:"in"`
	Out      string `json:"out"`
	Active   string `json:"active"`
}

// StoreMonitorTask is a task of the day of a store (as the store sees it among its current tasks, done ones too):
// Status — new, in_progress or completed; Start — the time it starts; Pending — the tags to print of «Печать ценников»,
// the receipts not accepted of «Приёмка» (Total — the receipts of the task).
type StoreMonitorTask struct {
	Name      string `json:"name"`
	ShortName string `json:"short_name"`
	Service   string `json:"service"`
	Status    string `json:"status"`
	Start     string `json:"start"`
	Pending   *int64 `json:"pending"`
	Total     *int64 `json:"total,omitempty"`
	// Later: «Приёмка» of a past day — the receipts accepted after the day (Pending counts those not accepted by now).
	Later *int64 `json:"later,omitempty"`
}

// The task «Приёмка» of a day: not a task of the task types, made of the receipts of goods of the store (goods_receipts).
const (
	ReceiptTaskName    = "Приёмка"
	ReceiptTaskService = "goods_receipt"
)
