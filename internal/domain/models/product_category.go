package models

import "time"

// ProductCategory is a product in the own product hierarchy (from a file of Excel): its code of 1C and its
// category, group and subgroup (the group and the subgroup may be empty).
type ProductCategory struct {
	Code     string `json:"code"`
	Category string `json:"category"`
	Group    string `json:"group"`
	Subgroup string `json:"subgroup"`
}

// ProductCategories is the own hierarchy with the time and the file of its load (LoadedAt nil — never loaded).
type ProductCategories struct {
	Items    []ProductCategory `json:"items"`
	LoadedAt *time.Time        `json:"loaded_at"`
	File     string            `json:"file"`
}

// ProductCategoriesInput is a new hierarchy replacing the old one: the name of the file and the products.
type ProductCategoriesInput struct {
	File  string            `json:"file"`
	Items []ProductCategory `json:"items"`
}
