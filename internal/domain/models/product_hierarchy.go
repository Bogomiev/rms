package models

import "github.com/google/uuid"

type ProductHierarchy struct {
	ID       uuid.UUID `json:"id"`
	Code     string    `json:"code"`
	Name     string    `json:"name"`
	ParentID uuid.UUID `json:"parent_id"`
	Level    int       `json:"level"`
	Marked   bool      `json:"marked"`
}

type Goods struct {
	Items     []Product
	Hierarchy []ProductHierarchy
}
