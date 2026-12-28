package models

import "time"

// Role is a role of the positions: Name — its code (the site and RMS know a role by it), Title and Description — for
// people, Apps — the applications it opens (the administration is not among them: it is for the admins).
type Role struct {
	ID          int64    `json:"id"`
	Name        string   `json:"name"`
	Title       string   `json:"title"`
	Description string   `json:"description"`
	Apps        []string `json:"apps"`
}

// RoleInput creates or changes a role; Apps nil keeps the applications of the role as they are.
type RoleInput struct {
	Name        string    `json:"name"`
	Title       string    `json:"title"`
	Description string    `json:"description"`
	Apps        *[]string `json:"apps"`
}

// The applications a role may open: «Магазин» (the services of a store on the home page of the site), «Стопперы»,
// «АРМ ТУ», «Оборудование», «Планы продаж».
const (
	AppStore      = "store"
	AppStoppers   = "stoppers"
	AppTerritory  = "territory"
	AppEquipment  = "equipment"
	AppSalesPlans = "sales-plans"
	// AppMerchandiser is «АРМ товароведа»: the requests of the stores for approval (markdowns, returns, write-offs).
	AppMerchandiser = "merchandiser"
	// AppPricing is «АРМ ценообразователя»: the prices of 1C by the pricing models and the stores.
	AppPricing = "pricing"
	// AppFranchise is «АРМ УФ» (the manager of a franchise): the monitoring of the stores of the owner given to the user.
	AppFranchise = "franchise"
	// AppSupplies is «Хозснабжение»: the office side of the requests for stationery and household goods.
	AppSupplies = "supplies"
	// AppSuppliesPicking is the picking of these requests by the warehouse (a page of its own, not in the office panel).
	AppSuppliesPicking = "supplies-picking"
	// AppEquipmentService is the requests of the equipment for the technicians (a page of its own, not in the office panel).
	AppEquipmentService = "equipment-service"
)

var RoleApps = []string{AppStore, AppStoppers, AppTerritory, AppEquipment, AppSalesPlans, AppMerchandiser, AppPricing, AppFranchise, AppSupplies, AppSuppliesPicking, AppEquipmentService}

// Position is a position of the users: Name — its code (RMS knows the admin position by it), Title — for people.
type Position struct {
	SellerSelectionAvailable bool `json:"seller_selection_available"`
	StoreSelectionAvailable  bool `json:"store_selection_available"`
	StoreSelectionRequired   bool `json:"store_selection_required"`

	ID    int64  `json:"id"`
	Name  string `json:"name"`
	Title string `json:"title"`
	Roles []Role `json:"roles"`
}
type UserInput struct {
	LoginBlockedUntil *time.Time `json:"login_blocked_until"`
	Name              string     `json:"name"`
	UserToken         string     `json:"user_token"`
	Password          string     `json:"password"`
	IsAdmin           bool       `json:"is_admin"`
	Position          *int64     `json:"position"`
	// OwnerID: the owner (franchise) the user manages in «АРМ УФ».
	OwnerID *int64 `json:"owner_id"`
	// PinSecret: the new PIN sealed for the administration (set by the service with the hash).
	PinSecret string `json:"-"`
	// Badge: the barcode of the badge of a new user (set by «Исполнители»; a change of a user keeps the badge).
	Badge string `json:"-"`
}

// UserCredentials: a new token and PIN of a user to hand over.
type UserCredentials struct {
	UserToken string `json:"user_token"`
	PIN       string `json:"pin"`
}
type PositionInput struct {
	SellerSelectionAvailable bool `json:"seller_selection_available"`
	StoreSelectionAvailable  bool `json:"store_selection_available"`
	StoreSelectionRequired   bool `json:"store_selection_required"`

	Name    string  `json:"name"`
	Title   string  `json:"title"`
	RoleIDs []int64 `json:"role_ids"`
}

type StoreSelectionSettings struct {
	SellerSelectionAvailable bool `json:"seller_selection_available"`
	StoreSelectionAvailable  bool `json:"store_selection_available"`
	StoreSelectionRequired   bool `json:"store_selection_required"`
}
