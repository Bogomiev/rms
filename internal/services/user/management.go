package user

import (
	"context"
	"rms/internal/domain/models"
	lib "rms/internal/lib/password"
	"rms/internal/lib/pinbox"
	"rms/internal/lib/validation"
	"rms/internal/services"
)

type ManagementStorage interface {
	UserByID(context.Context, int64) (models.UserDetails, error)
	AddUserWithPosition(context.Context, models.UserInput) (int64, error)
	SaveUser(context.Context, int64, models.UserInput) error
	DeleteUser(context.Context, int64) error
	UserPinSecret(context.Context, int64) (string, error)
	SetUserCredentials(ctx context.Context, id int64, token, hash, secret string) error
}

func (s *User) UserByID(ctx context.Context, id int64) (models.UserDetails, error) {
	if id <= 0 {
		return models.UserDetails{}, services.ErrInvalid
	}
	v, e := s.usrStorage.UserByID(ctx, id)
	return v, services.PersonnelError(e)
}
func (s *User) prepareUser(in models.UserInput, create bool) (models.UserInput, error) {
	if !services.ValidName(in.Name) || in.Position != nil && *in.Position <= 0 {
		return in, services.ErrInvalid
	}
	pass := in.Password
	if !create && pass == "" {
		pass = "00000" // the PIN is kept
	}
	if len(validation.NewUser(in.UserToken, in.Name, pass, in.IsAdmin)) > 0 {
		return in, services.ErrInvalid
	}
	if in.Password != "" {
		hash, e := lib.HashPassword(in.Password)
		if e != nil {
			return in, e
		}
		if in.PinSecret, e = s.pins.Seal(in.Password); e != nil {
			return in, e
		}
		in.Password = hash
	}
	return in, nil
}
func (s *User) AddUser(ctx context.Context, in models.UserInput) (int64, error) {
	in, e := s.prepareUser(in, true)
	if e != nil {
		return 0, e
	}
	id, e := s.usrStorage.AddUserWithPosition(ctx, in)
	return id, services.PersonnelError(e)
}
func (s *User) SaveUser(ctx context.Context, id int64, in models.UserInput) error {
	if id <= 0 {
		return services.ErrInvalid
	}
	in, e := s.prepareUser(in, false)
	if e != nil {
		return e
	}
	return services.PersonnelError(s.usrStorage.SaveUser(ctx, id, in))
}

// UserPIN returns the PIN of a user set by the administration; "" — unknown (set before the PINs were kept).
func (s *User) UserPIN(ctx context.Context, id int64) (string, error) {
	if id <= 0 {
		return "", services.ErrInvalid
	}
	sealed, e := s.usrStorage.UserPinSecret(ctx, id)
	if e != nil || sealed == "" {
		return "", services.PersonnelError(e)
	}
	pin, e := s.pins.Open(sealed)
	if e != nil {
		return "", nil
	}
	return pin, nil
}

// RegenerateCredentials gives a user a new random token and (or) PIN: the old link or PIN stops working. It returns
// the token and the PIN the user has now, to hand over (the PIN is "" when it is unknown and not regenerated).
func (s *User) RegenerateCredentials(ctx context.Context, id int64, newToken, newPIN bool) (models.UserCredentials, error) {
	if id <= 0 || !newToken && !newPIN {
		return models.UserCredentials{}, services.ErrInvalid
	}
	var out models.UserCredentials
	var hash, sealed string
	var e error
	if newToken {
		if out.UserToken, e = pinbox.NewToken(); e != nil {
			return out, e
		}
	}
	if newPIN {
		if out.PIN, e = pinbox.NewPIN(validation.PINLength); e != nil {
			return out, e
		}
		if hash, e = lib.HashPassword(out.PIN); e != nil {
			return out, e
		}
		if sealed, e = s.pins.Seal(out.PIN); e != nil {
			return out, e
		}
	}
	if e = s.usrStorage.SetUserCredentials(ctx, id, out.UserToken, hash, sealed); e != nil {
		return models.UserCredentials{}, services.PersonnelError(e)
	}
	if !newToken {
		u, e := s.usrStorage.UserByID(ctx, id)
		if e != nil {
			return models.UserCredentials{}, services.PersonnelError(e)
		}
		out.UserToken = u.UserToken
	}
	if !newPIN {
		if out.PIN, e = s.UserPIN(ctx, id); e != nil {
			return models.UserCredentials{}, e
		}
	}
	return out, nil
}
func (s *User) DeleteUser(ctx context.Context, id int64) error {
	if id <= 0 {
		return services.ErrInvalid
	}
	return services.PersonnelError(s.usrStorage.DeleteUser(ctx, id))
}
