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
	// Hall is the hall of the store (nil — its plan is not drawn), Layout — the status of the plan, Placed — the units on it.
	Hall   *StoreHall `json:"hall"`
	Layout string     `json:"layout"`
	Placed int        `json:"placed"`
}

// StoreHall is the hall of a store, a rectangle in centimetres; Door — the middle of the entrance in the lower wall from the
// left corner.
type StoreHall struct {
	Width int `json:"width"`
	Depth int `json:"depth"`
	Door  int `json:"door"`
}

// The statuses of the plan of a store.
const (
	LayoutDev    = "dev"    // being drawn
	LayoutReview = "review" // to be approved
	LayoutOK     = "ok"     // approved
)

// PlanSpot is where a unit stands on the plan: the upper left corner of its place in centimetres from the one of the hall and
// where its front looks (0 — down, 90 — left, 180 — up, 270 — right).
type PlanSpot struct {
	X   int `json:"x"`
	Y   int `json:"y"`
	Rot int `json:"rot"`
}

// StoreLayoutUnit is a unit on the plan.
type StoreLayoutUnit struct {
	ID int64 `json:"id"`
	PlanSpot
}

// StoreLayout is the whole plan of a store; the units of the store left out of Units are off the plan.
type StoreLayout struct {
	StoreID string `json:"store_id"`
	StoreHall
	Status string            `json:"status"`
	Units  []StoreLayoutUnit `json:"units"`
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
	// Plan is where the unit stands on the plan of the hall; nil — not on the plan.
	Plan *PlanSpot `json:"plan"`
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
