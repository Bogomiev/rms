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
	StoreID     string               `json:"store_id"`
	Code        string               `json:"code"`
	Name        string               `json:"name"`
	Address     string               `json:"address"`
	Plan        *float64             `json:"plan"`
	MonthPlan   *float64             `json:"month_plan,omitempty"`
	Retail      SalesChannel         `json:"retail"`
	Ecom        SalesChannel         `json:"ecom"`
	LastReceipt string               `json:"last_receipt"`
	Pace        *float64             `json:"pace"`
	Tasks       []StoreMonitorTask   `json:"tasks"`
	Sellers     []StoreMonitorSeller `json:"sellers"`
}

// StoreMonitorSeller is a seller of the store on the day: In — the time of the first «in», Out — of the «out» after the
// last «in» ("" — still in).
type StoreMonitorSeller struct {
	SellerID string `json:"seller_id"`
	Name     string `json:"name"`
	In       string `json:"in"`
	Out      string `json:"out"`
}

// StoreMonitorTask is a task of the day of a store (as the store sees it among its current tasks, done ones too):
// Status — new, in_progress or completed; Start — the time it starts; Pending — the tags to print of «Печать ценников».
type StoreMonitorTask struct {
	Name      string `json:"name"`
	ShortName string `json:"short_name"`
	Service   string `json:"service"`
	Status    string `json:"status"`
	Start     string `json:"start"`
	Pending   *int64 `json:"pending"`
}
