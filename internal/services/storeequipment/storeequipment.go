// Package storeequipment manages the equipment of the stores: units of the equipment models in a store.
package storeequipment

import (
	"context"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"
	"rms/internal/domain/models"
	"rms/internal/services"
)

const (
	maxShelves     = 50
	maxInvNoLength = 40
	maxPlaceLength = 100
	maxNameLength  = 80
)

type Storage interface {
	EquipmentStores(context.Context) ([]models.EquipmentStore, error)
	StoreEquipment(context.Context, string) ([]models.StoreEquipment, error)
	AddStoreEquipment(context.Context, models.StoreEquipmentInput) (models.StoreEquipment, error)
	SaveStoreEquipment(context.Context, int64, models.StoreEquipmentInput) error
	DeleteStoreEquipment(context.Context, int64) error
}

type Service struct{ storage Storage }

func New(s Storage) *Service { return &Service{storage: s} }

// storeID returns the store id in the canonical form; an empty or malformed id is invalid.
func storeID(v string) (string, bool) {
	id, err := uuid.Parse(v)
	return id.String(), err == nil && id != uuid.Nil
}
func valid(in *models.StoreEquipmentInput) bool {
	in.InvNo = strings.TrimSpace(in.InvNo)
	in.Place = strings.TrimSpace(in.Place)
	in.Name = strings.TrimSpace(in.Name)
	return in.ModelID > 0 && (in.Shelves == nil || *in.Shelves >= 1 && *in.Shelves <= maxShelves) &&
		utf8.RuneCountInString(in.InvNo) <= maxInvNoLength && utf8.RuneCountInString(in.Place) <= maxPlaceLength && utf8.RuneCountInString(in.Name) <= maxNameLength
}

func (s *Service) EquipmentStores(ctx context.Context) ([]models.EquipmentStore, error) {
	v, e := s.storage.EquipmentStores(ctx)
	return v, services.PersonnelError(e)
}
func (s *Service) StoreEquipment(ctx context.Context, store string) ([]models.StoreEquipment, error) {
	id, ok := storeID(store)
	if !ok {
		return nil, services.ErrInvalid
	}
	v, e := s.storage.StoreEquipment(ctx, id)
	return v, services.PersonnelError(e)
}
func (s *Service) AddStoreEquipment(ctx context.Context, in models.StoreEquipmentInput) (models.StoreEquipment, error) {
	id, ok := storeID(in.StoreID)
	if !ok || !valid(&in) {
		return models.StoreEquipment{}, services.ErrInvalid
	}
	in.StoreID = id
	v, e := s.storage.AddStoreEquipment(ctx, in)
	return v, services.PersonnelError(e)
}

// SaveStoreEquipment saves a unit; the store of the input is ignored (a unit stays in its store).
func (s *Service) SaveStoreEquipment(ctx context.Context, id int64, in models.StoreEquipmentInput) error {
	if id <= 0 || !valid(&in) {
		return services.ErrInvalid
	}
	return services.PersonnelError(s.storage.SaveStoreEquipment(ctx, id, in))
}
func (s *Service) DeleteStoreEquipment(ctx context.Context, id int64) error {
	if id <= 0 {
		return services.ErrInvalid
	}
	return services.PersonnelError(s.storage.DeleteStoreEquipment(ctx, id))
}
