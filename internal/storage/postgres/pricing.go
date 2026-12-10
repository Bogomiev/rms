package postgres

import (
	"context"

	"github.com/google/uuid"
	"github.com/lib/pq"
	"rms/internal/domain/models"
	"rms/internal/storage"
)

const nilUUID = "00000000-0000-0000-0000-000000000000"

// PriceModels lists the pricing models: the price types the open stores sell by and the ones named by the office, the
// most used first. The promotional price type of a model is the one of its flagship store, else the one most of its
// open stores have.
func (s *Storage) PriceModels(ctx context.Context) ([]models.PriceModel, error) {
	rows, err := s.db.QueryContext(ctx, `WITH used AS (
 SELECT s.price_type,count(*) FILTER (WHERE NOT `+closedStore("s")+` AND s.status<>'arch') stores,
  mode() WITHIN GROUP (ORDER BY s.price_type_promo) FILTER (WHERE NOT `+closedStore("s")+` AND s.status<>'arch' AND s.price_type_promo<>'`+nilUUID+`') promo
 FROM stores s WHERE s.price_type<>'`+nilUUID+`' GROUP BY s.price_type)
 SELECT COALESCE(u.price_type,m.price_type)::text,COALESCE(m.name,''),COALESCE(m.flagship_store_id::text,''),
  COALESCE((SELECT f.price_type_promo::text FROM stores f WHERE f.id=m.flagship_store_id AND f.price_type_promo<>'`+nilUUID+`'),u.promo::text,''),
  COALESCE(u.stores,0)
 FROM used u FULL JOIN price_models m ON m.price_type=u.price_type
 WHERE COALESCE(u.stores,0)>0 OR m.price_type IS NOT NULL
 ORDER BY COALESCE(u.stores,0) DESC,COALESCE(m.name,''),1`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []models.PriceModel{}
	for rows.Next() {
		var v models.PriceModel
		if err := rows.Scan(&v.PriceType, &v.Name, &v.Flagship, &v.PromoType, &v.Stores); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// SavePriceModel names a model and marks its flagship store (nil — none). A price type no store sells by is not
// found; a flagship store of another price type is invalid.
func (s *Storage) SavePriceModel(ctx context.Context, priceType uuid.UUID, name string, flagship *uuid.UUID) error {
	var known bool
	if err := s.db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM stores WHERE price_type=$1)`, priceType).Scan(&known); err != nil {
		return err
	}
	if !known {
		return storage.ErrNotFound
	}
	res, err := s.db.ExecContext(ctx, `INSERT INTO price_models(price_type,name,flagship_store_id)
 SELECT $1,$2,$3 WHERE $3::uuid IS NULL OR EXISTS(SELECT 1 FROM stores WHERE id=$3 AND price_type=$1)
 ON CONFLICT (price_type) DO UPDATE SET name=EXCLUDED.name,flagship_store_id=EXCLUDED.flagship_store_id`, priceType, name, flagship)
	if err != nil {
		return personnelError(err)
	}
	if n, err := res.RowsAffected(); err != nil || n == 0 {
		if err == nil {
			err = storage.ErrInvalid
		}
		return err
	}
	return nil
}

// PricingStores lists the stores with their price types (empty — none), by code.
func (s *Storage) PricingStores(ctx context.Context) ([]models.PricingStore, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT s.id::text,s.code,s.name,COALESCE(s.address,''),COALESCE(s.status,''),`+closedStore("s")+`,
 COALESCE(s.format,''),COALESCE(r.name,''),COALESCE(NULLIF(s.price_type::text,'`+nilUUID+`'),''),COALESCE(NULLIF(s.price_type_promo::text,'`+nilUUID+`'),'')
 FROM stores s LEFT JOIN regions r ON r.id=s.region_id ORDER BY s.code,s.id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []models.PricingStore{}
	for rows.Next() {
		var v models.PricingStore
		if err := rows.Scan(&v.ID, &v.Code, &v.Name, &v.Address, &v.Status, &v.Closed, &v.Format, &v.Region, &v.PriceType, &v.PromoType); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// modelTypes spreads the models into the arrays of their regular and promotional price types (no promotional one —
// the nil id, it has no prices).
func modelTypes(list []models.PriceModel) (regular, promo []string) {
	for _, m := range list {
		p := m.PromoType
		if p == "" {
			p = nilUUID
		}
		regular, promo = append(regular, m.PriceType), append(promo, p)
	}
	return regular, promo
}

// PricedProducts lists the products with a regular price in some model now (the time of the stores tz), by name: the
// price since it changed, the one before, the next one 1C set and the promotional one of the model with its end (the
// next zero record of the promotional price type); the promotional prices by every promotional price type of the open
// stores (a store column of the prices shows the one of its store).
func (s *Storage) PricedProducts(ctx context.Context, list []models.PriceModel, tz string) ([]models.PricedProduct, error) {
	out := []models.PricedProduct{}
	if len(list) == 0 {
		return out, nil
	}
	regular, promo := modelTypes(list)
	rows, err := s.db.QueryContext(ctx, `WITH m AS (SELECT * FROM unnest($1::uuid[],$2::uuid[]) AS m(pt,promo)),
 now AS (SELECT CURRENT_TIMESTAMP AT TIME ZONE $3 t),
 cur AS (SELECT DISTINCT ON (p.price_type,p.product_id) p.price_type,p.product_id,p.price,p.period FROM prices p,now
  WHERE p.price_type=ANY($1::uuid[]) AND p.period<=now.t ORDER BY p.price_type,p.product_id,p.period DESC,p.doc_id DESC),
 fut AS (SELECT DISTINCT ON (p.price_type,p.product_id) p.price_type,p.product_id,p.price,p.period FROM prices p,now
  WHERE p.price_type=ANY($1::uuid[]) AND p.period>now.t ORDER BY p.price_type,p.product_id,p.period,p.doc_id),
 pro AS (SELECT DISTINCT ON (p.price_type,p.product_id) p.price_type,p.product_id,p.price,p.period FROM prices p,now
  WHERE p.price_type=ANY($2::uuid[]) AND p.period<=now.t ORDER BY p.price_type,p.product_id,p.period DESC,p.doc_id DESC)
 SELECT pr.id::text,pr.code,pr.name,pr.is_weight,pr.inactive,pr.archived,COALESCE(c.category,''),COALESCE(c.grp,''),COALESCE(c.subgroup,''),
  m.pt::text,cur.price::float8,COALESCE(to_char(chg.period,'YYYY-MM-DD'),''),prev.price::float8,fut.price::float8,COALESCE(to_char(fut.period,'YYYY-MM-DD'),''),
  CASE WHEN pro.price>0 THEN pro.price::float8 END,COALESCE(to_char(pend.period,'YYYY-MM-DD'),'')
 FROM m JOIN cur ON cur.price_type=m.pt
 JOIN products pr ON pr.id=cur.product_id
 LEFT JOIN product_categories c ON c.code=pr.code
 LEFT JOIN LATERAL (SELECT x.price,x.period FROM prices x WHERE x.price_type=cur.price_type AND x.product_id=cur.product_id AND x.period<cur.period
  AND x.price<>cur.price ORDER BY x.period DESC,x.doc_id DESC LIMIT 1) prev ON true
 LEFT JOIN LATERAL (SELECT min(x.period) period FROM prices x WHERE x.price_type=cur.price_type AND x.product_id=cur.product_id
  AND x.period>COALESCE(prev.period,'-infinity'::timestamp) AND x.period<=cur.period) chg ON true
 LEFT JOIN fut ON fut.price_type=m.pt AND fut.product_id=cur.product_id
 LEFT JOIN pro ON pro.price_type=m.promo AND pro.product_id=cur.product_id
 LEFT JOIN LATERAL (SELECT x.period FROM prices x WHERE x.price_type=m.promo AND x.product_id=cur.product_id AND x.price=0 AND x.period>pro.period
  ORDER BY x.period LIMIT 1) pend ON pro.price>0
 WHERE cur.price>0
 ORDER BY pr.name,pr.id`, pq.Array(regular), pq.Array(promo), tz)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	index := map[string]int{}
	for rows.Next() {
		var v models.PricedProduct
		var pt string
		var p models.ModelPrice
		if err := rows.Scan(&v.ID, &v.Code, &v.Name, &v.IsWeight, &v.Inactive, &v.Archived, &v.Category, &v.Group, &v.Subgroup,
			&pt, &p.Price, &p.ChangedAt, &p.Prev, &p.Next, &p.NextAt, &p.Promo, &p.PromoEnd); err != nil {
			return nil, err
		}
		i, ok := index[v.ID]
		if !ok {
			i, v.Prices, v.Promos = len(out), map[string]models.ModelPrice{}, map[string]models.PromoPrice{}
			index[v.ID] = i
			out = append(out, v)
		}
		out[i].Prices[pt] = p
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, s.storePromos(ctx, out, index, tz)
}

// storePromos adds to the products their promotional prices now by the promotional price types of the open stores.
func (s *Storage) storePromos(ctx context.Context, out []models.PricedProduct, index map[string]int, tz string) error {
	if len(out) == 0 {
		return nil
	}
	rows, err := s.db.QueryContext(ctx, `WITH now AS (SELECT CURRENT_TIMESTAMP AT TIME ZONE $1 t),
 t AS (SELECT DISTINCT s.price_type_promo pt FROM stores s WHERE NOT `+closedStore("s")+` AND s.status<>'arch' AND s.price_type_promo<>'`+nilUUID+`'),
 pro AS (SELECT DISTINCT ON (p.price_type,p.product_id) p.price_type,p.product_id,p.price,p.period FROM prices p,now
  WHERE p.price_type IN (SELECT pt FROM t) AND p.period<=now.t ORDER BY p.price_type,p.product_id,p.period DESC,p.doc_id DESC)
 SELECT pro.product_id::text,pro.price_type::text,pro.price::float8,COALESCE(to_char(pend.period,'YYYY-MM-DD'),'') FROM pro
 LEFT JOIN LATERAL (SELECT x.period FROM prices x WHERE x.price_type=pro.price_type AND x.product_id=pro.product_id AND x.price=0 AND x.period>pro.period
  ORDER BY x.period LIMIT 1) pend ON true
 WHERE pro.price>0`, tz)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var product, pt string
		var v models.PromoPrice
		if err := rows.Scan(&product, &pt, &v.Price, &v.End); err != nil {
			return err
		}
		if i, ok := index[product]; ok {
			out[i].Promos[pt] = v
		}
	}
	return rows.Err()
}

// PriceHistory lists the latest records (limit of each price type) of the regular and the promotional prices of a
// product by model, the newest first.
func (s *Storage) PriceHistory(ctx context.Context, list []models.PriceModel, product uuid.UUID, limit int) ([]models.PriceRecord, error) {
	out := []models.PriceRecord{}
	if len(list) == 0 {
		return out, nil
	}
	regular, promo := modelTypes(list)
	rows, err := s.db.QueryContext(ctx, `WITH m AS (SELECT * FROM unnest($1::uuid[],$2::uuid[]) AS m(pt,promo)),
 t AS (SELECT m.pt model,m.pt typ,false promo FROM m UNION ALL SELECT m.pt,m.promo,true FROM m)
 SELECT t.model::text,t.promo,to_char(p.period,'YYYY-MM-DD"T"HH24:MI:SS'),p.price::float8 FROM t
 JOIN LATERAL (SELECT x.period,x.price FROM prices x WHERE x.price_type=t.typ AND x.product_id=$3 ORDER BY x.period DESC,x.doc_id DESC LIMIT $4) p ON true
 ORDER BY 1,2,3 DESC`, pq.Array(regular), pq.Array(promo), product, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var v models.PriceRecord
		if err := rows.Scan(&v.PriceType, &v.Promo, &v.Period, &v.Price); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}
