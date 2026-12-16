package postgres

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/google/uuid"
	"github.com/lib/pq"
	"rms/internal/domain/models"
	"rms/internal/storage"
	"strings"
	"unicode/utf8"
)

const productColumns = "id,code,name,parent_id,marked,marking_type,is_weight,is_thermal_mode,created_at,updated_at,images,inactive,archived"

// Aggregate child rows in the same statement to read a consistent product snapshot.
const productReadColumns = productColumns + `,COALESCE((SELECT jsonb_agg(
 jsonb_build_object('barcode',b.barcode,'unit',b.unit,'ratio',b.ratio,'isBase',b.is_base)
 ORDER BY b.position) FROM product_barcodes b WHERE b.product_id=products.id),'[]'::jsonb)`

// escapeLike makes user text match literally inside a LIKE pattern.
func escapeLike(value string) string {
	return strings.NewReplacer(`\`, `\\`, "%", `\%`, "_", `\_`).Replace(value)
}

func scanProduct(row interface{ Scan(...any) error }) (*models.Product, error) {
	var v models.Product
	var barcodes, images []byte
	if err := row.Scan(&v.ID, &v.Code, &v.Name, &v.ParentID, &v.Marked, &v.MarkingType, &v.IsWeight, &v.IsThermalMode, &v.CreatedAt, &v.UpdatedAt, &images, &v.Inactive, &v.Archived, &barcodes); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, storage.ErrNotFound
		}
		return nil, err
	}
	if err := json.Unmarshal(images, &v.Images); err != nil {
		return nil, err
	}
	if v.Images == nil {
		v.Images = []models.ProductImage{}
	}
	if err := json.Unmarshal(barcodes, &v.Barcodes); err != nil {
		return nil, err
	}
	if v.Barcodes == nil {
		v.Barcodes = []models.BarcodeInfo{}
	}
	return &v, nil
}
func (s *Storage) AddProduct(ctx context.Context, v *models.Product) (*models.Product, error) {
	return s.writeProduct(ctx, v, false)
}
func (s *Storage) UpdateProduct(ctx context.Context, v *models.Product) (*models.Product, error) {
	return s.writeProduct(ctx, v, true)
}

func (s *Storage) writeProduct(ctx context.Context, v *models.Product, update bool) (*models.Product, error) {
	if v == nil {
		return nil, fmt.Errorf("product is required")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	images, err := productImages(v.Images)
	if err != nil {
		return nil, err
	}
	query := `INSERT INTO products (id,code,name,parent_id,marked,marking_type,is_weight,is_thermal_mode,images,archived) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)`
	if update {
		query = `UPDATE products SET code=$2,name=$3,parent_id=$4,marked=$5,marking_type=$6,is_weight=$7,is_thermal_mode=$8,images=$9,archived=$10,updated_at=NOW() WHERE id=$1`
	}
	archived := models.ProductArchived(v.Name)
	v.Name = models.ProductName(v.Name)
	result, err := tx.ExecContext(ctx, query, v.ID, v.Code, v.Name, v.ParentID, v.Marked, v.MarkingType, v.IsWeight, v.IsThermalMode, images, archived)
	if err != nil {
		return nil, err
	}
	n, err := result.RowsAffected()
	if err != nil {
		return nil, err
	}
	if n == 0 {
		return nil, storage.ErrNotFound
	}
	if err = replaceProductBarcodes(ctx, tx, []models.Product{*v}); err != nil {
		return nil, err
	}
	if err = markInactiveProducts(ctx, tx); err != nil {
		return nil, err
	}
	saved, err := scanProduct(tx.QueryRowContext(ctx, "SELECT "+productReadColumns+" FROM products WHERE id=$1", v.ID))
	if err != nil {
		return nil, err
	}
	if err = tx.Commit(); err != nil {
		return nil, err
	}
	return saved, nil
}

func (s *Storage) Products(ctx context.Context) ([]models.Product, error) {
	return s.SearchProducts(ctx, models.ProductFilter{}, 0)
}
func (s *Storage) SearchProducts(ctx context.Context, f models.ProductFilter, limit int) ([]models.Product, error) {
	query := "SELECT " + productReadColumns + " FROM products"
	args := []any{}
	switch {
	case f.ID != nil:
		query += " WHERE id=$1"
		args = append(args, *f.ID)
	case f.Query != "":
		// The UNION lets each field use its own index, then deduplicates product IDs.
		query += ` WHERE id IN (
    SELECT id FROM products WHERE code ILIKE $3
    UNION SELECT id FROM products WHERE to_tsvector('simple', code || ' ' || name) @@ plainto_tsquery('simple', $1)
    UNION SELECT product_id FROM product_barcodes WHERE barcode=ANY($2::text[])
    UNION SELECT product_id FROM product_barcodes WHERE to_tsvector('simple', barcode) @@ plainto_tsquery('simple', $1)
`
		args = append(args, f.Query, pq.Array(append([]string{f.Query}, f.Barcodes...)), "%"+escapeLike(f.Query)+"%")
		if utf8.RuneCountInString(f.Query) >= 3 {
			query += " UNION SELECT id FROM products WHERE name ILIKE $3"
		}
		query += ")"
	case f.Code != "":
		query += " WHERE code ILIKE $1"
		args = append(args, "%"+escapeLike(f.Code)+"%")
	case f.Name != "":
		query += " WHERE name ILIKE $1"
		args = append(args, "%"+escapeLike(f.Name)+"%")
	}
	query += " ORDER BY id"
	if limit > 0 {
		args = append(args, limit)
		query += fmt.Sprintf(" LIMIT $%d", len(args))
	}
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []models.Product{}
	for rows.Next() {
		v, err := scanProduct(rows)
		if err != nil {
			return nil, err
		}
		result = append(result, *v)
	}
	return result, rows.Err()
}
func (s *Storage) GetProduct(ctx context.Context, id uuid.UUID) (*models.Product, error) {
	return scanProduct(s.db.QueryRowContext(ctx, "SELECT "+productReadColumns+" FROM products WHERE id=$1", id))
}
func (s *Storage) DeleteProduct(ctx context.Context, id uuid.UUID) error {
	result, err := s.db.ExecContext(ctx, "DELETE FROM products WHERE id=$1", id)
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return storage.ErrNotFound
	}
	return nil
}

// UpsertProducts writes the entire batch and its barcodes in one transaction.
func (s *Storage) UpsertProducts(ctx context.Context, products []models.Product) error {
	if len(products) == 0 {
		return nil
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := upsertProductBatches(ctx, tx, products); err != nil {
		return err
	}
	if err := markInactiveProducts(ctx, tx); err != nil {
		return err
	}
	return tx.Commit()
}

// The group of the product hierarchy of 1C whose goods (at any depth) are not active: «004.НЕИСПОЛЬЗУЕМЫЕ».
const inactiveHierarchyCode = "00-00000068"

// markInactiveProducts sets the flag «Не активный» by the hierarchy: after the goods or the hierarchy changed.
func markInactiveProducts(ctx context.Context, tx *sql.Tx) error {
	_, err := tx.ExecContext(ctx, `WITH RECURSIVE unused(id) AS (
  SELECT id FROM product_hierarchy WHERE code = $1
  UNION SELECT h.id FROM product_hierarchy h JOIN unused u ON h.parent_id = u.id
 ), flags AS (SELECT p.id, COALESCE(p.parent_id IN (SELECT id FROM unused), false) AS inactive FROM products p)
 UPDATE products p SET inactive = f.inactive FROM flags f WHERE f.id = p.id AND p.inactive <> f.inactive`, inactiveHierarchyCode)
	return err
}

func upsertProductBatches(ctx context.Context, tx *sql.Tx, products []models.Product) error {
	const batchSize = 250
	for start := 0; start < len(products); start += batchSize {
		if err := upsertProductBatch(ctx, tx, products[start:min(start+batchSize, len(products))]); err != nil {
			return fmt.Errorf("save products at index %d: %w", start, err)
		}
	}
	return nil
}

func upsertProductBatch(ctx context.Context, tx *sql.Tx, products []models.Product) error {
	values := make([]string, 0, len(products))
	args := make([]any, 0, len(products)*10)
	for _, v := range products {
		images, err := productImages(v.Images)
		if err != nil {
			return err
		}
		n := len(args)
		values = append(values, fmt.Sprintf("($%d,$%d,$%d,$%d,$%d,$%d,$%d,$%d,$%d,$%d)", n+1, n+2, n+3, n+4, n+5, n+6, n+7, n+8, n+9, n+10))
		args = append(args, v.ID, v.Code, models.ProductName(v.Name), v.ParentID, v.Marked, v.MarkingType, v.IsWeight, v.IsThermalMode, images, models.ProductArchived(v.Name))
	}
	_, err := tx.ExecContext(ctx, `INSERT INTO products
 (id,code,name,parent_id,marked,marking_type,is_weight,is_thermal_mode,images,archived)
 VALUES `+strings.Join(values, ",")+`
 ON CONFLICT (id) DO UPDATE SET
 code=EXCLUDED.code,name=EXCLUDED.name,parent_id=EXCLUDED.parent_id,marked=EXCLUDED.marked,marking_type=EXCLUDED.marking_type,
 is_weight=EXCLUDED.is_weight,is_thermal_mode=EXCLUDED.is_thermal_mode,images=EXCLUDED.images,
 archived=EXCLUDED.archived,updated_at=NOW()`, args...)
	if err != nil {
		return err
	}
	return replaceProductBarcodes(ctx, tx, products)
}

// Parent rows are locked by the preceding INSERT/UPDATE for the transaction duration.
func replaceProductBarcodes(ctx context.Context, tx *sql.Tx, products []models.Product) error {
	ids := make([]string, len(products))
	for i, v := range products {
		ids[i] = v.ID.String()
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM product_barcodes WHERE product_id = ANY($1::uuid[])", pq.Array(ids)); err != nil {
		return err
	}
	values := []string{}
	args := []any{}
	flush := func() error {
		if len(values) == 0 {
			return nil
		}
		_, err := tx.ExecContext(ctx, `INSERT INTO product_barcodes (product_id,position,barcode,unit,ratio,is_base) VALUES `+strings.Join(values, ","), args...)
		values = nil
		args = nil
		return err
	}
	for _, v := range products {
		for position, b := range v.Barcodes {
			n := len(args)
			values = append(values, fmt.Sprintf("($%d,$%d,$%d,$%d,$%d,$%d)", n+1, n+2, n+3, n+4, n+5, n+6))
			args = append(args, v.ID, position, b.Barcode, b.Unit, b.Ratio, b.IsBase)
			if len(values) == 1000 {
				if err := flush(); err != nil {
					return err
				}
			}
		}
	}
	return flush()
}

func productImages(images []models.ProductImage) (string, error) {
	if images == nil {
		images = []models.ProductImage{}
	}
	b, err := json.Marshal(images)
	return string(b), err
}
