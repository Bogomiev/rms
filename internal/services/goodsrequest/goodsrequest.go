// Package goodsrequest is the block «Заявки» of «АРМ товароведа»: the requests of the stores for approval — markdowns,
// returns and write-offs (kept in markdowns). The office approves a pending request (a markdown — with a discount) or
// rejects it with a message to the store, marks a markdown approved automatically (nobody decided in time) checked and
// cancels an approval (the request is pending again).
package goodsrequest

import (
	"context"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"

	"rms/internal/domain/models"
	"rms/internal/services"
)

type Storage interface {
	GoodsRequests(context.Context, int, string) ([]models.Markdown, error)
	Markdown(context.Context, int64, string) (models.Markdown, error)
	DecideGoodsRequest(context.Context, int64, bool, *int, string, int64, string) error
	CheckGoodsRequest(context.Context, int64, int64, string) error
	RevokeGoodsRequest(context.Context, int64, int64, string) error
	StoreReturns(context.Context, int, string) ([]models.StoreReturn, error)
	StoreReturn(context.Context, string, string) (models.StoreReturn, error)
	GoodsRequestStores(context.Context) ([]models.RequestStore, []models.RequestManager, error)
	SetStoreMerchandiser(context.Context, string, *int64) error
	UserHasApp(context.Context, int64, string) (bool, error)
	GoodsRequestHistory(context.Context, int64) ([]models.RequestEvent, error)
}

// The list holds the active requests and those changed in the last days: listDays at least, maxDays at most (the
// office shows the finished ones of up to 90 days).
const listDays, maxDays, maxMessage = 30, 90, 1000

// listPeriod is the period of a list asked: listDays by default, maxDays at most.
func listPeriod(days int) int {
	return min(max(days, listDays), maxDays)
}

type Service struct {
	storage  Storage
	timezone string
}

func New(s Storage, timezone string) *Service { return &Service{storage: s, timezone: timezone} }

// Returns lists the return requests of the stores (read only): the active ones and those of the last listDays, with
// the state of their sending to 1C.
func (s *Service) Returns(ctx context.Context, days int) ([]models.StoreReturn, error) {
	v, e := s.storage.StoreReturns(ctx, listPeriod(days), s.timezone)
	return v, services.PersonnelError(e)
}

// Return gives a return request with its lines and marking codes.
func (s *Service) Return(ctx context.Context, id string) (models.StoreReturn, error) {
	parsed, err := uuid.Parse(id)
	if err != nil || parsed == uuid.Nil {
		return models.StoreReturn{}, services.ErrInvalid
	}
	v, e := s.storage.StoreReturn(ctx, parsed.String(), s.timezone)
	return v, services.PersonnelError(e)
}

func (s *Service) Requests(ctx context.Context, days int) ([]models.Markdown, error) {
	v, e := s.storage.GoodsRequests(ctx, listPeriod(days), s.timezone)
	return v, services.PersonnelError(e)
}

// Stores gives the stores with their managers, the managers of the department and the user asking.
func (s *Service) Stores(ctx context.Context, me int64) (models.RequestStores, error) {
	stores, managers, e := s.storage.GoodsRequestStores(ctx)
	if e != nil {
		return models.RequestStores{}, services.PersonnelError(e)
	}
	return models.RequestStores{Stores: stores, Managers: managers, Me: me}, nil
}

// SetStoreMerchandiser assigns a store to a manager — a user given the application — or leaves it not assigned (nil).
func (s *Service) SetStoreMerchandiser(ctx context.Context, store string, user *int64) error {
	id, err := uuid.Parse(store)
	if err != nil || id == uuid.Nil || (user != nil && *user <= 0) {
		return services.ErrInvalid
	}
	if user != nil {
		ok, e := s.storage.UserHasApp(ctx, *user, models.AppMerchandiser)
		if e != nil {
			return services.PersonnelError(e)
		}
		if !ok {
			return services.ErrInvalid
		}
	}
	return services.PersonnelError(s.storage.SetStoreMerchandiser(ctx, id.String(), user))
}

// History lists the changes of a request, the oldest first; an unknown request is not found.
func (s *Service) History(ctx context.Context, id int64) ([]models.RequestEvent, error) {
	if id <= 0 {
		return nil, services.ErrInvalid
	}
	if _, e := s.storage.Markdown(ctx, id, s.timezone); e != nil {
		return nil, services.PersonnelError(e)
	}
	v, e := s.storage.GoodsRequestHistory(ctx, id)
	return v, services.PersonnelError(e)
}

// Decide approves or rejects a pending request: an approved markdown needs a discount of 1–99%, a return, a write-off
// or a rejection has none; a rejection needs the message to the store. It answers the request as it is now.
func (s *Service) Decide(ctx context.Context, id int64, approve bool, in models.GoodsRequestDecision, user int64) (models.Markdown, error) {
	in.Message = strings.TrimSpace(in.Message)
	if id <= 0 || user <= 0 || utf8.RuneCountInString(in.Message) > maxMessage || (!approve && (in.Message == "" || in.Discount != nil)) ||
		(in.Discount != nil && (*in.Discount < 1 || *in.Discount > 99)) {
		return models.Markdown{}, services.ErrInvalid
	}
	v, e := s.storage.Markdown(ctx, id, s.timezone)
	if e != nil {
		return v, services.PersonnelError(e)
	}
	if approve && (v.Kind == models.RequestMarkdown) != (in.Discount != nil) {
		return models.Markdown{}, services.ErrInvalid
	}
	if e = s.storage.DecideGoodsRequest(ctx, id, approve, in.Discount, in.Message, user, s.timezone); e != nil {
		return models.Markdown{}, services.PersonnelError(e)
	}
	v, e = s.storage.Markdown(ctx, id, s.timezone)
	return v, services.PersonnelError(e)
}

// Revoke cancels the approval of a request (automatic or by the office): it is pending again and waits for the office.
func (s *Service) Revoke(ctx context.Context, id, user int64) (models.Markdown, error) {
	if id <= 0 || user <= 0 {
		return models.Markdown{}, services.ErrInvalid
	}
	if e := s.storage.RevokeGoodsRequest(ctx, id, user, s.timezone); e != nil {
		return models.Markdown{}, services.PersonnelError(e)
	}
	v, e := s.storage.Markdown(ctx, id, s.timezone)
	return v, services.PersonnelError(e)
}

// Check marks a markdown approved automatically as checked by the office.
func (s *Service) Check(ctx context.Context, id, user int64) (models.Markdown, error) {
	if id <= 0 || user <= 0 {
		return models.Markdown{}, services.ErrInvalid
	}
	if e := s.storage.CheckGoodsRequest(ctx, id, user, s.timezone); e != nil {
		return models.Markdown{}, services.PersonnelError(e)
	}
	v, e := s.storage.Markdown(ctx, id, s.timezone)
	return v, services.PersonnelError(e)
}
