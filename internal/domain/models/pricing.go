package models

// PriceModel is a pricing model of «АРМ ценообразователя»: a price type of 1C the stores sell by (PriceType), named by
// the office (Name empty — not named yet). Flagship is the store whose prices stand for the model; PromoType — the
// promotional price type most of its stores have; Stores — how many open stores sell by it.
type PriceModel struct {
	PriceType string `json:"price_type"`
	Name      string `json:"name"`
	Flagship  string `json:"flagship_store_id"`
	PromoType string `json:"promo_type"`
	Stores    int    `json:"stores"`
}

// PriceModelInput names a model and marks its flagship store (empty — none).
type PriceModelInput struct {
	Name     string `json:"name"`
	Flagship string `json:"flagship_store_id"`
}

// PricingStore is a store with its price types (the model and the promotional one). Closed — closed in 1C (the name
// starts with «ЯЯЯ»).
type PricingStore struct {
	ID        string `json:"id"`
	Code      string `json:"code"`
	Name      string `json:"name"`
	Address   string `json:"address"`
	Status    string `json:"status"`
	Closed    bool   `json:"closed"`
	Format    string `json:"format"`
	Region    string `json:"region"`
	PriceType string `json:"price_type"`
	PromoType string `json:"promo_type"`
}

// ModelPrice is the price of a product in a model now: Price — the regular one since ChangedAt, Prev — the regular one
// before it (nil — none), Next — the regular one 1C set from NextAt (nil — none), Promo — the promotional one of the
// model (nil — no promotion) till PromoEnd (empty — not set). Dates are YYYY-MM-DD in the time of the stores.
type ModelPrice struct {
	Price     *float64 `json:"price"`
	ChangedAt string   `json:"changed_at"`
	Prev      *float64 `json:"prev"`
	Next      *float64 `json:"next"`
	NextAt    string   `json:"next_at"`
	Promo     *float64 `json:"promo"`
	PromoEnd  string   `json:"promo_end"`
}

// PromoPrice is the promotional price of a product now by a promotional price type till End (empty — not set).
type PromoPrice struct {
	Price float64 `json:"price"`
	End   string  `json:"end"`
}

// PricedProduct is a product with its prices by model (the key — the price type of the model), its promotional prices
// by the promotional price types of the open stores (a store with its own one differs from its model; the key — the
// promotional price type) and its place in the own product hierarchy (empty — not in it).
type PricedProduct struct {
	ID       string                `json:"id"`
	Code     string                `json:"code"`
	Name     string                `json:"name"`
	IsWeight bool                  `json:"is_weight"`
	Inactive bool                  `json:"inactive"`
	Archived bool                  `json:"archived"`
	Category string                `json:"category"`
	Group    string                `json:"grp"`
	Subgroup string                `json:"subgroup"`
	Prices   map[string]ModelPrice `json:"prices"`
	Promos   map[string]PromoPrice `json:"promos"`
}

// PriceRecord is a record of a price of 1C: of the regular (Promo false) or the promotional price type of a model.
type PriceRecord struct {
	PriceType string  `json:"price_type"`
	Promo     bool    `json:"promo"`
	Period    string  `json:"period"`
	Price     float64 `json:"price"`
}
