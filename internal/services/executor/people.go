package executor

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"math/big"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"rms/internal/domain/models"
	"rms/internal/lib/pinbox"
	"rms/internal/lib/validation"
	"rms/internal/services"
	"rms/internal/storage"
)

const (
	maxBadge = 64
	// maxPrinted is how many badges are printed at once.
	maxPrinted = 1000
	// badgePrefix starts the badges made by RMS, 8 digits follow.
	badgePrefix = "77"
	// Why a badge does not work.
	RefusedBlocked  = "blocked"
	RefusedReissued = "reissued"
)

// People is the list of the executors with what their cards choose from.
func (s *Service) People(ctx context.Context) (models.ExecutorPeople, error) {
	out := models.ExecutorPeople{Today: s.today()}
	var err error
	if out.Executors, err = s.storage.ExecutorPeople(ctx, 0, s.timezone); err != nil {
		return out, services.PersonnelError(err)
	}
	if out.Stores, out.Users, err = s.storage.ExecutorChoices(ctx); err != nil {
		return out, services.PersonnelError(err)
	}
	out.Regions, err = s.storage.Regions(ctx)
	return out, services.PersonnelError(err)
}

func (s *Service) today() string { return s.now().Format(time.DateOnly) }

func validExecutor(in *models.ExecutorInput) bool {
	in.Name, in.Post, in.TabNo, in.Phone = strings.Join(strings.Fields(in.Name), " "), strings.TrimSpace(in.Post), strings.TrimSpace(in.TabNo), strings.TrimSpace(in.Phone)
	switch in.Type {
	case models.ExecutorSellerType, models.ExecutorWarehouseType, models.ExecutorCourierType, models.ExecutorPickerType, models.ExecutorTechnicianType:
	default:
		return false
	}
	if in.StoreID != "" {
		id, err := uuid.Parse(in.StoreID)
		if err != nil || id == uuid.Nil {
			return false
		}
		in.StoreID = id.String()
	} else if in.Type == models.ExecutorSellerType {
		return false
	}
	return services.ValidName(in.Name) && utf8.RuneCountInString(in.Name) <= 200 && utf8.RuneCountInString(in.Post) <= 100 && utf8.RuneCountInString(in.TabNo) <= 20 &&
		utf8.RuneCountInString(in.Phone) <= 40 && len(in.RegionIDs) <= 200 && (in.BossID == nil || in.UserID == nil || *in.BossID != *in.UserID)
}

func gathers(kind string) bool {
	return kind == models.ExecutorPickerType || kind == models.ExecutorWarehouseType
}

// freeName: the requests gathered are known by the name, so two pickers do not share it.
func (s *Service) freeName(ctx context.Context, in models.ExecutorInput, but int64) error {
	if !gathers(in.Type) {
		return nil
	}
	taken, err := s.storage.PickerNamed(ctx, in.Name, but)
	if err == nil && taken {
		return services.ErrConflict
	}
	return services.PersonnelError(err)
}

func newBadge() (string, error) {
	n, err := rand.Int(rand.Reader, big.NewInt(1e8))
	if err != nil {
		return "", err
	}
	return badgePrefix + fmt.Sprintf("%08d", n.Int64()), nil
}

// withBadge runs the step with a new badge; one taken already is tried again, so a conflict of another field is told after
// the tries.
func withBadge(step func(badge string) error) error {
	var err error
	for range 3 {
		badge, e := newBadge()
		if e != nil {
			return e
		}
		if err = step(badge); !errors.Is(err, storage.ErrConflict) {
			return err
		}
	}
	return err
}

// Add makes an executor with a badge; a technician gets a user with a link and a PIN instead. The sellers are not made here:
// they come from 1C with the first badge scanned in a store.
func (s *Service) Add(ctx context.Context, in models.ExecutorInput) (models.ExecutorCreated, error) {
	var out models.ExecutorCreated
	if !validExecutor(&in) || in.Type == models.ExecutorSellerType {
		return out, services.ErrInvalid
	}
	if err := s.freeName(ctx, in, 0); err != nil {
		return out, err
	}
	if in.Type == models.ExecutorTechnicianType {
		return s.addTechnician(ctx, in)
	}
	err := withBadge(func(badge string) (err error) {
		out.ID, err = s.storage.AddExecutor(ctx, in, badge, s.today())
		return err
	})
	return out, services.PersonnelError(err)
}

// addTechnician makes the user of a technician with a random token and PIN; the position is the one with the code or another
// that opens the application (none — a conflict: the administration removed it).
func (s *Service) addTechnician(ctx context.Context, in models.ExecutorInput) (models.ExecutorCreated, error) {
	var out models.ExecutorCreated
	position, err := s.storage.PositionFor(ctx, "technician", models.AppEquipmentService)
	if errors.Is(err, storage.ErrNotFound) {
		return out, services.ErrConflict
	}
	if err != nil {
		return out, services.PersonnelError(err)
	}
	access := models.UserCredentials{}
	if access.UserToken, err = pinbox.NewToken(); err != nil {
		return out, err
	}
	if access.PIN, err = pinbox.NewPIN(validation.PINLength); err != nil {
		return out, err
	}
	user, err := s.users.AddUser(ctx, models.UserInput{Name: in.Name, UserToken: access.UserToken, Password: access.PIN, Position: &position})
	if err != nil {
		return out, err
	}
	in.UserID, in.Blocked = &user, false
	if err = s.storage.SaveTechnician(ctx, user, models.TechnicianInput{Name: in.Name, Phone: in.Phone, RegionIDs: in.RegionIDs}); err == nil {
		out.ID, err = s.storage.AddExecutor(ctx, in, "", s.today())
	}
	if err != nil {
		// An unknown region or a number taken: no user without what was asked for.
		return models.ExecutorCreated{}, errors.Join(services.PersonnelError(err), s.users.DeleteUser(ctx, user))
	}
	out.UserCredentials = &access
	return out, nil
}

func (s *Service) one(ctx context.Context, id int64) (models.Executor, error) {
	if id <= 0 {
		return models.Executor{}, services.ErrInvalid
	}
	list, err := s.storage.ExecutorPeople(ctx, id, s.timezone)
	if err != nil {
		return models.Executor{}, services.PersonnelError(err)
	}
	if len(list) == 0 {
		return models.Executor{}, services.ErrNotFound
	}
	return list[0], nil
}

// Save changes the card. A technician stays a technician with the same user: the others have no page of a technician. Only a
// seller of 1C becomes a seller again.
func (s *Service) Save(ctx context.Context, id int64, in models.ExecutorInput) error {
	if !validExecutor(&in) {
		return services.ErrInvalid
	}
	was, err := s.one(ctx, id)
	if err != nil {
		return err
	}
	technician := was.Type == models.ExecutorTechnicianType
	if technician != (in.Type == models.ExecutorTechnicianType) || in.Type == models.ExecutorSellerType && was.Type != models.ExecutorSellerType && !was.OneC {
		return services.ErrInvalid
	}
	if err = s.freeName(ctx, in, id); err != nil {
		return err
	}
	if technician {
		in.UserID = was.UserID
		if in.UserID != nil {
			if err = s.storage.SaveTechnician(ctx, *in.UserID, models.TechnicianInput{Name: in.Name, Phone: in.Phone, RegionIDs: in.RegionIDs}); err != nil {
				return services.PersonnelError(err)
			}
		}
	}
	return services.PersonnelError(s.storage.SaveExecutor(ctx, id, in, s.today()))
}

// Delete deletes the executor; a technician goes with the user and not while there are requests to do.
func (s *Service) Delete(ctx context.Context, id int64) error {
	v, err := s.one(ctx, id)
	if err != nil {
		return err
	}
	if v.Type == models.ExecutorTechnicianType && v.UserID != nil {
		busy, err := s.storage.TechnicianBusy(ctx, *v.UserID)
		if err != nil {
			return services.PersonnelError(err)
		}
		if busy {
			return services.ErrConflict
		}
		if err = s.users.DeleteUser(ctx, *v.UserID); err != nil {
			return err
		}
	}
	return services.PersonnelError(s.storage.DeleteExecutor(ctx, id))
}

// Reissue gives the executor a new badge, made here or the one the person has already (badge); the old one stops working.
func (s *Service) Reissue(ctx context.Context, id int64, badge string) error {
	badge = strings.TrimSpace(badge)
	if id <= 0 || utf8.RuneCountInString(badge) > maxBadge {
		return services.ErrInvalid
	}
	if badge != "" {
		return services.PersonnelError(s.storage.SetBadge(ctx, id, badge, s.today()))
	}
	return services.PersonnelError(withBadge(func(badge string) error { return s.storage.SetBadge(ctx, id, badge, s.today()) }))
}

// Printed marks the badges printed today.
func (s *Service) Printed(ctx context.Context, ids []int64) error {
	if len(ids) == 0 || len(ids) > maxPrinted {
		return services.ErrInvalid
	}
	return services.PersonnelError(s.storage.BadgesPrinted(ctx, ids, s.today()))
}

// AdminSeller is the administrator signed in as a seller of a store, with the user of 1C of the card in «Исполнители» the
// administrator is linked to ("" — none: the documents of 1C are not signed by the administrator).
func (s *Service) AdminSeller(ctx context.Context, user int64) (models.SellerChecked, error) {
	v, err := s.storage.AdminSeller(ctx, user)
	if err != nil {
		return models.SellerChecked{}, services.PersonnelError(err)
	}
	return models.SellerChecked{Seller: &v}, nil
}

// CheckSeller tells whether the badge scanned in a store works. Without the answer of 1C: the seller the badge of RMS is of,
// or why the badge is refused, or nothing — then 1C is asked. With it: the badge and the user of 1C are kept for the seller.
func (s *Service) CheckSeller(ctx context.Context, in models.SellerCheck) (models.SellerChecked, error) {
	var out models.SellerChecked
	badge := strings.TrimSpace(in.Badge)
	if badge == "" || utf8.RuneCountInString(badge) > maxBadge {
		return out, services.ErrInvalid
	}
	if v := in.Seller; v != nil {
		v.ID, v.Name, v.UserID = strings.TrimSpace(v.ID), strings.TrimSpace(v.Name), strings.TrimSpace(v.UserID)
		if v.ID == "" || utf8.RuneCountInString(v.ID) > 64 || utf8.RuneCountInString(v.Name) > 200 || utf8.RuneCountInString(v.UserID) > 100 {
			return out, services.ErrInvalid
		}
		blocked, err := s.storage.EnsureSeller(ctx, *v, "", badge)
		if blocked {
			out.Refused = RefusedBlocked
		}
		return out, services.PersonnelError(err)
	}
	seller, blocked, own, reissued, err := s.storage.SellerByBadge(ctx, badge)
	switch {
	case errors.Is(err, storage.ErrNotFound):
		return out, nil
	case err != nil:
		return out, services.PersonnelError(err)
	case blocked:
		out.Refused = RefusedBlocked
	case reissued:
		out.Refused = RefusedReissued
	case own:
		out.Seller = &seller
	}
	return out, nil
}
