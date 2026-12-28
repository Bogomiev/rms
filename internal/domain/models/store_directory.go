package models

import "time"

// StoreDirectory is the stores directory of the administration: the stores with what the administration adds to them,
// the owners and the users to choose the territorial manager from.
type StoreDirectory struct {
	Stores  []DirectoryStore     `json:"stores"`
	Owners  []StoreOwner         `json:"owners"`
	Regions []Region             `json:"regions"`
	Users   []StoreDirectoryUser `json:"users"`
}

// DirectoryStore is a store of the directory: the columns of 1C (read-only) and of the administration.
type DirectoryStore struct {
	Store
	CreatedAt   time.Time         `json:"created_at"`
	UpdatedAt   time.Time         `json:"updated_at"`
	Status      string            `json:"status"`
	StatusDate  string            `json:"status_date"`
	Format      string            `json:"format"`
	Region      *int64            `json:"region_id"`
	TU          *int64            `json:"tu_user_id"`
	Owner       *int64            `json:"owner_id"`
	Hours       *StoreHours       `json:"hours"`
	SpecialDays []StoreSpecialDay `json:"special_days"`
	Testing     bool              `json:"testing"` // its site shows what is hidden from the other stores
}

// StoreCard is the card of a store for «АРМ ТУ»: the store of the directory (all its special days) with the owners, the
// regions and the users to choose the territorial manager from.
type StoreCard struct {
	Store   DirectoryStore       `json:"store"`
	Owners  []StoreOwner         `json:"owners"`
	Regions []Region             `json:"regions"`
	Users   []StoreDirectoryUser `json:"users"`
}

// StoreHours is the usual hours of a store: 7 days from Monday, ["10:00","22:00"] or null — a day off.
type StoreHours [7]*[2]string

// StoreSpecialDay overrides the usual hours of a store on the date.
type StoreSpecialDay struct {
	Day    string `json:"day"`
	Open   bool   `json:"open"`
	Opens  string `json:"opens"`
	Closes string `json:"closes"`
	Reason string `json:"reason"`
}

// Region is a region of the stores (a directory of the administration); Stores — how many stores it has.
type Region struct {
	ID     int64  `json:"id"`
	Name   string `json:"name"`
	Stores int    `json:"stores"`
}

// StoreOwner is the owner of stores: the own network or a franchisee.
type StoreOwner struct {
	ID          int64  `json:"id"`
	Name        string `json:"name"`
	LegalEntity string `json:"legal_entity"`
	Franchise   bool   `json:"franchise"`
}

// StoreDirectoryUser is a user to choose the territorial manager of a store from.
type StoreDirectoryUser struct {
	ID       int64  `json:"id"`
	Name     string `json:"name"`
	Position string `json:"position"`
}

// StorePatch changes stores: a missing field (null) stays as it is. TU, Owner and Region 0, Format and StatusDate ""
// clear the value; Hours with all the days null — the hours are not set; SpecialDays replace the special days.
type StorePatch struct {
	SalePointTag *string            `json:"sale_point_tag"`
	Status       *string            `json:"status"`
	StatusDate   *string            `json:"status_date"`
	Format       *string            `json:"format"`
	Region       *int64             `json:"region_id"`
	TU           *int64             `json:"tu_user_id"`
	Owner        *int64             `json:"owner_id"`
	Hours        *StoreHours        `json:"hours"`
	SpecialDays  *[]StoreSpecialDay `json:"special_days"`
	Testing      *bool              `json:"testing"`
}

// StoresPatch changes several stores at once (the group change of the directory).
type StoresPatch struct {
	IDs []string `json:"ids"`
	StorePatch
}
