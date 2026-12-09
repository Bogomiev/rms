package models

import (
	"time"

	"github.com/google/uuid"
)

type BarcodeInfo struct {
	Barcode string  `json:"barcode" db:"barcode"`
	Unit    string  `json:"unit" db:"unit"`
	Ratio   float64 `json:"ratio" db:"ratio"`
	IsBase  bool    `json:"isBase" db:"is_base"`
}
type ProductImage struct {
	URL  string `json:"url"`
	Hash string `json:"hash"`
}

type Product struct {
	ID            uuid.UUID      `json:"id" db:"id"`
	ParentID      uuid.UUID      `json:"parent_id" db:"parent_id"`
	Marked        bool           `json:"marked" db:"marked"`
	CreatedAt     time.Time      `json:"-" db:"created_at"`
	UpdatedAt     time.Time      `json:"-" db:"updated_at"`
	Code          string         `json:"code" db:"code"`
	Name          string         `json:"name" db:"name"`
	MarkingType   string         `json:"markingType" db:"marking_type"`
	IsWeight      bool           `json:"isWeight" db:"is_weight"`
	IsThermalMode bool           `json:"isThermalMode" db:"is_thermal_mode"`
	Barcodes      []BarcodeInfo  `json:"barcodes" db:"-"`
	Images        []ProductImage `json:"images" db:"images"`
	// Inactive: the product lies in the group «НЕИСПОЛЬЗУЕМЫЕ» of the hierarchy of 1C; Archived: its name starts with $$$
	// or has $$$$ in it. RMS sets both, 1C does not send them.
	Inactive bool `json:"inactive" db:"inactive"`
	Archived bool `json:"archived" db:"archived"`
}
