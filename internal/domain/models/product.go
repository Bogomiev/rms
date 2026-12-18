package models

import (
	"strings"
	"time"
	"unicode"

	"github.com/google/uuid"
)

// nameMark is a mark 1C puts before the names of some products and groups: «$» (out of the assortment) or «*».
func nameMark(r rune) bool { return r == '$' || r == '*' || unicode.IsSpace(r) }

// ProductName drops the marks «$» and «*» 1C puts before the names of some products and groups, in any mix (with
// the spaces around them): «$$$*Квас», «***Брокколи» — «Квас», «Брокколи». The marks inside a name stay.
func ProductName(name string) string {
	trimmed := strings.TrimLeftFunc(name, unicode.IsSpace)
	if !strings.HasPrefix(trimmed, "$") && !strings.HasPrefix(trimmed, "*") {
		return name
	}
	return strings.TrimLeftFunc(trimmed, nameMark)
}

// ProductArchived tells by the name 1C sends whether the product is out of the assortment: the name starts with $$$
// (after the marks «*», if any) or has $$$$ in it (Product.Archived; the name kept is without the marks).
func ProductArchived(name string) bool {
	lead := strings.TrimLeftFunc(name, func(r rune) bool { return r == '*' || unicode.IsSpace(r) })
	return strings.HasPrefix(lead, "$$$") || strings.Contains(name, "$$$$")
}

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
