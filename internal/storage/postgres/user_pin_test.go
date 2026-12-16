package postgres

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"testing"

	"rms/internal/domain/models"
	"rms/internal/lib/pinbox"
	"rms/internal/services/user"
	"rms/internal/storage"
)

// The administration sees the PIN it set and regenerates a token with a PIN; a PIN set before is unknown.
func TestUserPIN(t *testing.T) {
	s := authTestStorage(t)
	ctx := context.Background()
	svc := user.New(slog.New(slog.NewTextHandler(io.Discard, nil)), s).WithPins(pinbox.New("key"))
	old, err := s.AddUserWithPosition(ctx, models.UserInput{Name: "Старый", UserToken: "old", Password: "hash"})
	if err != nil {
		t.Fatal(err)
	}
	if pin, err := svc.UserPIN(ctx, old); err != nil || pin != "" {
		t.Fatal("unknown PIN", pin, err)
	}
	id, err := svc.AddUser(ctx, models.UserInput{Name: "Новый", UserToken: "new", Password: "01234"})
	if err != nil {
		t.Fatal(err)
	}
	if pin, err := svc.UserPIN(ctx, id); err != nil || pin != "01234" {
		t.Fatal("set PIN", pin, err)
	}
	// Saving without a PIN keeps it, a new PIN replaces it.
	if err = svc.SaveUser(ctx, id, models.UserInput{Name: "Новый", UserToken: "new"}); err != nil {
		t.Fatal(err)
	}
	if pin, _ := svc.UserPIN(ctx, id); pin != "01234" {
		t.Fatal("kept PIN", pin)
	}
	if err = svc.SaveUser(ctx, id, models.UserInput{Name: "Новый", UserToken: "new", Password: "55555"}); err != nil {
		t.Fatal(err)
	}
	if pin, _ := svc.UserPIN(ctx, id); pin != "55555" {
		t.Fatal("new PIN", pin)
	}
	c, err := svc.RegenerateCredentials(ctx, id, true, true)
	if err != nil || len(c.UserToken) != 32 || len(c.PIN) != 5 {
		t.Fatal(c, err)
	}
	// Only the PIN: the token stays and is returned with the new PIN; only the token: the PIN stays.
	p, err := svc.RegenerateCredentials(ctx, id, false, true)
	if err != nil || p.UserToken != c.UserToken || len(p.PIN) != 5 {
		t.Fatal("new PIN", p, err)
	}
	k, err := svc.RegenerateCredentials(ctx, id, true, false)
	if err != nil || k.PIN != p.PIN || len(k.UserToken) != 32 || k.UserToken == c.UserToken {
		t.Fatal("new token", k, err)
	}
	c = k
	if _, err = svc.RegenerateCredentials(ctx, id, false, false); err == nil {
		t.Fatal("regenerated nothing")
	}
	if pin, _ := svc.UserPIN(ctx, id); pin != c.PIN {
		t.Fatal("regenerated PIN", pin, c.PIN)
	}
	if u, err := s.UserByID(ctx, id); err != nil || u.UserToken != c.UserToken {
		t.Fatal(u.UserToken, err)
	}
	// Another signing key: the PIN is unknown, not an error.
	if pin, err := user.New(slog.New(slog.NewTextHandler(io.Discard, nil)), s).WithPins(pinbox.New("other")).UserPIN(ctx, id); err != nil || pin != "" {
		t.Fatal("other key", pin, err)
	}
	if _, err = s.UserPinSecret(ctx, 1<<40); !errors.Is(err, storage.ErrNotFound) {
		t.Fatal(err)
	}
	if _, err = svc.RegenerateCredentials(ctx, 1<<40, true, true); err == nil {
		t.Fatal("regenerated a missing user")
	}
}
