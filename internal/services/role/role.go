package role

import (
	"context"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"rms/internal/domain/models"
	"rms/internal/services"
)

type Storage interface {
	Roles(context.Context, models.UserPage) ([]models.Role, error)
	Role(context.Context, int64) (models.Role, error)
	AddRole(context.Context, models.RoleInput) (int64, error)
	SaveRole(context.Context, int64, models.RoleInput) error
	DeleteRole(context.Context, int64) error
	UserHasApp(context.Context, int64, string) (bool, error)
}

const maxTitle, maxDescription = 100, 500

// A code of a role: latin letters, digits and hyphens (the known codes — admin, orders, manager… — among them).
var roleCode = regexp.MustCompile(`^[a-z][a-z0-9-]{1,49}$`)

type Role struct{ storage Storage }

func New(storage Storage) *Role { return &Role{storage: storage} }
func (s *Role) RoleList(ctx context.Context, page models.UserPage) ([]models.Role, error) {
	if !page.Valid() {
		return nil, services.ErrInvalid
	}
	v, e := s.storage.Roles(ctx, page)
	return v, services.PersonnelError(e)
}
func (s *Role) RoleByID(ctx context.Context, id int64) (models.Role, error) {
	if id <= 0 {
		return models.Role{}, services.ErrInvalid
	}
	v, e := s.storage.Role(ctx, id)
	return v, services.PersonnelError(e)
}

// validate checks a role: the code, the title and the description not too long, the applications known and once each.
func validate(in *models.RoleInput) error {
	in.Name, in.Title, in.Description = strings.TrimSpace(in.Name), strings.TrimSpace(in.Title), strings.TrimSpace(in.Description)
	if !roleCode.MatchString(in.Name) || utf8.RuneCountInString(in.Title) > maxTitle || utf8.RuneCountInString(in.Description) > maxDescription {
		return services.ErrInvalid
	}
	if in.Apps != nil {
		seen := map[string]bool{}
		for _, app := range *in.Apps {
			if !slices.Contains(models.RoleApps, app) || seen[app] {
				return services.ErrInvalid
			}
			seen[app] = true
		}
	}
	return nil
}
func (s *Role) AddRole(ctx context.Context, in models.RoleInput) (int64, error) {
	if e := validate(&in); e != nil {
		return 0, e
	}
	id, e := s.storage.AddRole(ctx, in)
	return id, services.PersonnelError(e)
}
func (s *Role) SaveRole(ctx context.Context, id int64, in models.RoleInput) error {
	if id <= 0 {
		return services.ErrInvalid
	}
	if e := validate(&in); e != nil {
		return e
	}
	return services.PersonnelError(s.storage.SaveRole(ctx, id, in))
}

// HasApp reports whether a role of the user opens the application.
func (s *Role) HasApp(ctx context.Context, user int64, app string) (bool, error) {
	if user <= 0 || !slices.Contains(models.RoleApps, app) {
		return false, nil
	}
	ok, e := s.storage.UserHasApp(ctx, user, app)
	return ok, services.PersonnelError(e)
}
func (s *Role) DeleteRole(ctx context.Context, id int64) error {
	if id <= 0 {
		return services.ErrInvalid
	}
	return services.PersonnelError(s.storage.DeleteRole(ctx, id))
}
