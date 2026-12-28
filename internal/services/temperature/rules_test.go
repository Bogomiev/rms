package temperature

import (
	"testing"

	"rms/internal/domain/models"
)

func f(v float64) *float64 { return &v }

func TestState(t *testing.T) {
	cool := models.TemperatureMode{Set: 2, Lo: 0, Hi: 4, AlarmLo: f(-2), AlarmHi: f(6)}
	frozen := models.TemperatureMode{Set: -20, Lo: -22, Hi: -18, AlarmHi: f(-15)}
	for _, c := range []struct {
		m    models.TemperatureMode
		v    float64
		want string
	}{{cool, 0, "ok"}, {cool, 4, "ok"}, {cool, 4.1, "warn"}, {cool, 5.9, "warn"}, {cool, 6, "crit"}, {cool, -2, "warn"}, {cool, -2.1, "crit"},
		{frozen, -40, "warn"}, {frozen, -15.1, "warn"}, {frozen, -15, "crit"}} {
		if got := State(c.m, c.v); got != c.want {
			t.Errorf("%v at %v: %s, want %s", c.m, c.v, got, c.want)
		}
	}
}

func TestWindows(t *testing.T) {
	for _, c := range []struct {
		opens, closes    string
		morning, evening window
	}{
		{"10:00", "22:00", window{600, 660}, window{1260, 1335}},
		// The evening check ends with the day; a short day gives the morning one no time after the evening begins.
		{"09:00", "23:59", window{540, 600}, window{1379, 1439}},
		{"10:00", "11:30", window{600, 630}, window{630, 705}},
		{"10:00", "10:30", window{600, 600}, window{600, 645}},
	} {
		if m, e := windows(c.opens, c.closes); m != c.morning || e != c.evening {
			t.Errorf("%s–%s: %v %v", c.opens, c.closes, m, e)
		}
	}
}

func TestProblem(t *testing.T) {
	r := func(at, state string, reported bool) models.TemperatureReading {
		return models.TemperatureReading{At: at, State: state, Reported: reported}
	}
	today := func(now string) moment { return moment{"2026-12-14", minutes(now)} }
	if p := Problem(nil, today("12:00"), "22:00"); p != nil {
		t.Errorf("no readings: %+v", p)
	}
	if p := Problem([]models.TemperatureReading{r("2026-12-14T10:20:00", "crit", false), r("2026-12-14T10:50:00", "ok", false)}, today("12:00"), "22:00"); p != nil {
		t.Errorf("back to the norm: %+v", p)
	}
	one := []models.TemperatureReading{r("2026-12-14T10:20:00", "ok", false), r("2026-12-14T10:30:00", "crit", false)}
	if p := Problem(one, today("11:00"), "22:00"); !p.Crit || !p.Restarted || p.Failed || p.Late || p.Due != "11:00" || p.Since != "2026-12-14T10:30:00" {
		t.Errorf("restarted: %+v", p)
	}
	if p := Problem(one, today("11:01"), "22:00"); !p.Late {
		t.Errorf("the control is missed: %+v", p)
	}
	two := append(one, r("2026-12-14T11:00:00", "crit", true))
	if p := Problem(two, today("11:10"), "22:00"); !p.Failed || !p.Reported || p.Due != "11:30" || p.Since != "2026-12-14T10:30:00" {
		t.Errorf("the restart did not help: %+v", p)
	}
	// No control after the closing, for a unit that does not work, and for one not measured today yet.
	if p := Problem([]models.TemperatureReading{r("2026-12-14T21:40:00", "warn", false)}, today("22:30"), "22:00"); p.Due != "" || p.Late || p.Crit {
		t.Errorf("after the closing: %+v", p)
	}
	if p := Problem([]models.TemperatureReading{r("2026-12-14T10:40:00", "off", true)}, today("15:00"), "22:00"); !p.Off || p.Due != "" || p.Late {
		t.Errorf("off: %+v", p)
	}
	if p := Problem([]models.TemperatureReading{r("2026-12-12T10:40:00", "crit", false)}, today("15:00"), "22:00"); !p.Stale || p.Restarted || p.Due != "" {
		t.Errorf("not measured today: %+v", p)
	}
}

func TestNeedsReport(t *testing.T) {
	restarted := &models.TemperatureProblem{Crit: true, Restarted: true}
	told := &models.TemperatureProblem{Crit: true, Restarted: true, Reported: true}
	for _, c := range []struct {
		was   *models.TemperatureProblem
		state string
		want  bool
	}{{nil, "crit", false}, {nil, "off", false}, {restarted, "crit", true}, {restarted, "warn", false}, {restarted, "off", false}, {told, "crit", false}, {told, "off", false}} {
		if got := needsReport(c.was, c.state); got != c.want {
			t.Errorf("%+v then %s: %v", c.was, c.state, got)
		}
	}
}
