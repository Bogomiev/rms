package models

import "github.com/google/uuid"

// StorageGroup describes the conditions a product must be kept in: a temperature range in °C, or no
// cooling (dry shelf) when TempMin and TempMax are nil. DefaultTypeID is the equipment type the products
// of the group go to in a store (nil — not set). Products counts the products of the group, Active those
// of them in the active assortment (stock above zero in at least one store). TypeIDs are the equipment types allowed
// for the group (set by hand); the default type is one of them.
type StorageGroup struct {
	ID            int64    `json:"id"`
	Name          string   `json:"name"`
	Note          string   `json:"note"`
	Icon          string   `json:"icon"`
	TempMin       *float64 `json:"temp_min"`
	TempMax       *float64 `json:"temp_max"`
	DefaultTypeID *int64   `json:"default_type_id"`
	TypeIDs       []int64  `json:"type_ids"`
	Products      int64    `json:"products"`
	Active        int64    `json:"active"`
}

// StorageGroupInput is a group to save. TypeIDs are its allowed equipment types (nil — keep them); the default type
// becomes allowed when it is not.
type StorageGroupInput struct {
	Name          string   `json:"name"`
	Note          string   `json:"note"`
	Icon          string   `json:"icon"`
	TempMin       *float64 `json:"temp_min"`
	TempMax       *float64 `json:"temp_max"`
	DefaultTypeID *int64   `json:"default_type_id"`
	TypeIDs       *[]int64 `json:"type_ids"`
}

// StorageGroupProduct is a catalog product with its storage group (nil — not set). ThermalMode is the 1C
// flag of the product; Active marks the active assortment (stock above zero in at least one store).
type StorageGroupProduct struct {
	ID             uuid.UUID `json:"id"`
	Code           string    `json:"code"`
	Name           string    `json:"name"`
	ThermalMode    bool      `json:"thermal_mode"`
	Active         bool      `json:"active"`
	StorageGroupID *int64    `json:"storage_group_id"`
}

// StorageGroupAssignInput sets the storage group of products; a nil group clears it.
type StorageGroupAssignInput struct {
	Products       []uuid.UUID `json:"products"`
	StorageGroupID *int64      `json:"storage_group_id"`
}
