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

// The applications a role may open: «Стопперы», «АРМ ТУ», «Оборудование», «Планы продаж».
const (
	AppStoppers   = "stoppers"
	AppTerritory  = "territory"
	AppEquipment  = "equipment"
	AppSalesPlans = "sales-plans"
)

var RoleApps = []string{AppStoppers, AppTerritory, AppEquipment, AppSalesPlans}

type Position struct {
	SellerSelectionAvailable bool `json:"seller_selection_available"`
	StoreSelectionAvailable  bool `json:"store_selection_available"`
	StoreSelectionRequired   bool `json:"store_selection_required"`

	ID    int64  `json:"id"`
	Name  string `json:"name"`
	Roles []Role `json:"roles"`
}
type UserInput struct {
	LoginBlockedUntil *time.Time `json:"login_blocked_until"`
	Name              string     `json:"name"`
	UserToken         string     `json:"user_token"`
	Password          string     `json:"password"`
	IsAdmin           bool       `json:"is_admin"`
	Position          *int64     `json:"position"`
}
type PositionInput struct {
	SellerSelectionAvailable bool `json:"seller_selection_available"`
	StoreSelectionAvailable  bool `json:"store_selection_available"`
	StoreSelectionRequired   bool `json:"store_selection_required"`

	Name    string  `json:"name"`
	RoleIDs []int64 `json:"role_ids"`
}

type StoreSelectionSettings struct {
	SellerSelectionAvailable bool `json:"seller_selection_available"`
	StoreSelectionAvailable  bool `json:"store_selection_available"`
	StoreSelectionRequired   bool `json:"store_selection_required"`
}
