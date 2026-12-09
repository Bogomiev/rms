package postgres

import (
	"context"
	"errors"
	"testing"
	"time"

	"rms/internal/storage"
)

// The monitoring gives a store its hours of the day (a special day overrides them), its region and manager, the time of
// its first receipt; an archived store is left out. The card: the date of the status, the format, the owner, the hours
// of the week and the special days from today on. The sales by hour: the receipts of every hour and the usual share.
func TestStoreMonitorHours(t *testing.T) {
	s := authTestStorage(t)
	ctx := context.Background()
	now := time.Now().UTC()
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	weekday := (int(today.Weekday()) + 6) % 7
	// The hours with today working 10:00–22:00 (the other days off).
	days := make([]string, 7)
	for i := range days {
		days[i] = "null"
	}
	days[weekday] = `["10:00","22:00"]`
	hoursJSON := "[" + days[0] + "," + days[1] + "," + days[2] + "," + days[3] + "," + days[4] + "," + days[5] + "," + days[6] + "]"
	const open, special, archived = "00000000-0000-0000-0000-0000000000f1", "00000000-0000-0000-0000-0000000000f2", "00000000-0000-0000-0000-0000000000f3"
	var tu int64
	if err := s.db.QueryRow(`INSERT INTO users(name,user_token,password) VALUES('Белова Анна','tu-hours','x') RETURNING id`).Scan(&tu); err != nil {
		t.Fatal(err)
	}
	for _, q := range []struct {
		sql  string
		args []any
	}{
		{`INSERT INTO store_owners(name,legal_entity,franchise) VALUES('Часы-Партнёр','ООО «Часы»',true)`, nil},
		{`INSERT INTO stores(id,code,name,address,hours,tu_user_id,region_id,format,status_date,owner_id) VALUES($1,'10081','81_Часы','',$2::jsonb,$3,(SELECT id FROM regions WHERE name='Москва'),'dobro','2026-03-01',(SELECT id FROM store_owners WHERE name='Часы-Партнёр'))`, []any{open, hoursJSON, tu}},
		{`INSERT INTO stores(id,code,name,address,hours) VALUES($1,'10082','82_Особый','',$2::jsonb)`, []any{special, hoursJSON}},
		{`INSERT INTO stores(id,code,name,address,status) VALUES($1,'10083','83_Архив','','arch')`, []any{archived}},
		{`INSERT INTO store_special_days(store_id,day,is_open,opens,closes,reason) VALUES($1,$2::date,true,'12:00','18:00','Инвентаризация')`, []any{special, today.Format(time.DateOnly)}},
		// The card shows the special days from today on: yesterday is left out.
		{`INSERT INTO store_special_days(store_id,day,is_open,reason) VALUES($1,$2::date,false,'Санитарный день'),($1,$3::date,false,'Прошёл')`, []any{special, today.AddDate(0, 0, 5).Format(time.DateOnly), today.AddDate(0, 0, -1).Format(time.DateOnly)}},
		{`INSERT INTO receipts(id,store_id,date,number_items,amount) VALUES(gen_random_uuid(),$1,$2,1,100),(gen_random_uuid(),$1,$3,1,300)`,
			[]any{open, today.Add(time.Minute).Format("2006-01-02 15:04:05"), today.Add(61 * time.Minute).Format("2006-01-02 15:04:05")}},
		// The usual hours: three days before, all at 00:xx and 01:xx — a quarter and three quarters.
		{`INSERT INTO receipts(id,store_id,date,number_items,amount) SELECT gen_random_uuid(),$1,$2::timestamp-(n||' days')::interval,1,100 FROM generate_series(1,3) n`,
			[]any{open, today.Add(time.Minute).Format("2006-01-02 15:04:05")}},
		{`INSERT INTO receipts(id,store_id,date,number_items,amount) SELECT gen_random_uuid(),$1,$2::timestamp-(n||' days')::interval,1,300 FROM generate_series(1,3) n`,
			[]any{open, today.Add(61 * time.Minute).Format("2006-01-02 15:04:05")}},
	} {
		if _, err := s.db.Exec(q.sql, q.args...); err != nil {
			t.Fatal(err)
		}
	}
	v, err := s.StoreMonitor(ctx, "UTC", "today")
	if err != nil {
		t.Fatal(err)
	}
	found := map[string]bool{}
	for _, x := range v.Stores {
		found[x.StoreID] = true
		switch x.StoreID {
		case open:
			if x.Opens != "10:00" || x.Closes != "22:00" || x.DayOff || x.Special != "" || x.Region != "Москва" || x.TU != "Белова Анна" || x.FirstReceipt != "00:01" || x.Status != "on" {
				t.Fatalf("open store: %+v", x)
			}
			if x.Format != "dobro" || x.StatusDate != "2026-03-01" || x.Owner != "Часы-Партнёр" || x.LegalEntity != "ООО «Часы»" || !x.Franchise ||
				x.Hours == nil || x.Hours[weekday] == nil || x.Hours[weekday][0] != "10:00" || x.Hours[(weekday+1)%7] != nil || len(x.SpecialDays) != 0 {
				t.Fatalf("open store card: %+v", x)
			}
		case special:
			if x.Opens != "12:00" || x.Closes != "18:00" || x.Special != "Инвентаризация" || x.DayOff {
				t.Fatalf("special day: %+v", x)
			}
			if len(x.SpecialDays) != 2 || x.SpecialDays[0].Reason != "Инвентаризация" || !x.SpecialDays[0].Open || x.SpecialDays[0].Opens != "12:00" ||
				x.SpecialDays[1].Reason != "Санитарный день" || x.SpecialDays[1].Open || x.Owner != "" || x.Format != "" {
				t.Fatalf("special days: %+v", x.SpecialDays)
			}
		}
	}
	if !found[open] || !found[special] || found[archived] {
		t.Fatalf("stores: %v", found)
	}

	h, err := s.StoreHoursSales(ctx, open, today.Format(time.DateOnly))
	if err != nil || len(h.Hours) != 24 {
		t.Fatalf("hours: %+v %v", h, err)
	}
	if h.Hours[0].Fact != 100 || h.Hours[1].Fact != 300 || h.Hours[0].Usual != 0.25 || h.Hours[1].Usual != 0.75 || h.Hours[5].Fact != 0 {
		t.Fatalf("hours: %+v", h.Hours[:3])
	}
	if _, err := s.StoreHoursSales(ctx, "00000000-0000-0000-0000-0000000000ff", today.Format(time.DateOnly)); !errors.Is(err, storage.ErrNotFound) {
		t.Fatalf("unknown store: %v", err)
	}
}
