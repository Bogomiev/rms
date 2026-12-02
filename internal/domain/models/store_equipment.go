package models

// EquipmentStore is a store in the list of the equipment: the number of its units by equipment type (type id →
// units) and in total.
type EquipmentStore struct {
	ID      string        `json:"id"`
	Code    string        `json:"code"`
	Name    string        `json:"name"`
	Address string        `json:"address"`
	Counts  map[int64]int `json:"counts"`
	Total   int           `json:"total"`
}

// StoreEquipment is a unit of equipment in a store: a model of a type, numbered among the units of the type in
// the store (the code is the code of the type and the number). Shelves is null when the unit has as many shelves
// as its model; Name is the name of the unit (empty — the name of its model).
type StoreEquipment struct {
	ID      int64  `json:"id"`
	StoreID string `json:"store_id"`
	TypeID  int64  `json:"type_id"`
	ModelID int64  `json:"model_id"`
	No      int    `json:"no"`
	Name    string `json:"name"`
	Shelves *int   `json:"shelves"`
	InvNo   string `json:"inv_no"`
	Place   string `json:"place"`
}

// StoreEquipmentInput adds a unit to a store or saves it; a saved unit keeps its store and its type (another
// model of the same type only).
type StoreEquipmentInput struct {
	StoreID string `json:"store_id"`
	ModelID int64  `json:"model_id"`
	Name    string `json:"name"`
	Shelves *int   `json:"shelves"`
	InvNo   string `json:"inv_no"`
	Place   string `json:"place"`
}
