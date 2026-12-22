// Package goodsrequest is the block «Заявки» of «АРМ товароведа»: the requests of the stores for approval — markdowns,
// returns and write-offs (kept in markdowns). The office approves a pending request (a markdown — with a discount) or
// rejects it with a message to the store, marks a markdown approved automatically (nobody decided in time) checked and
// cancels an approval (the request is pending again).
package goodsrequest

import (
	"context"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"rms/internal/domain/models"
	"rms/internal/services"
	"rms/internal/services/markdown"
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
	HoldGoodsRequest(context.Context, int64, int64, string) error
	SearchGoodsRequests(context.Context, int64, string, int, string) ([]models.Markdown, error)
	SearchStoreReturns(context.Context, string, int, string) ([]models.StoreReturn, error)
	GoodsRequestSettings(context.Context, int64) (*models.RequestSettings, error)
	SetGoodsRequestSettings(context.Context, int64, models.RequestSettings) error
}

// The list holds the active requests and those changed in the last days: listDays at least, maxDays at most (the
// office shows the finished ones of up to 90 days).
const listDays, maxDays, maxMessage = 30, 90, 1000

// The search by a number finds searchLimit requests at most; a part of the number of a document has minDocument
// characters at least.
const searchLimit, minDocument, maxQuery = 100, 3, 100

// The days of the finished requests a user chooses; the stores they show; the favourite stores at most.
var (
	depths       = []int{1, 3, 7, 14, 30, 90}
	scopePattern = regexp.MustCompile(`^(|my|fav|none|all|m[1-9]\d{0,17})$`)
)

const maxFavorites = 1000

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
	return withAutoAt(v), services.PersonnelError(e)
}

// withAutoAt tells the office when RMS approves the pending markdowns automatically: those of a store nobody decided,
// markdown.AutoApproveAfter after they were sent, unless the office took them over (manual).
func withAutoAt(list []models.Markdown) []models.Markdown {
	const moment = "2006-01-02T15:04:05"
	for i := range list {
		v := &list[i]
		if v.Status != "pending" || v.Kind != models.RequestMarkdown || v.Manual {
			continue
		}
		if at, err := time.Parse(moment, v.StatusAt); err == nil {
			v.AutoAt = at.Add(markdown.AutoApproveAfter).Format(moment)
		}
	}
	return list
}

// request is a request as it is now, for the answer of an action.
func (s *Service) request(ctx context.Context, id int64) (models.Markdown, error) {
	v, e := s.storage.Markdown(ctx, id, s.timezone)
	return withAutoAt([]models.Markdown{v})[0], services.PersonnelError(e)
}

// Search finds the requests and the returns by the number of a request or a part of the number of a document (with
// hyphens or without), however old: the lists keep the finished ones of the last days only.
func (s *Service) Search(ctx context.Context, query string) (models.RequestSearch, error) {
	out := models.RequestSearch{Requests: []models.Markdown{}, Returns: []models.StoreReturn{}}
	query = strings.TrimSpace(query)
	if utf8.RuneCountInString(query) > maxQuery {
		return out, services.ErrInvalid
	}
	id, _ := strconv.ParseInt(query, 10, 64)
	id = max(id, 0)
	document := strings.ToLower(strings.ReplaceAll(query, "-", ""))
	if utf8.RuneCountInString(document) < minDocument {
		document = ""
	}
	if id == 0 && document == "" {
		return out, nil
	}
	requests, e := s.storage.SearchGoodsRequests(ctx, id, document, searchLimit, s.timezone)
	if e != nil {
		return out, services.PersonnelError(e)
	}
	out.Requests = withAutoAt(requests)
	if document != "" {
		if out.Returns, e = s.storage.SearchStoreReturns(ctx, document, searchLimit, s.timezone); e != nil {
			return out, services.PersonnelError(e)
		}
	}
	return out, nil
}

// SetSettings replaces the settings of a user in «Заявки».
func (s *Service) SetSettings(ctx context.Context, user int64, in models.RequestSettings) error {
	if user <= 0 || !scopePattern.MatchString(in.Scope) || !slices.Contains(depths, in.Depth) || len(in.Favorites) > maxFavorites {
		return services.ErrInvalid
	}
	favorites := make([]string, 0, len(in.Favorites))
	for _, v := range in.Favorites {
		id, err := uuid.Parse(v)
		if err != nil || id == uuid.Nil {
			return services.ErrInvalid
		}
		if !slices.Contains(favorites, id.String()) {
			favorites = append(favorites, id.String())
		}
	}
	in.Favorites = favorites
	return services.PersonnelError(s.storage.SetGoodsRequestSettings(ctx, user, in))
}

// Stores gives the stores with their managers, the managers of the department and the user asking with their settings.
func (s *Service) Stores(ctx context.Context, me int64) (models.RequestStores, error) {
	stores, managers, e := s.storage.GoodsRequestStores(ctx)
	if e != nil {
		return models.RequestStores{}, services.PersonnelError(e)
	}
	settings, e := s.storage.GoodsRequestSettings(ctx, me)
	if e != nil {
		return models.RequestStores{}, services.PersonnelError(e)
	}
	return models.RequestStores{Stores: stores, Managers: managers, Me: me, Settings: settings}, nil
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
	return s.request(ctx, id)
}

// Hold stops the automatic approval of a pending markdown: the office decides it.
func (s *Service) Hold(ctx context.Context, id, user int64) (models.Markdown, error) {
	if id <= 0 || user <= 0 {
		return models.Markdown{}, services.ErrInvalid
	}
	if e := s.storage.HoldGoodsRequest(ctx, id, user, s.timezone); e != nil {
		return models.Markdown{}, services.PersonnelError(e)
	}
	return s.request(ctx, id)
}

// Revoke cancels the approval of a request (automatic or by the office): it is pending again and waits for the office.
func (s *Service) Revoke(ctx context.Context, id, user int64) (models.Markdown, error) {
	if id <= 0 || user <= 0 {
		return models.Markdown{}, services.ErrInvalid
	}
	if e := s.storage.RevokeGoodsRequest(ctx, id, user, s.timezone); e != nil {
		return models.Markdown{}, services.PersonnelError(e)
	}
	return s.request(ctx, id)
}

// Check marks a markdown approved automatically as checked by the office.
func (s *Service) Check(ctx context.Context, id, user int64) (models.Markdown, error) {
	if id <= 0 || user <= 0 {
		return models.Markdown{}, services.ErrInvalid
	}
	if e := s.storage.CheckGoodsRequest(ctx, id, user, s.timezone); e != nil {
		return models.Markdown{}, services.PersonnelError(e)
	}
	return s.request(ctx, id)
}
