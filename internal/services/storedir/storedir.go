// Package storedir serves the stores directory of the administration: 1C brings the stores (code, name, address,
// price types), the administration adds the status, the format, the region, the territorial manager, the owner, the
// hours and the special days, and keeps the owners and the regions of the stores.
package storedir

import (
	"context"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"rms/internal/domain/models"
	"rms/internal/services"
)

const (
	maxTag         = 100
	maxRegion      = 100
	maxReason      = 200
	maxOwnerName   = 200
	maxLegalEntity = 500
	maxSpecialDays = 400
	maxStores      = 1000
)

var (
	// Statuses: opening — not working yet, on — working, arch — closed.
	Statuses = []string{"opening", "on", "arch"}
	// Formats: «Доброфлот», «Икорный»; "" — not set.
	Formats   = []string{"", "dobro", "ikor"}
	timeOfDay = regexp.MustCompile(`^([01]\d|2[0-3]):[0-5]\d$`)
)

type Storage interface {
	StoreDirectory(context.Context) (models.StoreDirectory, error)
	DirectoryStores(context.Context, []string) ([]models.DirectoryStore, error)
	PatchStores(context.Context, []string, models.StorePatch) error
	StoreTesting(context.Context, string) (bool, error)
	StoreOwners(context.Context) ([]models.StoreOwner, error)
	SaveStoreOwner(context.Context, models.StoreOwner) (models.StoreOwner, error)
	DeleteStoreOwner(context.Context, int64) error
	Regions(context.Context) ([]models.Region, error)
	SaveRegion(context.Context, models.Region) (models.Region, error)
	DeleteRegion(context.Context, int64) error
}

type Service struct{ storage Storage }

func New(s Storage) *Service { return &Service{storage: s} }

// Directory is the stores, the owners and the users to choose the territorial manager from.
func (s *Service) Directory(ctx context.Context) (models.StoreDirectory, error) {
	v, err := s.storage.StoreDirectory(ctx)
	return v, services.PersonnelError(err)
}

// PatchStores changes the stores and returns them changed.
func (s *Service) PatchStores(ctx context.Context, ids []string, p models.StorePatch) ([]models.DirectoryStore, error) {
	if len(ids) == 0 || len(ids) > maxStores {
		return nil, services.ErrInvalid
	}
	seen := map[string]bool{}
	for i, id := range ids {
		v, err := uuid.Parse(id)
		if err != nil || v == uuid.Nil || seen[v.String()] {
			return nil, services.ErrInvalid
		}
		ids[i] = v.String()
		seen[ids[i]] = true
	}
	if !validPatch(&p) {
		return nil, services.ErrInvalid
	}
	if err := s.storage.PatchStores(ctx, ids, p); err != nil {
		return nil, services.PersonnelError(err)
	}
	v, err := s.storage.DirectoryStores(ctx, ids)
	return v, services.PersonnelError(err)
}

// Testing tells the site of a store whether it is a testing one: it shows what is hidden from the other stores.
func (s *Service) Testing(ctx context.Context, id string) (bool, error) {
	v, err := uuid.Parse(id)
	if err != nil || v == uuid.Nil {
		return false, services.ErrNotFound
	}
	on, err := s.storage.StoreTesting(ctx, v.String())
	return on, services.PersonnelError(err)
}

// Card is the card of a store («АРМ ТУ»): the store with the owners, the regions and the users to choose from.
func (s *Service) Card(ctx context.Context, id string) (models.StoreCard, error) {
	v, err := uuid.Parse(id)
	if err != nil || v == uuid.Nil {
		return models.StoreCard{}, services.ErrNotFound
	}
	d, err := s.storage.StoreDirectory(ctx)
	if err != nil {
		return models.StoreCard{}, services.PersonnelError(err)
	}
	for _, st := range d.Stores {
		if st.ID == v {
			return models.StoreCard{Store: st, Owners: d.Owners, Regions: d.Regions, Users: d.Users}, nil
		}
	}
	return models.StoreCard{}, services.ErrNotFound
}

// PatchCard changes the card of a store from «АРМ ТУ» (the sale point tag and the testing
// stay: they are of the administration) and returns the store changed.
func (s *Service) PatchCard(ctx context.Context, id string, p models.StorePatch) (models.DirectoryStore, error) {
	p.SalePointTag, p.Testing = nil, nil
	v, err := s.PatchStores(ctx, []string{id}, p)
	if err != nil {
		return models.DirectoryStore{}, err
	}
	if len(v) != 1 {
		return models.DirectoryStore{}, services.ErrNotFound
	}
	return v[0], nil
}

func validPatch(p *models.StorePatch) bool {
	if p.SalePointTag != nil && utf8.RuneCountInString(*p.SalePointTag) > maxTag {
		return false
	}
	if p.Status != nil && !slices.Contains(Statuses, *p.Status) || p.Format != nil && !slices.Contains(Formats, *p.Format) {
		return false
	}
	if p.StatusDate != nil && *p.StatusDate != "" && !validDate(*p.StatusDate) {
		return false
	}
	if p.TU != nil && *p.TU < 0 || p.Owner != nil && *p.Owner < 0 || p.Region != nil && *p.Region < 0 {
		return false
	}
	if p.Hours != nil {
		for _, day := range p.Hours {
			if day != nil && !validHours(day[0], day[1]) {
				return false
			}
		}
	}
	if p.SpecialDays != nil {
		days := *p.SpecialDays
		if len(days) > maxSpecialDays {
			return false
		}
		dates := map[string]bool{}
		for i := range days {
			d := &days[i]
			d.Reason = strings.TrimSpace(d.Reason)
			if !validDate(d.Day) || dates[d.Day] || utf8.RuneCountInString(d.Reason) > maxReason {
				return false
			}
			dates[d.Day] = true
			if !d.Open {
				d.Opens, d.Closes = "", ""
			} else if !validHours(d.Opens, d.Closes) {
				return false
			}
		}
	}
	return true
}

func validDate(v string) bool { _, err := time.Parse(time.DateOnly, v); return err == nil }

// validHours: «HH:MM», the opening before the closing (working past midnight is not provided for).
func validHours(opens, closes string) bool {
	return timeOfDay.MatchString(opens) && timeOfDay.MatchString(closes) && opens < closes
}

// Regions is the regions of the stores.
func (s *Service) Regions(ctx context.Context) ([]models.Region, error) {
	v, err := s.storage.Regions(ctx)
	return v, services.PersonnelError(err)
}

// SaveRegion adds a region (id 0) or renames one.
func (s *Service) SaveRegion(ctx context.Context, v models.Region) (models.Region, error) {
	v.Name = strings.TrimSpace(v.Name)
	if v.ID < 0 || v.Name == "" || utf8.RuneCountInString(v.Name) > maxRegion {
		return models.Region{}, services.ErrInvalid
	}
	saved, err := s.storage.SaveRegion(ctx, v)
	return saved, services.PersonnelError(err)
}

// DeleteRegion deletes a region no store has.
func (s *Service) DeleteRegion(ctx context.Context, id int64) error {
	if id <= 0 {
		return services.ErrInvalid
	}
	return services.PersonnelError(s.storage.DeleteRegion(ctx, id))
}

// Owners is the owners of the stores.
func (s *Service) Owners(ctx context.Context) ([]models.StoreOwner, error) {
	v, err := s.storage.StoreOwners(ctx)
	return v, services.PersonnelError(err)
}

// SaveOwner adds an owner (id 0) or changes one.
func (s *Service) SaveOwner(ctx context.Context, v models.StoreOwner) (models.StoreOwner, error) {
	v.Name, v.LegalEntity = strings.TrimSpace(v.Name), strings.TrimSpace(v.LegalEntity)
	if v.ID < 0 || v.Name == "" || utf8.RuneCountInString(v.Name) > maxOwnerName || utf8.RuneCountInString(v.LegalEntity) > maxLegalEntity {
		return models.StoreOwner{}, services.ErrInvalid
	}
	saved, err := s.storage.SaveStoreOwner(ctx, v)
	return saved, services.PersonnelError(err)
}

// DeleteOwner deletes an owner no store has.
func (s *Service) DeleteOwner(ctx context.Context, id int64) error {
	if id <= 0 {
		return services.ErrInvalid
	}
	return services.PersonnelError(s.storage.DeleteStoreOwner(ctx, id))
}
