package httpapp

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	hdlr "rms/internal/app/http/handler"
	"rms/internal/token"
)

// equipmentAuth accepts every session: the test checks the admin role alone.
type equipmentAuth struct{ hdlr.AuthService }

func (equipmentAuth) ValidateAccess(context.Context, *token.UserClaims) error { return nil }

// appRoles gives user 3 the applications of its roles; the others have none.
type appRoles struct {
	hdlr.RoleService
	apps []string
}

func (r appRoles) HasApp(_ context.Context, user int64, app string) (bool, error) {
	return user == 3 && slices.Contains(r.apps, app), nil
}

// The equipment (storage groups, equipment types and models, units in the stores) and the sales plans are for
// admins and the roles given the application: a signed-in user without it (a manager, a store employee) is refused,
// an anonymous request is not signed in.
func TestEquipmentIsForAdminsOnly(t *testing.T) {
	maker := token.NewJWTMaker("key")
	a := New(Config{}, Dependencies{Logger: slog.New(slog.NewTextHandler(io.Discard, nil)), Tokens: maker, Auth: equipmentAuth{}, Roles: appRoles{apps: []string{"equipment", "territory"}}})
	access, claims, err := maker.CreateToken(2, "manager", false, time.Minute, token.Access, "session")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ method, path string }{
		{"GET", "/storage_groups/"}, {"POST", "/storage_groups/"}, {"PUT", "/storage_groups/1"}, {"DELETE", "/storage_groups/1"},
		{"GET", "/storage_groups/products"}, {"PUT", "/storage_groups/products"},
		{"GET", "/equipment_types/"}, {"POST", "/equipment_types/"}, {"PUT", "/equipment_types/1"}, {"DELETE", "/equipment_types/1"},
		{"GET", "/equipment_models/"}, {"POST", "/equipment_models/"}, {"PUT", "/equipment_models/1"}, {"DELETE", "/equipment_models/1"},
		{"GET", "/store_equipment/?store_id=00000000-0000-0000-0000-000000000001"}, {"GET", "/store_equipment/stores"},
		{"POST", "/store_equipment/"}, {"PUT", "/store_equipment/layout"}, {"PUT", "/store_equipment/1"}, {"DELETE", "/store_equipment/1"},
		{"GET", "/temperatures/"}, {"GET", "/temperatures/stores/00000000-0000-0000-0000-000000000001"}, {"GET", "/temperatures/units/1"},
		{"GET", "/equipment_requests/"}, {"GET", "/equipment_requests/1"}, {"PUT", "/equipment_requests/1/assign"}, {"POST", "/equipment_requests/contractors"},
		{"GET", "/equipment_requests/service"}, {"PUT", "/equipment_requests/service/1"}, {"GET", "/equipment_requests/service/units/1"},
		{"GET", "/admin/executors/"}, {"PUT", "/admin/executors/technicians/1"}, {"POST", "/admin/executors/technicians"}, {"POST", "/admin/executors/pickers"}, {"PUT", "/admin/executors/pickers/1"},
		{"GET", "/request_rules/"}, {"PUT", "/request_rules/mode"}, {"PUT", "/request_rules/discounts"}, {"POST", "/request_rules/reasons"}, {"POST", "/request_rules/rules"},
		{"DELETE", "/request_rules/rules/1"}, {"GET", "/goods_requests/1/rule"},
		{"GET", "/sales_plans/?year=2026"}, {"GET", "/sales_plans/log?year=2026"}, {"POST", "/sales_plans/import"}, {"PUT", "/sales_plans/plan"},
	} {
		for _, signedIn := range []bool{false, true} {
			r := httptest.NewRequest(tc.method, tc.path, strings.NewReader("{}"))
			want := http.StatusUnauthorized
			if signedIn {
				r.AddCookie(&http.Cookie{Name: "access_token", Value: access})
				r.Header.Set("X-CSRF-Token", claims.CSRFToken)
				want = http.StatusForbidden
			}
			w := httptest.NewRecorder()
			a.hTTPServer.Handler.ServeHTTP(w, r)
			if w.Code != want {
				t.Errorf("%s %s signed in %v: %d %s", tc.method, tc.path, signedIn, w.Code, w.Body.String())
			}
		}
	}
	// A user whose role gives «Оборудование» and «АРМ ТУ» passes the check of the access to them, not to «Планы продаж».
	given, givenClaims, err := maker.CreateToken(3, "tu", false, time.Minute, token.Access, "session")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		path string
		open bool
	}{{"/equipment_types/", true}, {"/store_equipment/stores", true}, {"/sales/stores", true}, {"/sales_plans/?year=2026", false}} {
		r := httptest.NewRequest("GET", tc.path, nil)
		r.AddCookie(&http.Cookie{Name: "access_token", Value: given})
		r.Header.Set("X-CSRF-Token", givenClaims.CSRFToken)
		w := httptest.NewRecorder()
		a.hTTPServer.Handler.ServeHTTP(w, r)
		if refused := w.Code == http.StatusForbidden || w.Code == http.StatusUnauthorized; refused == tc.open {
			t.Errorf("%s with the apps of the role: %d", tc.path, w.Code)
		}
	}
	// The dashboard widget of a store needs a signed-in user.
	w := httptest.NewRecorder()
	a.hTTPServer.Handler.ServeHTTP(w, httptest.NewRequest("GET", "/sales/store?store_id=00000000-0000-0000-0000-000000000001", nil))
	if w.Code != http.StatusUnauthorized {
		t.Errorf("sales of a store without signing in: %d", w.Code)
	}
}
