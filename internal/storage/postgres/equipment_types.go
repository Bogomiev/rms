package postgres

import (
	"context"
	"database/sql"
	"strings"
	"unicode/utf8"

	"github.com/lib/pq"
	"rms/internal/domain/models"
)

const equipmentTypeColumns = "id,name,kind,class,temp_set::float8,temp_lo::float8,temp_hi::float8,alarm_lo::float8,alarm_hi::float8,alarm_delay,code,color,frames,hint,orient,dist_from::float8,dist_to::float8,CASE WHEN EXISTS(SELECT 1 FROM equipment_type_groups x WHERE x.type_id=equipment_types.id AND x.group_id=icon_group_id) THEN icon_group_id::int8 END"

func (s *Storage) EquipmentTypes(ctx context.Context) ([]models.EquipmentType, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT "+equipmentTypeColumns+" FROM equipment_types ORDER BY id")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []models.EquipmentType{}
	for rows.Next() {
		var v models.EquipmentType
		var set, lo, hi sql.NullFloat64
		var delay sql.NullInt64
		var alarmLo, alarmHi *float64
		if err = rows.Scan(&v.ID, &v.Name, &v.Kind, &v.Class, &set, &lo, &hi, &alarmLo, &alarmHi, &delay, &v.Code, &v.Color, &v.Frames, &v.Hint, &v.Orient, &v.DistFrom, &v.DistTo, &v.IconGroupID); err != nil {
			return nil, err
		}
		if set.Valid {
			v.Mode = &models.TemperatureMode{Set: set.Float64, Lo: lo.Float64, Hi: hi.Float64, AlarmLo: alarmLo, AlarmHi: alarmHi, Delay: int(delay.Int64)}
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// modeValues spreads a temperature mode into the columns temp_set…alarm_delay; no mode is all NULL.
func modeValues(m *models.TemperatureMode) []any {
	if m == nil {
		return []any{nil, nil, nil, nil, nil, nil}
	}
	return []any{m.Set, m.Lo, m.Hi, m.AlarmLo, m.AlarmHi, m.Delay}
}
// StandardModelName is the name of the standard model of a type: «Холодильный шкаф — стандартный»,
// «Витрина холодильная — стандартная» (by the ending of the first word).
func StandardModelName(typeName string) string {
	first, _, _ := strings.Cut(typeName, " ")
	last, _ := utf8.DecodeLastRuneInString(first)
	if last == 'а' || last == 'я' {
		return typeName + " — стандартная"
	}
	return typeName + " — стандартный"
}

// setTypeGroups keeps the storage groups a type is allowed for: the given ones (nil — as they are; a type that is
// not trade equipment has none). A group that loses the type loses it as its default type too. An unknown group is
// a conflict.
func setTypeGroups(ctx context.Context, tx *sql.Tx, id int64, in models.EquipmentTypeInput) error {
	groups := in.GroupIDs
	if in.Kind != "trade" {
		groups = &[]int64{}
	}
	if groups == nil {
		return nil
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM equipment_type_groups WHERE type_id=$1 AND NOT group_id=ANY($2::smallint[])", id, pq.Array(*groups)); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, "INSERT INTO equipment_type_groups(group_id,type_id) SELECT unnest($2::smallint[]),$1 ON CONFLICT DO NOTHING", id, pq.Array(*groups)); err != nil {
		return personnelError(err)
	}
	_, err := tx.ExecContext(ctx, "UPDATE storage_groups SET default_type_id=NULL WHERE default_type_id=$1 AND NOT id=ANY($2::smallint[])", id, pq.Array(*groups))
	return err
}

// dropIconGroup forgets the icon group of a type that is not allowed for it (the icon is chosen automatically).
func dropIconGroup(ctx context.Context, tx *sql.Tx, id int64) error {
	_, err := tx.ExecContext(ctx, `UPDATE equipment_types t SET icon_group_id=NULL WHERE t.id=$1 AND t.icon_group_id IS NOT NULL
 AND NOT EXISTS(SELECT 1 FROM equipment_type_groups x WHERE x.type_id=t.id AND x.group_id=t.icon_group_id)`, id)
	return err
}

// tradeByDefault: no kind is trade equipment, as every type was before the kinds.
func tradeByDefault(in *models.EquipmentTypeInput) {
	if in.Kind == "" {
		in.Kind = "trade"
	}
}

// AddEquipmentType adds a type with its standard model and its storage groups.
func (s *Storage) AddEquipmentType(ctx context.Context, in models.EquipmentTypeInput) (int64, error) {
	tradeByDefault(&in)
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	var id int64
	args := append([]any{in.Name, in.Class}, modeValues(in.Mode)...)
	args = append(args, in.Code, in.Color, in.Frames, in.Hint, in.Kind, in.IconGroupID, in.Orient, in.DistFrom, in.DistTo)
	if err = tx.QueryRowContext(ctx, `INSERT INTO equipment_types(name,class,temp_set,temp_lo,temp_hi,alarm_lo,alarm_hi,alarm_delay,code,color,frames,hint,kind,icon_group_id,orient,dist_from,dist_to)
 VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17) RETURNING id`, args...).Scan(&id); err != nil {
		return 0, personnelError(err)
	}
	if _, err = tx.ExecContext(ctx, "INSERT INTO equipment_models(type_id,name,standard) VALUES($1,$2,true)", id, StandardModelName(in.Name)); err != nil {
		return 0, personnelError(err)
	}
	if err = setTypeGroups(ctx, tx, id, in); err != nil {
		return 0, err
	}
	if err = dropIconGroup(ctx, tx, id); err != nil {
		return 0, err
	}
	return id, tx.Commit()
}

// SaveEquipmentType saves a type, its storage groups (a type that is not trade equipment has none and is no group's
// default) and renames its standard model; a type without cooling leaves its models without a passport range and an
// own mode.
func (s *Storage) SaveEquipmentType(ctx context.Context, id int64, in models.EquipmentTypeInput) error {
	tradeByDefault(&in)
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	args := append([]any{id, in.Name, in.Class}, modeValues(in.Mode)...)
	args = append(args, in.Code, in.Color, in.Frames, in.Hint, in.Kind, in.IconGroupID, in.Orient, in.DistFrom, in.DistTo)
	if err = affected(tx.ExecContext(ctx, `UPDATE equipment_types SET name=$2,class=$3,temp_set=$4,temp_lo=$5,temp_hi=$6,alarm_lo=$7,alarm_hi=$8,
 alarm_delay=$9,code=$10,color=$11,frames=$12,hint=$13,kind=$14,icon_group_id=$15,orient=$16,dist_from=$17,dist_to=$18 WHERE id=$1`, args...)); err != nil {
		return personnelError(err)
	}
	if err = setTypeGroups(ctx, tx, id, in); err != nil {
		return err
	}
	if err = dropIconGroup(ctx, tx, id); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, "UPDATE equipment_models SET name=$2 WHERE type_id=$1 AND standard AND name<>$2", id, StandardModelName(in.Name)); err != nil {
		return personnelError(err)
	}
	if in.Class == "none" {
		if _, err = tx.ExecContext(ctx, `UPDATE equipment_models SET pass_lo=NULL,pass_hi=NULL,temp_set=NULL,temp_lo=NULL,temp_hi=NULL,alarm_lo=NULL,alarm_hi=NULL,alarm_delay=NULL
 WHERE type_id=$1 AND (pass_lo IS NOT NULL OR temp_set IS NOT NULL)`, id); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// DeleteEquipmentType deletes a type with its standard model; a type with other models is a conflict. Storage
// groups with it as the default type are left without one.
func (s *Storage) DeleteEquipmentType(ctx context.Context, id int64) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, "DELETE FROM equipment_models WHERE type_id=$1 AND standard", id); err != nil {
		// The standard model is in use by units of equipment in the stores: a conflict.
		return personnelError(err)
	}
	if err = affected(tx.ExecContext(ctx, "DELETE FROM equipment_types WHERE id=$1", id)); err != nil {
		return err
	}
	return tx.Commit()
}
