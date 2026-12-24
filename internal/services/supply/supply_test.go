package supply

import (
	"testing"

	"rms/internal/domain/models"
)

// A quantity is rounded up to the packs and cut by the limit rounded down; the limit is off for the typical set.
func TestQuantity(t *testing.T) {
	i := models.SupplyItem{Pack: 10, Max: 65}
	for _, v := range []struct {
		in   int
		free bool
		want int
	}{{-5, false, 0}, {0, false, 0}, {1, false, 10}, {60, false, 60}, {61, false, 60}, {500, false, 60}, {500, true, 500}, {501, true, 510}} {
		if got := Quantity(i, v.in, v.free); got != v.want {
			t.Errorf("Quantity(%d,%v)=%d, want %d", v.in, v.free, got, v.want)
		}
	}
	if got := Quantity(models.SupplyItem{Pack: 7}, 1<<40, false); got > maxQuantity || got%7 != 0 {
		t.Errorf("no limit: %d", got)
	}
}

func TestDates(t *testing.T) {
	if v := addMonths("2027-01-31", 1); v != "2027-02-28" {
		t.Error(v)
	}
	if v := addMonths("2026-12-15", 1); v != "2027-01-15" {
		t.Error(v)
	}
	if v := positions(1) + " " + positions(2) + " " + positions(11) + " " + positions(21) + " " + positions(5); v != "1 позиция 2 позиции 11 позиций 21 позиция 5 позиций" {
		t.Error(v)
	}
}

// The tile of a store: the request to fill first, then the shipped one, the one being picked, the sent one; a received
// one only when nothing else is left and for two days.
func TestActual(t *testing.T) {
	today := "2026-12-17"
	received := models.SupplyRequest{ID: 1, Status: 4, From: "2026-12-01", To: "2026-12-01", Dates: [5]string{4: "2026-12-15"}}
	old := models.SupplyRequest{ID: 2, Status: 4, From: "2026-12-01", To: "2026-12-01", Dates: [5]string{4: "2026-12-14"}}
	sent := models.SupplyRequest{ID: 3, Status: 1, From: "2026-11-30", To: "2026-11-30"}
	picking := models.SupplyRequest{ID: 4, Status: 2, From: "2026-12-03", To: "2026-12-03"}
	shipped := models.SupplyRequest{ID: 5, Status: 3, From: "2026-12-04", To: "2026-12-04"}
	fresh := models.SupplyRequest{ID: 6, From: "2026-12-17", To: "2026-12-17"}
	missed := models.SupplyRequest{ID: 7, From: "2026-12-10", To: "2026-12-12"}
	before := models.SupplyRequest{ID: 8, From: "2026-11-10", To: "2026-11-12"}
	gone := models.SupplyRequest{ID: 9, From: "2026-12-10", To: "2026-12-10", Gone: true}
	ids := func(list []models.SupplyRequest) (out []int64) {
		for _, v := range list {
			out = append(out, v.ID)
		}
		return
	}
	got := ids(Actual([]models.SupplyRequest{received, sent, missed, picking, before, gone, shipped, fresh}, today))
	want := []int64{6, 5, 4, 3, 7}
	if len(got) != len(want) {
		t.Fatalf("%v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("%v, want %v", got, want)
		}
	}
	if got = ids(Actual([]models.SupplyRequest{old, received}, today)); len(got) != 1 || got[0] != 1 {
		t.Fatalf("received: %v", got)
	}
	if got = ids(Actual([]models.SupplyRequest{old}, today)); len(got) != 0 {
		t.Fatalf("old: %v", got)
	}
}
