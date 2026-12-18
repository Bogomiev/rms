// Package storagegroup manages storage groups (the conditions products are kept in) and the storage group
// of products. Products come from 1C; the groups and the assignments are stored in RMS.
package storagegroup

import (
	"context"
	"math"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"
	"rms/internal/domain/models"
	"rms/internal/services"
)

const (
	maxNameLength = 60
	maxNoteLength = 200
	// maxProducts allows assigning the whole catalog at once.
	maxProducts = 20000
	minTemp     = -60
	maxTemp     = 40
)

// Icons are the keys of the icon set of the management page.
var Icons = map[string]bool{"caviar": true, "can": true, "snow": true, "fish": true, "bag": true, "drop": true, "therm": true, "shrimp": true}

type Storage interface {
	StorageGroups(context.Context) ([]models.StorageGroup, error)
	AddStorageGroup(context.Context, models.StorageGroupInput) (int64, error)
	SaveStorageGroup(context.Context, int64, models.StorageGroupInput) error
	DeleteStorageGroup(context.Context, int64) error
	StorageGroupProducts(context.Context) ([]models.StorageGroupProduct, error)
	SetProductsStorageGroup(context.Context, []uuid.UUID, *int64, bool) error
	StorageHierarchy(context.Context) ([]models.StorageHierarchyNode, error)
	SetHierarchyStorageGroup(context.Context, []uuid.UUID, *int64) error
}
type Service struct{ storage Storage }

func New(s Storage) *Service { return &Service{storage: s} }

// validTemp accepts a temperature within the limits with at most one decimal place.
func validTemp(v float64) bool {
	return v >= minTemp && v <= maxTemp && math.Abs(v*10-math.Round(v*10)) < 1e-6
}
func valid(in *models.StorageGroupInput) bool {
	in.Name = strings.TrimSpace(in.Name)
	in.Note = strings.TrimSpace(in.Note)
	if in.Name == "" || utf8.RuneCountInString(in.Name) > maxNameLength || utf8.RuneCountInString(in.Note) > maxNoteLength || !Icons[in.Icon] || in.DefaultTypeID != nil && *in.DefaultTypeID <= 0 || !validIDs(in.TypeIDs) {
		return false
	}
	if in.TempMin == nil || in.TempMax == nil {
		return in.TempMin == nil && in.TempMax == nil
	}
	return validTemp(*in.TempMin) && validTemp(*in.TempMax) && *in.TempMin <= *in.TempMax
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

func (s *Service) StorageGroups(ctx context.Context) ([]models.StorageGroup, error) {
	v, e := s.storage.StorageGroups(ctx)
	return v, services.PersonnelError(e)
}
func (s *Service) AddStorageGroup(ctx context.Context, in models.StorageGroupInput) (models.StorageGroup, error) {
	if !valid(&in) {
		return models.StorageGroup{}, services.ErrInvalid
	}
	id, e := s.storage.AddStorageGroup(ctx, in)
	if e != nil {
		return models.StorageGroup{}, services.PersonnelError(e)
	}
	return models.StorageGroup{ID: id, Name: in.Name, Note: in.Note, Icon: in.Icon, TempMin: in.TempMin, TempMax: in.TempMax, DefaultTypeID: in.DefaultTypeID}, nil
}
func (s *Service) SaveStorageGroup(ctx context.Context, id int64, in models.StorageGroupInput) error {
	if id <= 0 || !valid(&in) {
		return services.ErrInvalid
	}
	return services.PersonnelError(s.storage.SaveStorageGroup(ctx, id, in))
}
func (s *Service) DeleteStorageGroup(ctx context.Context, id int64) error {
	if id <= 0 {
		return services.ErrInvalid
	}
	return services.PersonnelError(s.storage.DeleteStorageGroup(ctx, id))
}
func (s *Service) Products(ctx context.Context) ([]models.StorageGroupProduct, error) {
	v, e := s.storage.StorageGroupProducts(ctx)
	return v, services.PersonnelError(e)
}

// validAssign accepts 1..maxProducts identifiers, none of them zero, and no group or a positive one.
func validAssign(ids []uuid.UUID, group *int64) bool {
	if len(ids) == 0 || len(ids) > maxProducts || group != nil && *group <= 0 {
		return false
	}
	for _, id := range ids {
		if id == uuid.Nil {
			return false
		}
	}
	return true
}

// SetProductsStorageGroup sets the group of the products by hand: a group, none (no group), or — neither — the group
// of the hierarchy.
func (s *Service) SetProductsStorageGroup(ctx context.Context, in models.StorageGroupAssignInput) error {
	if !validAssign(in.Products, in.StorageGroupID) || in.None && in.StorageGroupID != nil {
		return services.ErrInvalid
	}
	return services.PersonnelError(s.storage.SetProductsStorageGroup(ctx, in.Products, in.StorageGroupID, in.None))
}

// Hierarchy is the own product hierarchy (loaded in the administration) with the storage group of every node.
func (s *Service) Hierarchy(ctx context.Context) ([]models.StorageHierarchyNode, error) {
	v, e := s.storage.StorageHierarchy(ctx)
	return v, services.PersonnelError(e)
}

// SetHierarchyStorageGroup gives the nodes of the hierarchy a storage group (nil — the group of the node above).
func (s *Service) SetHierarchyStorageGroup(ctx context.Context, in models.StorageHierarchyAssignInput) error {
	if !validAssign(in.Nodes, in.StorageGroupID) {
		return services.ErrInvalid
	}
	return services.PersonnelError(s.storage.SetHierarchyStorageGroup(ctx, in.Nodes, in.StorageGroupID))
}
