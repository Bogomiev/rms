package postgres

import (
	"context"
	"slices"
	"testing"

	"rms/internal/domain/models"
)

// A role opens the applications given to it: the user of a position with the role gets them at login and passes the
// checks; the migrations give «Стопперы» to the manager role, as it was before, and make it marketing «Маркетинг».
func TestRoleApps(t *testing.T) {
	s := authTestStorage(t)
	ctx := context.Background()

	var marketing models.Role
	roles, err := s.Roles(ctx, models.UserPage{Limit: 100})
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range roles {
		if r.Name == "marketing" {
			marketing = r
		}
	}
	if marketing.ID == 0 || !slices.Equal(marketing.Apps, []string{"stoppers"}) || marketing.Title != "Маркетинг" {
		t.Fatalf("marketing role: %+v", marketing)
	}

	apps := []string{models.AppTerritory, models.AppEquipment}
	id, err := s.AddRole(ctx, models.RoleInput{Name: "territory", Title: "Территориальный управляющий", Description: "Группа магазинов", Apps: &apps})
	if err != nil {
		t.Fatal(err)
	}
	pos, err := s.AddPosition(ctx, models.PositionInput{Name: "ТУ", RoleIDs: []int64{id}})
	if err != nil {
		t.Fatal(err)
	}
	var user int64
	if err = s.db.QueryRow(`INSERT INTO users(name,user_token,password,position) VALUES('ТУ','tu-apps','x',$1) RETURNING id`, pos).Scan(&user); err != nil {
		t.Fatal(err)
	}
	has := func(app string) bool {
		ok, err := s.UserHasApp(ctx, user, app)
		if err != nil {
			t.Fatal(err)
		}
		return ok
	}
	if !has(models.AppTerritory) || !has(models.AppEquipment) || has(models.AppSalesPlans) || has(models.AppStoppers) {
		t.Fatal("apps of the user")
	}
	if ok, err := s.StopperManager(ctx, user); err != nil || ok {
		t.Fatalf("stoppers without the app: %v %v", ok, err)
	}
	// The login: the roles of the position with their applications.
	details, err := s.UserByID(ctx, user)
	if err != nil || len(details.Roles) != 1 || !slices.Equal(details.Roles[0].Apps, []string{"equipment", "territory"}) || details.Roles[0].Title != "Территориальный управляющий" {
		t.Fatalf("login roles: %+v %v", details.Roles, err)
	}

	// No applications given — kept; given — replaced.
	if err = s.SaveRole(ctx, id, models.RoleInput{Name: "territory", Title: "ТУ"}); err != nil {
		t.Fatal(err)
	}
	if r, _ := s.Role(ctx, id); r.Title != "ТУ" || len(r.Apps) != 2 {
		t.Fatalf("kept: %+v", r)
	}
	stoppers := []string{models.AppStoppers}
	if err = s.SaveRole(ctx, id, models.RoleInput{Name: "territory", Apps: &stoppers}); err != nil {
		t.Fatal(err)
	}
	if has(models.AppTerritory) || !has(models.AppStoppers) {
		t.Fatal("replaced apps")
	}
	if ok, err := s.StopperManager(ctx, user); err != nil || !ok {
		t.Fatalf("stoppers by the app: %v %v", ok, err)
	}
	none := []string{}
	if err = s.SaveRole(ctx, id, models.RoleInput{Name: "territory", Apps: &none}); err != nil {
		t.Fatal(err)
	}
	if r, _ := s.Role(ctx, id); r.Apps == nil || len(r.Apps) != 0 {
		t.Fatalf("no apps: %+v", r)
	}
}
