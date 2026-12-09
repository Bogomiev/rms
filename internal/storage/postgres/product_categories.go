package postgres

import (
	"context"
	"database/sql"
	"encoding/json"

	"rms/internal/domain/models"
)

// ProductCategories lists the own product hierarchy by the category, the group, the subgroup and the code, with
// the time and the file of its load.
func (s *Storage) ProductCategories(ctx context.Context) (models.ProductCategories, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT code,category,grp,subgroup,loaded_at,file FROM product_categories
 ORDER BY category,grp,subgroup,code`)
	if err != nil {
		return models.ProductCategories{}, err
	}
	defer rows.Close()
	out := models.ProductCategories{Items: []models.ProductCategory{}}
	for rows.Next() {
		var v models.ProductCategory
		var loaded sql.NullTime
		if err := rows.Scan(&v.Code, &v.Category, &v.Group, &v.Subgroup, &loaded, &out.File); err != nil {
			return models.ProductCategories{}, err
		}
		if loaded.Valid && (out.LoadedAt == nil || loaded.Time.After(*out.LoadedAt)) {
			t := loaded.Time
			out.LoadedAt = &t
		}
		out.Items = append(out.Items, v)
	}
	return out, rows.Err()
}

// ReplaceProductCategories puts a new hierarchy instead of the old one (in one transaction).
func (s *Storage) ReplaceProductCategories(ctx context.Context, in models.ProductCategoriesInput) error {
	data, err := json.Marshal(in.Items)
	if err != nil {
		return err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, `DELETE FROM product_categories`); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO product_categories(code,category,grp,subgroup,loaded_at,file)
 SELECT c.code,c.category,COALESCE(c."group",''),COALESCE(c.subgroup,''),now(),$2
 FROM jsonb_to_recordset($1::jsonb) AS c(code text,category text,"group" text,subgroup text)`, string(data), in.File); err != nil {
		return err
	}
	return tx.Commit()
}
