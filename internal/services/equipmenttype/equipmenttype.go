// Package equipmenttype manages the equipment types of stores: the default temperature mode and the rules of
// shooting the equipment with the bot. The types are stored in RMS.
package equipmenttype

import (
	"context"
	"math"
	"strings"
	"unicode/utf8"

	"rms/internal/domain/models"
	"rms/internal/services"
)

const (
	maxNameLength = 60
	maxCodeLength = 3
	maxHintLength = 200
	minTemp       = -60
	maxTemp       = 40
	maxDelay      = 1440
	maxFrames     = 6
)

var (
	classes = map[string]bool{"cool": true, "low": true, "frz": true, "none": true}
	// Kinds are the classes of equipment: trade (holds products), it, furniture, engineering, other.
	kinds = map[string]bool{"trade": true, "it": true, "furniture": true, "engineering": true, "other": true}
	// Colors are the keys of the palette of the management page.
	colors = map[string]bool{"teal": true, "blue": true, "purple": true, "pink": true, "green": true, "yellow": true, "brown": true, "orange": true, "red": true, "gray": true}
)

type Storage interface {
	EquipmentTypes(context.Context) ([]models.EquipmentType, error)
	AddEquipmentType(context.Context, models.EquipmentTypeInput) (int64, error)
	SaveEquipmentType(context.Context, int64, models.EquipmentTypeInput) error
	DeleteEquipmentType(context.Context, int64) error
}
type Service struct{ storage Storage }

func New(s Storage) *Service { return &Service{storage: s} }

// validTemp accepts a temperature within the limits with at most one decimal place.
func validTemp(v float64) bool {
	return v >= minTemp && v <= maxTemp && math.Abs(v*10-math.Round(v*10)) < 1e-6
}

// validMode: the set point inside the allowed range, alarm thresholds beyond it.
func validMode(m models.TemperatureMode) bool {
	if !validTemp(m.Set) || !validTemp(m.Lo) || !validTemp(m.Hi) || m.Lo >= m.Hi || m.Set < m.Lo || m.Set > m.Hi || m.Delay < 0 || m.Delay > maxDelay {
		return false
	}
	return (m.AlarmLo == nil || validTemp(*m.AlarmLo) && *m.AlarmLo < m.Lo) && (m.AlarmHi == nil || validTemp(*m.AlarmHi) && *m.AlarmHi > m.Hi)
}
// validShooting: the way to hold the phone and the distance, both ends or none, to a tenth of a metre.
func validShooting(in *models.EquipmentTypeInput) bool {
	one := func(v *float64) bool {
		return *v >= 0.1 && *v <= 50 && math.Abs(*v*10-math.Round(*v*10)) < 1e-6
	}
	return (in.Orient == "" || in.Orient == "v" || in.Orient == "h") && (in.DistFrom == nil) == (in.DistTo == nil) &&
		(in.DistFrom == nil || one(in.DistFrom) && one(in.DistTo) && *in.DistFrom <= *in.DistTo)
}
func valid(in *models.EquipmentTypeInput) bool {
	in.Name = strings.TrimSpace(in.Name)
	in.Code = strings.TrimSpace(in.Code)
	in.Hint = strings.TrimSpace(in.Hint)
	if in.Name == "" || utf8.RuneCountInString(in.Name) > maxNameLength || utf8.RuneCountInString(in.Code) > maxCodeLength ||
		utf8.RuneCountInString(in.Hint) > maxHintLength || !classes[in.Class] || !colors[in.Color] || !validShooting(in) || in.Frames < 1 || in.Frames > maxFrames {
		return false
	}
	// No kind (a page of an older version) is trade equipment, as every type was before the kinds.
	if in.Kind == "" {
		in.Kind = "trade"
	}
	if !kinds[in.Kind] || !validIDs(in.GroupIDs) || in.IconGroupID != nil && *in.IconGroupID <= 0 {
		return false
	}
	// The icon is of a storage group: equipment that is not trade has none.
	if in.Kind != "trade" {
		in.IconGroupID = nil
	}
	// Only trade equipment has a temperature mode and storage groups.
	if in.Kind != "trade" && (in.Class != "none" || in.GroupIDs != nil && len(*in.GroupIDs) > 0) {
		return false
	}
	if in.Class == "none" {
		return in.Mode == nil
	}
	return in.Mode != nil && validMode(*in.Mode)
}

// validIDs accepts no list or a list of positive ids, each once.
func validIDs(ids *[]int64) bool {
	if ids == nil {
		return true
	}
	seen := make(map[int64]bool, len(*ids))
	for _, id := range *ids {
		if id <= 0 || seen[id] {
			return false
		}
		seen[id] = true
	}
	return true
}

func (s *Service) EquipmentTypes(ctx context.Context) ([]models.EquipmentType, error) {
	v, e := s.storage.EquipmentTypes(ctx)
	return v, services.PersonnelError(e)
}
func (s *Service) AddEquipmentType(ctx context.Context, in models.EquipmentTypeInput) (models.EquipmentType, error) {
	if !valid(&in) {
		return models.EquipmentType{}, services.ErrInvalid
	}
	id, e := s.storage.AddEquipmentType(ctx, in)
	if e != nil {
		return models.EquipmentType{}, services.PersonnelError(e)
	}
	return models.EquipmentType{ID: id, Name: in.Name, Kind: in.Kind, Class: in.Class, Mode: in.Mode, Code: in.Code, Color: in.Color, Frames: in.Frames, Hint: in.Hint, IconGroupID: in.IconGroupID}, nil
}
func (s *Service) SaveEquipmentType(ctx context.Context, id int64, in models.EquipmentTypeInput) error {
	if id <= 0 || !valid(&in) {
		return services.ErrInvalid
	}
	return services.PersonnelError(s.storage.SaveEquipmentType(ctx, id, in))
}
func (s *Service) DeleteEquipmentType(ctx context.Context, id int64) error {
	if id <= 0 {
		return services.ErrInvalid
	}
	return services.PersonnelError(s.storage.DeleteEquipmentType(ctx, id))
}
