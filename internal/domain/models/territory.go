package models

// SellerEvent is a seller of a store coming in (Kind «in»: the badge scanned on the site of the store) or out («out»:
// «Выйти»); the seller is the one 1C found by the badge.
type SellerEvent struct {
	StoreID    string `json:"store_id"`
	SellerID   string `json:"seller_id"`
	SellerName string `json:"seller_name"`
	Kind       string `json:"kind"`
}

// FavoriteStores is the list of the favourite stores of a user («Мои магазины»).
type FavoriteStores struct {
	Stores []string `json:"stores"`
}
