package postgres

import (
	"context"
	"database/sql"

	"rms/internal/storage"

	"github.com/google/uuid"
	"github.com/lib/pq"
	"rms/internal/domain/models"
)

// activeProducts lists the products of the active assortment: stock above zero in at least one store.
const activeProducts = `SELECT DISTINCT product_id FROM stocks WHERE stock>0`

// categoryNode is the id of a node of the own product hierarchy (product_categories, loaded in the administration):
// the node of a category, a product group or a subgroup is the row (category, grp, subgroup) with the deeper levels
// empty, and its id is made of these names (the hierarchy has no ids of its own).
func categoryNode(t string) string {
	return "md5(" + t + ".category||chr(31)||" + t + ".grp||chr(31)||" + t + ".subgroup)::uuid"
}

// categoryParent is the id of the node above (NULL for a category): a subgroup hangs under its product group, or right
// under its category when it has none; categoryName — the name of the node itself; categoryLevel — 0 for a category,
// 1 for a product group, 2 for a subgroup.
func categoryParent(t string) string {
	return "CASE WHEN " + t + ".subgroup<>'' AND " + t + ".grp<>'' THEN md5(" + t + ".category||chr(31)||" + t + ".grp||chr(31))::uuid WHEN " +
		t + ".subgroup<>'' OR " + t + ".grp<>'' THEN md5(" + t + ".category||chr(31)||chr(31))::uuid END"
}
func categoryName(t string) string {
	return "CASE WHEN " + t + ".subgroup<>'' THEN " + t + ".subgroup WHEN " + t + ".grp<>'' THEN " + t + ".grp ELSE " + t + ".category END"
}
func categoryLevel(t string) string {
	return "CASE WHEN " + t + ".subgroup<>'' THEN 2 WHEN " + t + ".grp<>'' THEN 1 ELSE 0 END"
}

// categoryNodes lists every node of the own product hierarchy once: the categories, their product groups and the
// subgroups (a subgroup without a product group hangs right under its category).
const categoryNodes = `SELECT category,''::text grp,''::text subgroup FROM product_categories
 UNION SELECT category,grp,'' FROM product_categories WHERE grp<>''
 UNION SELECT category,grp,subgroup FROM product_categories WHERE subgroup<>''`

// productGroups gives the storage group of every product (pg): its own one, set by hand (own; NULL — none), or else
// the group of the own product hierarchy (hierarchy_group_id) — of its subgroup, else of its product group, else of
// its category (the product is found in the hierarchy by its code; hierarchy_id — its node, the deepest one it has).
// RECURSIVE: the queries after it may add recursive CTEs of their own (shelf_life.go).
var productGroups = `WITH RECURSIVE pc AS (
 SELECT c.code,` + categoryNode("c") + ` node,COALESCE(s.storage_group_id,g.storage_group_id,k.storage_group_id) storage_group_id
 FROM product_categories c
 LEFT JOIN category_storage_groups k ON k.category=c.category AND k.grp='' AND k.subgroup=''
 LEFT JOIN category_storage_groups g ON c.grp<>'' AND g.category=c.category AND g.grp=c.grp AND g.subgroup=''
 LEFT JOIN category_storage_groups s ON c.subgroup<>'' AND s.category=c.category AND s.grp=c.grp AND s.subgroup=c.subgroup),
 pg AS (SELECT p.id product_id,CASE WHEN s.product_id IS NULL THEN pc.storage_group_id ELSE s.storage_group_id END storage_group_id,
  s.product_id IS NOT NULL own,pc.storage_group_id hierarchy_group_id,pc.node hierarchy_id
  FROM products p LEFT JOIN product_storage_groups s ON s.product_id=p.id LEFT JOIN pc ON pc.code=p.code)
`

func (s *Storage) StorageGroups(ctx context.Context) ([]models.StorageGroup, error) {
	// The products of a group: those it is the storage group of, by hand or by the hierarchy.
	rows, err := s.db.QueryContext(ctx, productGroups+`SELECT g.id,g.name,g.note,g.icon,g.temp_min::float8,g.temp_max::float8,g.default_type_id,count(p.product_id),count(a.product_id),
 (SELECT COALESCE(array_agg(l.type_id ORDER BY l.type_id),'{}') FROM equipment_type_groups l WHERE l.group_id=g.id)
 FROM storage_groups g LEFT JOIN pg p ON p.storage_group_id=g.id
 LEFT JOIN (`+activeProducts+`) a ON a.product_id=p.product_id
 GROUP BY g.id ORDER BY g.id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []models.StorageGroup{}
	for rows.Next() {
		var v models.StorageGroup
		var types pq.Int64Array
		if err = rows.Scan(&v.ID, &v.Name, &v.Note, &v.Icon, &v.TempMin, &v.TempMax, &v.DefaultTypeID, &v.Products, &v.Active, &types); err != nil {
			return nil, err
		}
		v.TypeIDs = []int64(types)
		out = append(out, v)
	}
	return out, rows.Err()
}
// tradeTypes checks that the types given to a group (its allowed types and its default) are trade equipment: an
// unknown type or a type of another kind is invalid. The temperature mode of a type does not matter: the page marks
// a type that does not suit the conditions of the group.
func tradeTypes(ctx context.Context, tx *sql.Tx, in models.StorageGroupInput) error {
	ids := []int64{}
	if in.TypeIDs != nil {
		ids = append(ids, *in.TypeIDs...)
	}
	if in.DefaultTypeID != nil {
		ids = append(ids, *in.DefaultTypeID)
	}
	var bad bool
	err := tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM unnest($1::smallint[]) v(id) LEFT JOIN equipment_types t ON t.id=v.id WHERE t.id IS NULL OR t.kind<>'trade')", pq.Array(ids)).Scan(&bad)
	if err == nil && bad {
		err = storage.ErrInvalid
	}
	return err
}

// setGroupTypes keeps the allowed types of a group: the given ones (nil — as they are) and the default type.
func setGroupTypes(ctx context.Context, tx *sql.Tx, id int64, in models.StorageGroupInput) error {
	if in.TypeIDs != nil {
		if _, err := tx.ExecContext(ctx, "DELETE FROM equipment_type_groups WHERE group_id=$1 AND NOT type_id=ANY($2::smallint[])", id, pq.Array(*in.TypeIDs)); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "INSERT INTO equipment_type_groups(group_id,type_id) SELECT $1,unnest($2::smallint[]) ON CONFLICT DO NOTHING", id, pq.Array(*in.TypeIDs)); err != nil {
			return personnelError(err)
		}
	}
	if in.DefaultTypeID != nil {
		if _, err := tx.ExecContext(ctx, "INSERT INTO equipment_type_groups(group_id,type_id) VALUES($1,$2) ON CONFLICT DO NOTHING", id, *in.DefaultTypeID); err != nil {
			return personnelError(err)
		}
	}
	return nil
}

// AddStorageGroup adds a group with its allowed equipment types (trade equipment only).
func (s *Storage) AddStorageGroup(ctx context.Context, in models.StorageGroupInput) (int64, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	if err = tradeTypes(ctx, tx, in); err != nil {
		return 0, err
	}
	var id int64
	if err = tx.QueryRowContext(ctx, "INSERT INTO storage_groups(name,note,icon,temp_min,temp_max,default_type_id) VALUES($1,$2,$3,$4,$5,$6) RETURNING id",
		in.Name, in.Note, in.Icon, in.TempMin, in.TempMax, in.DefaultTypeID).Scan(&id); err != nil {
		return 0, personnelError(err)
	}
	if err = setGroupTypes(ctx, tx, id, in); err != nil {
		return 0, err
	}
	return id, tx.Commit()
}

// SaveStorageGroup saves a group and its allowed equipment types (trade equipment only).
func (s *Storage) SaveStorageGroup(ctx context.Context, id int64, in models.StorageGroupInput) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err = tradeTypes(ctx, tx, in); err != nil {
		return err
	}
	if err = affected(tx.ExecContext(ctx, "UPDATE storage_groups SET name=$2,note=$3,icon=$4,temp_min=$5,temp_max=$6,default_type_id=$7 WHERE id=$1",
		id, in.Name, in.Note, in.Icon, in.TempMin, in.TempMax, in.DefaultTypeID)); err != nil {
		return err
	}
	if err = setGroupTypes(ctx, tx, id, in); err != nil {
		return err
	}
	return tx.Commit()
}

// DeleteStorageGroup leaves the products of the group without a group.
func (s *Storage) DeleteStorageGroup(ctx context.Context, id int64) error {
	return affected(s.db.ExecContext(ctx, "DELETE FROM storage_groups WHERE id=$1", id))
}

// StorageGroupProducts lists all catalog products with their storage groups (own or by the hierarchy), by name.
func (s *Storage) StorageGroupProducts(ctx context.Context) ([]models.StorageGroupProduct, error) {
	rows, err := s.db.QueryContext(ctx, productGroups+`SELECT p.id,p.code,p.name,p.is_thermal_mode,a.product_id IS NOT NULL,g.storage_group_id,
 g.own,g.hierarchy_group_id,g.hierarchy_id
 FROM products p JOIN pg g ON g.product_id=p.id
 LEFT JOIN (`+activeProducts+`) a ON a.product_id=p.id
 ORDER BY p.name,p.code,p.id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []models.StorageGroupProduct{}
	for rows.Next() {
		var v models.StorageGroupProduct
		var group, hierarchyGroup sql.NullInt64
		var node uuid.NullUUID
		if err = rows.Scan(&v.ID, &v.Code, &v.Name, &v.ThermalMode, &v.Active, &group, &v.Own, &hierarchyGroup, &node); err != nil {
			return nil, err
		}
		if group.Valid {
			v.StorageGroupID = &group.Int64
		}
		if hierarchyGroup.Valid {
			v.HierarchyGroupID = &hierarchyGroup.Int64
		}
		if node.Valid {
			v.HierarchyID = &node.UUID
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// SetProductsStorageGroup sets the storage group of the products by hand in one statement (all or nothing): a group,
// or none (no group whatever the hierarchy gives); a nil group without none gives them the group of the hierarchy.
// An unknown product or group is a conflict.
func (s *Storage) SetProductsStorageGroup(ctx context.Context, products []uuid.UUID, group *int64, none bool) error {
	ids := make([]string, len(products))
	for i, id := range products {
		ids[i] = id.String()
	}
	if group == nil && !none {
		_, err := s.db.ExecContext(ctx, "DELETE FROM product_storage_groups WHERE product_id=ANY($1::uuid[])", pq.Array(ids))
		return personnelError(err)
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO product_storage_groups(product_id,storage_group_id)
 SELECT DISTINCT unnest($1::uuid[]),$2::smallint
 ON CONFLICT (product_id) DO UPDATE SET storage_group_id=EXCLUDED.storage_group_id
 WHERE product_storage_groups.storage_group_id IS DISTINCT FROM EXCLUDED.storage_group_id`, pq.Array(ids), group)
	return personnelError(err)
}

// StorageHierarchy lists the own product hierarchy (loaded in the administration) in the order of the tree (depth
// first, by name) with the storage group of every node.
func (s *Storage) StorageHierarchy(ctx context.Context) ([]models.StorageHierarchyNode, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+categoryNode("n")+`,`+categoryParent("n")+`,`+categoryName("n")+`,`+categoryLevel("n")+`,d.storage_group_id
 FROM (`+categoryNodes+`) n LEFT JOIN category_storage_groups d ON d.category=n.category AND d.grp=n.grp AND d.subgroup=n.subgroup
 ORDER BY n.category,n.grp,n.subgroup`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []models.StorageHierarchyNode{}
	for rows.Next() {
		var v models.StorageHierarchyNode
		var parent uuid.NullUUID
		var group sql.NullInt64
		if err = rows.Scan(&v.ID, &parent, &v.Name, &v.Level, &group); err != nil {
			return nil, err
		}
		if parent.Valid {
			v.ParentID = &parent.UUID
		}
		if group.Valid {
			v.StorageGroupID = &group.Int64
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// SetHierarchyStorageGroup sets the storage group of the nodes of the own hierarchy in one statement (all or
// nothing); a nil group gives them the group of the node above. An unknown node or group is a conflict.
func (s *Storage) SetHierarchyStorageGroup(ctx context.Context, nodes []uuid.UUID, group *int64) error {
	ids := make([]string, len(nodes))
	for i, id := range nodes {
		ids[i] = id.String()
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	// Every id must be a node of the hierarchy as it is loaded now; the names of the nodes go to the table.
	rows, err := tx.QueryContext(ctx, `SELECT n.category,n.grp,n.subgroup FROM (`+categoryNodes+`) n
 WHERE `+categoryNode("n")+`=ANY($1::uuid[])`, pq.Array(ids))
	if err != nil {
		return err
	}
	var cats, grps, subs []string
	for rows.Next() {
		var c, g, sg string
		if err = rows.Scan(&c, &g, &sg); err != nil {
			rows.Close()
			return err
		}
		cats, grps, subs = append(cats, c), append(grps, g), append(subs, sg)
	}
	rows.Close()
	if err = rows.Err(); err != nil {
		return err
	}
	if len(cats) != len(uniqueIDs(nodes)) {
		return storage.ErrConflict
	}
	if group == nil {
		_, err = tx.ExecContext(ctx, `DELETE FROM category_storage_groups d USING unnest($1::text[],$2::text[],$3::text[]) n(c,g,s)
 WHERE d.category=n.c AND d.grp=n.g AND d.subgroup=n.s`, pq.Array(cats), pq.Array(grps), pq.Array(subs))
	} else {
		_, err = tx.ExecContext(ctx, `INSERT INTO category_storage_groups(category,grp,subgroup,storage_group_id)
 SELECT n.c,n.g,n.s,$4::smallint FROM unnest($1::text[],$2::text[],$3::text[]) n(c,g,s)
 ON CONFLICT (category,grp,subgroup) DO UPDATE SET storage_group_id=EXCLUDED.storage_group_id
 WHERE category_storage_groups.storage_group_id<>EXCLUDED.storage_group_id`, pq.Array(cats), pq.Array(grps), pq.Array(subs), *group)
	}
	if err != nil {
		return personnelError(err)
	}
	return tx.Commit()
}

// uniqueIDs counts every id once.
func uniqueIDs(ids []uuid.UUID) map[uuid.UUID]struct{} {
	out := make(map[uuid.UUID]struct{}, len(ids))
	for _, id := range ids {
		out[id] = struct{}{}
	}
	return out
}
