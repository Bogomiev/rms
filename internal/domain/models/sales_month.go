package models

// SalesMonthData is the month to date of every open store (not closed in 1C), read for the network at once: the widget
// of a store shows its month and its place in the network by it. Day is today's day of the month, Days — the days
// in the month.
type SalesMonthData struct {
	Date   string
	Day    int
	Days   int
	Stores []SalesMonthStore
}

// SalesMonthStore is a store of SalesMonthData. Plan* are the plans (0 without a plan for the month): of the month,
// of today, of the days before today (Past) and before yesterday (Before). Sum* are the sales — the receipts and the
// e-com orders delivered, cancelled ones aside — of today, of the days before today and before yesterday. Pace is the
// share of a day's retail sales the store usually makes by now (nil: too little history).
type SalesMonthStore struct {
	StoreID    string
	Name       string
	HasPlan    bool
	PlanMonth  float64
	PlanToday  float64
	PlanPast   float64
	PlanBefore float64
	SumToday   float64
	SumPast    float64
	SumBefore  float64
	Pace       *float64
}

// SalesMonth is the month to date block of the widget of a store: the plan of the month (nil: no plan), the plan and
// the sales of the days before today; Today and Past — the place of the store in the network by the share of the plan
// done with today (today's plan by the usual pace) and by the days before today only (nil: no place).
type SalesMonth struct {
	Day      int         `json:"day"`
	Days     int         `json:"days"`
	Plan     *float64    `json:"plan"`
	PlanPast float64     `json:"plan_past"`
	SumPast  float64     `json:"sum_past"`
	Today    *SalesPlace `json:"today"`
	Past     *SalesPlace `json:"past"`
}

// SalesPlace is a place in the rating of the network: now, the day before (Was) and of how many stores.
type SalesPlace struct {
	Place int `json:"place"`
	Was   int `json:"was"`
	Total int `json:"total"`
}

// SalesRating is the rating of the stores of the network by the share of the plan done since the 1st: with today
// (Period "today") or the days before today ("past"); Last is the last day counted.
type SalesRating struct {
	Period string             `json:"period"`
	Date   string             `json:"date"`
	Last   int                `json:"last"`
	Stores []SalesRatingStore `json:"stores"`
}

type SalesRatingStore struct {
	StoreID string  `json:"store_id"`
	Name    string  `json:"name"`
	Rank    int     `json:"rank"`
	Share   float64 `json:"share"`
	Sum     float64 `json:"sum"`
}
