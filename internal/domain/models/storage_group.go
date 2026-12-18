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

// StorageGroupProduct is a catalog product with its storage group (nil — none): its own one (Own — set by hand, a
// group or none) or else the group of the product hierarchy (HierarchyGroupID — the nearest node above the product
// with a group; nil — none). HierarchyID is the node of the own product hierarchy, loaded in the administration (nil — not in it).
// ThermalMode is the 1C flag of the product; Active marks the active assortment (stock above zero in at least one
// store).
type StorageGroupProduct struct {
	ID               uuid.UUID  `json:"id"`
	Code             string     `json:"code"`
	Name             string     `json:"name"`
	ThermalMode      bool       `json:"thermal_mode"`
	Active           bool       `json:"active"`
	StorageGroupID   *int64     `json:"storage_group_id"`
	Own              bool       `json:"own"`
	HierarchyGroupID *int64     `json:"hierarchy_group_id"`
	HierarchyID      *uuid.UUID `json:"hierarchy_id"`
}

// StorageGroupAssignInput sets the storage group of products by hand; a nil group gives them the group of the
// hierarchy, None — no group whatever the hierarchy gives.
type StorageGroupAssignInput struct {
	Products       []uuid.UUID `json:"products"`
	StorageGroupID *int64      `json:"storage_group_id"`
	None           bool        `json:"none"`
}

// StorageHierarchyNode is a node of the own product hierarchy, loaded in the administration (in the order of the tree,
// depth first), with the storage group it gives its products (StorageGroupID; nil — the group of the node above).
// ParentID is nil for a root (a category); Level — 0 for a category, 1 for a product group, 2 for a subgroup (even right
// under its category); Code and Marked stay empty (the own hierarchy has neither).
type StorageHierarchyNode struct {
	ID             uuid.UUID  `json:"id"`
	ParentID       *uuid.UUID `json:"parent_id"`
	Code           string     `json:"code"`
	Name           string     `json:"name"`
	Level          int        `json:"level"`
	Marked         bool       `json:"marked"`
	StorageGroupID *int64     `json:"storage_group_id"`
}

// StorageHierarchyAssignInput sets the storage group of nodes of the hierarchy; a nil group — the group of the node
// above.
type StorageHierarchyAssignInput struct {
	Nodes          []uuid.UUID `json:"nodes"`
	StorageGroupID *int64      `json:"storage_group_id"`
}
