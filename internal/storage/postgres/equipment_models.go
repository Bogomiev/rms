package postgres

import (
	"context"
	"database/sql"
	"errors"

	"rms/internal/domain/models"
	"rms/internal/storage"
)

func (s *Storage) EquipmentModels(ctx context.Context) ([]models.EquipmentModel, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id,type_id,name,standard,manufacturer,doors,shelves,width_mm,depth_mm,height_mm,volume_l,pass_lo::float8,pass_hi::float8,
 temp_set::float8,temp_lo::float8,temp_hi::float8,alarm_lo::float8,alarm_hi::float8,alarm_delay FROM equipment_models ORDER BY type_id,NOT standard,lower(name),id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []models.EquipmentModel{}
	for rows.Next() {
		var v models.EquipmentModel
		var set, lo, hi sql.NullFloat64
		var delay sql.NullInt64
		var alarmLo, alarmHi *float64
		if err = rows.Scan(&v.ID, &v.TypeID, &v.Name, &v.Standard, &v.Manufacturer, &v.Doors, &v.Shelves, &v.Width, &v.Depth, &v.Height, &v.Volume, &v.PassLo, &v.PassHi,
			&set, &lo, &hi, &alarmLo, &alarmHi, &delay); err != nil {
			return nil, err
		}
		if set.Valid {
			v.Mode = &models.TemperatureMode{Set: set.Float64, Lo: lo.Float64, Hi: hi.Float64, AlarmLo: alarmLo, AlarmHi: alarmHi, Delay: int(delay.Int64)}
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// modelTypeAllows checks the type of a model: it must exist, and a type without cooling takes no passport
// range and no own mode.
func modelTypeAllows(ctx context.Context, q interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}, in models.EquipmentModelInput) error {
	var class string
	err := q.QueryRowContext(ctx, "SELECT class FROM equipment_types WHERE id=$1", in.TypeID).Scan(&class)
	if errors.Is(err, sql.ErrNoRows) || err == nil && class == "none" && (in.PassLo != nil || in.Mode != nil) {
		return storage.ErrInvalid
	}
	return err
}
func modelValues(in models.EquipmentModelInput) []any {
	args := []any{in.TypeID, in.Name, in.Manufacturer, in.Doors, in.Shelves, in.Width, in.Depth, in.Height, in.PassLo, in.PassHi}
	return append(append(args, modeValues(in.Mode)...), in.Volume)
}
func (s *Storage) AddEquipmentModel(ctx context.Context, in models.EquipmentModelInput) (int64, error) {
	if err := modelTypeAllows(ctx, s.db, in); err != nil {
		return 0, err
	}
	var id int64
	err := s.db.QueryRowContext(ctx, `INSERT INTO equipment_models(type_id,name,manufacturer,doors,shelves,width_mm,depth_mm,height_mm,pass_lo,pass_hi,
 temp_set,temp_lo,temp_hi,alarm_lo,alarm_hi,alarm_delay,volume_l) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17) RETURNING id`, modelValues(in)...).Scan(&id)
	return id, personnelError(err)
}

// SaveEquipmentModel saves a model; the standard model cannot move to another type.
func (s *Storage) SaveEquipmentModel(ctx context.Context, id int64, in models.EquipmentModelInput) error {
	if err := modelTypeAllows(ctx, s.db, in); err != nil {
		return err
	}
	var standard bool
	var typeID int64
	if err := s.db.QueryRowContext(ctx, "SELECT standard,type_id FROM equipment_models WHERE id=$1", id).Scan(&standard, &typeID); err != nil {
		return personnelError(err)
	}
	if standard && typeID != in.TypeID {
		return storage.ErrInvalid
	}
	return affected(s.db.ExecContext(ctx, `UPDATE equipment_models SET type_id=$2,name=$3,manufacturer=$4,doors=$5,shelves=$6,width_mm=$7,depth_mm=$8,height_mm=$9,
 pass_lo=$10,pass_hi=$11,temp_set=$12,temp_lo=$13,temp_hi=$14,alarm_lo=$15,alarm_hi=$16,alarm_delay=$17,volume_l=$18 WHERE id=$1`, append([]any{id}, modelValues(in)...)...))
}

// DeleteEquipmentModel deletes a model; the standard model goes only with its type (a conflict).
func (s *Storage) DeleteEquipmentModel(ctx context.Context, id int64) error {
	var standard bool
	if err := s.db.QueryRowContext(ctx, "SELECT standard FROM equipment_models WHERE id=$1", id).Scan(&standard); err != nil {
		return personnelError(err)
	}
	if standard {
		return storage.ErrConflict
	}
	return affected(s.db.ExecContext(ctx, "DELETE FROM equipment_models WHERE id=$1 AND NOT standard", id))
}
