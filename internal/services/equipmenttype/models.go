package equipmenttype

import (
	"context"
	"strings"
	"unicode/utf8"

	"rms/internal/domain/models"
	"rms/internal/services"
)

const (
	maxModelNameLength    = 80
	maxManufacturerLength = 60
	maxDoors              = 20
	maxShelves            = 50
	maxDimension          = 20000
)

type ModelStorage interface {
	EquipmentModels(context.Context) ([]models.EquipmentModel, error)
	AddEquipmentModel(context.Context, models.EquipmentModelInput) (int64, error)
	SaveEquipmentModel(context.Context, int64, models.EquipmentModelInput) error
	DeleteEquipmentModel(context.Context, int64) error
}

// Models manages the equipment models; whether the type takes a passport range and an own mode (a cooled
// type) is checked by the storage.
type Models struct{ storage ModelStorage }

func NewModels(s ModelStorage) *Models { return &Models{storage: s} }

// maxVolume is the largest inner volume of a model, litres.
const maxVolume = 100000

func validDimension(v *int) bool { return v == nil || *v >= 1 && *v <= maxDimension }
func validModel(in *models.EquipmentModelInput) bool {
	in.Name = strings.TrimSpace(in.Name)
	in.Manufacturer = strings.TrimSpace(in.Manufacturer)
	if in.TypeID <= 0 || in.Name == "" || utf8.RuneCountInString(in.Name) > maxModelNameLength || utf8.RuneCountInString(in.Manufacturer) > maxManufacturerLength ||
		in.Doors < 0 || in.Doors > maxDoors || in.Shelves < 0 || in.Shelves > maxShelves || !validDimension(in.Width) || !validDimension(in.Depth) || !validDimension(in.Height) || in.Volume != nil && (*in.Volume < 1 || *in.Volume > maxVolume) {
		return false
	}
	if (in.PassLo == nil) != (in.PassHi == nil) || in.PassLo != nil && (!validTemp(*in.PassLo) || !validTemp(*in.PassHi) || *in.PassLo >= *in.PassHi) {
		return false
	}
	return in.Mode == nil || validMode(*in.Mode)
}

func (s *Models) EquipmentModels(ctx context.Context) ([]models.EquipmentModel, error) {
	v, e := s.storage.EquipmentModels(ctx)
	return v, services.PersonnelError(e)
}
func (s *Models) AddEquipmentModel(ctx context.Context, in models.EquipmentModelInput) (models.EquipmentModel, error) {
	if !validModel(&in) {
		return models.EquipmentModel{}, services.ErrInvalid
	}
	id, e := s.storage.AddEquipmentModel(ctx, in)
	if e != nil {
		return models.EquipmentModel{}, services.PersonnelError(e)
	}
	return models.EquipmentModel{ID: id, TypeID: in.TypeID, Name: in.Name, Manufacturer: in.Manufacturer, Doors: in.Doors, Shelves: in.Shelves,
		Width: in.Width, Depth: in.Depth, Height: in.Height, Volume: in.Volume, PassLo: in.PassLo, PassHi: in.PassHi, Mode: in.Mode}, nil
}
func (s *Models) SaveEquipmentModel(ctx context.Context, id int64, in models.EquipmentModelInput) error {
	if id <= 0 || !validModel(&in) {
		return services.ErrInvalid
	}
	return services.PersonnelError(s.storage.SaveEquipmentModel(ctx, id, in))
}
func (s *Models) DeleteEquipmentModel(ctx context.Context, id int64) error {
	if id <= 0 {
		return services.ErrInvalid
	}
	return services.PersonnelError(s.storage.DeleteEquipmentModel(ctx, id))
}
