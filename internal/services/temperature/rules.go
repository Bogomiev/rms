package temperature

import (
	"fmt"
	"math"

	"rms/internal/domain/models"
)

// The day of a store: the morning check is due an hour after the opening, the evening one goes from an hour before the
// closing to 15 minutes after it; a unit out of its mode is controlled every 30 minutes till the closing.
const (
	morningTime  = 60
	eveningTime  = 60
	eveningGrace = 15
	controlEvery = 30
	lastMinute   = 24*60 - 1
	minValue     = -60
	maxValue     = 45
)

func minutes(v string) int {
	var h, m int
	if _, err := fmt.Sscanf(v, "%d:%d", &h, &m); err != nil {
		return 0
	}
	return h*60 + m
}
func clock(m int) string { return fmt.Sprintf("%02d:%02d", m/60, m%60) }

// at is the minutes of the day of a stamp YYYY-MM-DDTHH:MM…
func at(stamp string) int { return minutes(stamp[11:16]) }

type window struct{ from, due int }

func windows(opens, closes string) (morning, evening window) {
	o, c := minutes(opens), minutes(closes)
	evening = window{max(c-eveningTime, o), min(c+eveningGrace, lastMinute)}
	return window{o, min(o+morningTime, max(evening.from, o))}, evening
}

// State judges a temperature by the mode of the unit. The alarm begins at the upper threshold itself and below the lower one.
func State(m models.TemperatureMode, v float64) string {
	switch {
	case m.AlarmLo != nil && v < *m.AlarmLo || m.AlarmHi != nil && v >= *m.AlarmHi:
		return models.TemperatureCrit
	case v < m.Lo || v > m.Hi:
		return models.TemperatureWarn
	}
	return models.TemperatureOK
}

func validValue(v *float64) bool {
	return v != nil && *v >= minValue && *v <= maxValue && math.Abs(*v*10-math.Round(*v*10)) < 1e-6
}

// moment is the day a journal is shown for and the minutes passed on it (a past day has passed as a whole).
type moment struct {
	day string
	now int
}

// Problem is the unit out of order by its readings, in order of time: they end with the ones since the last norm. nil — the
// last reading shows the norm or there are none.
func Problem(list []models.TemperatureReading, m moment, closes string) *models.TemperatureProblem {
	if len(list) == 0 || list[len(list)-1].State == models.TemperatureOK {
		return nil
	}
	first := len(list) - 1
	for first > 0 && list[first-1].State != models.TemperatureOK {
		first--
	}
	list = list[first:]
	last := list[len(list)-1]
	p := &models.TemperatureProblem{Off: last.State == models.TemperatureOff, Crit: last.State == models.TemperatureCrit, Value: last.Value, At: last.At, Since: list[0].At}
	crit := 0
	for i := len(list) - 1; i >= 0; i-- {
		p.Reported = p.Reported || list[i].Reported
		if crit == len(list)-1-i && list[i].State == models.TemperatureCrit && list[i].At[:10] == m.day {
			crit++
		}
	}
	if p.Stale = last.At[:10] < m.day; p.Stale {
		return p
	}
	p.Restarted, p.Failed = crit > 0, crit > 1
	if p.Off || closes == "" {
		return p
	}
	if due, end := at(last.At)+controlEvery, minutes(closes); due <= end {
		p.Due, p.Late = clock(due), min(m.now, end) > due
	}
	return p
}

// needsReport: the territorial manager must be told of a unit whose restart did not help — once, and only while there is no
// request for it. A unit that does not work goes to the technical service by itself.
func needsReport(was *models.TemperatureProblem, state string) bool {
	if was != nil && was.Reported {
		return false
	}
	return state == models.TemperatureCrit && was != nil && was.Restarted
}

// slot tells the state of a slot. begun — the journal is kept since that day: earlier nothing counts as missed.
func slot(name string, s models.TemperatureStore, c *models.TemperatureCheck, m moment, today, begun bool) models.TemperatureSlot {
	morning, evening := windows(s.Opens, s.Closes)
	w := morning
	if name == models.TemperatureEvening {
		w = evening
	}
	v := models.TemperatureSlot{From: clock(w.from), Due: clock(w.due)}
	if c != nil {
		v.State, v.Due, v.At, v.FixedAt, v.Employee, v.Room = "done", c.Due[11:16], c.At, c.FixedAt, c.Employee, c.Room
		if over := at(c.At) - at(c.Due); over > 0 {
			v.State, v.Minutes = "late", over
		}
		v.Fix = today && m.now <= at(c.Due)
		return v
	}
	if today {
		v.Fill = m.now >= evening.from
		if name == models.TemperatureMorning {
			v.Fill = !v.Fill
		}
	}
	switch {
	case m.now < w.from:
		v.State = "ahead"
	case m.now <= w.due:
		v.State = "open"
	case begun:
		v.State = "missed"
	default:
		v.State = "none"
	}
	return v
}

func notMeasured(s models.TemperatureStore, day string) string {
	switch {
	case s.Units == 0 || s.Cold > 0 && s.ColdDay > day:
		return "no_units"
	case s.Cold == 0:
		return "no_cold"
	case s.DayOff:
		return "day_off"
	case s.Opens == "" || s.Closes == "":
		return "no_hours"
	}
	return ""
}
