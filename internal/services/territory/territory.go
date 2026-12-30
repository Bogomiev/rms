// Package territory serves «АРМ ТУ» beyond the sales: the sellers of the stores coming in and out (written by the
// site of a store) and the favourite stores of a user («Мои магазины»).
package territory

import (
	"context"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"rms/internal/domain/models"
	"rms/internal/services"
)

const (
	maxSellerID     = 64
	maxSellerName   = 200
	maxFavorites    = 500
	kindIn, kindOut = "in", "out"
	// maxBackdate is how old the time of an event sent by the site may be: a seller stays chosen on a device for 16
	// hours, a little more for the clocks of the devices.
	maxBackdate = 17 * time.Hour
	maxAhead    = 5 * time.Minute
)

type Storage interface {
	AddSellerEvent(context.Context, models.SellerEvent, int64, string) error
	AddSellerActivity(context.Context, models.SellerEvent, string) error
	EnsureSeller(ctx context.Context, in models.OneCSeller, store, badge string) (bool, error)
	FavoriteStores(context.Context, int64) ([]string, error)
	SetFavoriteStores(context.Context, int64, []string) error
}

type Service struct {
	storage Storage
	tz      string
	now     func() time.Time
}

// New takes the time zone of the stores: the time of a seller event is in it.
func New(s Storage, tz string) *Service { return &Service{storage: s, tz: tz, now: time.Now} }

func validStore(id string) bool { v, err := uuid.Parse(id); return err == nil && v != uuid.Nil }

// seller takes the seller into «Исполнители»; a blocked one is forbidden. An administrator is not taken there.
func (s *Service) seller(ctx context.Context, in models.SellerEvent) error {
	if strings.HasPrefix(in.SellerID, models.AdminSellerPrefix) {
		return nil
	}
	blocked, err := s.storage.EnsureSeller(ctx, models.OneCSeller{ID: in.SellerID, Name: in.SellerName}, in.StoreID, "")
	if err == nil && blocked {
		return services.ErrForbidden
	}
	return services.PersonnelError(err)
}

// SellerEvent records a seller of a store coming in («in») or out («out») on behalf of the signed-in user; a blocked one does
// not come in.
func (s *Service) SellerEvent(ctx context.Context, in models.SellerEvent, user int64) error {
	in.SellerID, in.SellerName = strings.TrimSpace(in.SellerID), strings.TrimSpace(in.SellerName)
	if user <= 0 || !validStore(in.StoreID) || in.SellerID == "" || utf8.RuneCountInString(in.SellerID) > maxSellerID ||
		utf8.RuneCountInString(in.SellerName) > maxSellerName || in.Kind != kindIn && in.Kind != kindOut {
		return services.ErrInvalid
	}
	if in.At != nil && (in.At.Before(s.now().Add(-maxBackdate)) || in.At.After(s.now().Add(maxAhead))) {
		return services.ErrInvalid
	}
	if in.Kind == kindIn {
		if err := s.seller(ctx, in); err != nil {
			return err
		}
	}
	return services.PersonnelError(s.storage.AddSellerEvent(ctx, in, user, s.tz))
}

// SellerActivity records an action of a seller on a device of a store (the site reports it at most every 5 minutes);
// the kind is not used. A blocked seller is forbidden: the device lets the seller go.
func (s *Service) SellerActivity(ctx context.Context, in models.SellerEvent) error {
	in.SellerID, in.SellerName = strings.TrimSpace(in.SellerID), strings.TrimSpace(in.SellerName)
	if !validStore(in.StoreID) || in.SellerID == "" || utf8.RuneCountInString(in.SellerID) > maxSellerID || utf8.RuneCountInString(in.SellerName) > maxSellerName {
		return services.ErrInvalid
	}
	if in.At != nil && (in.At.Before(s.now().Add(-maxBackdate)) || in.At.After(s.now().Add(maxAhead))) {
		return services.ErrInvalid
	}
	if err := s.seller(ctx, in); err != nil {
		return err
	}
	return services.PersonnelError(s.storage.AddSellerActivity(ctx, in, s.tz))
}

// Favorites is the list of the favourite stores of the user.
func (s *Service) Favorites(ctx context.Context, user int64) (models.FavoriteStores, error) {
	if user <= 0 {
		return models.FavoriteStores{}, services.ErrInvalid
	}
	v, err := s.storage.FavoriteStores(ctx, user)
	return models.FavoriteStores{Stores: v}, services.PersonnelError(err)
}

// SetFavorites replaces the favourite stores of the user (every id a store, at most maxFavorites).
func (s *Service) SetFavorites(ctx context.Context, user int64, in models.FavoriteStores) error {
	if user <= 0 || len(in.Stores) > maxFavorites {
		return services.ErrInvalid
	}
	for _, id := range in.Stores {
		if !validStore(id) {
			return services.ErrInvalid
		}
	}
	return services.PersonnelError(s.storage.SetFavoriteStores(ctx, user, in.Stores))
}
