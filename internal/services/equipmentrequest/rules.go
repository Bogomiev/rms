package equipmentrequest

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"rms/internal/domain/models"
)

const (
	stamp  = "2006-01-02T15:04:05"
	minute = "2006-01-02T15:04"
)

// Temp is a temperature for people: «+7,5», «−18».
func Temp(v float64) string {
	sign := ""
	if v > 0 {
		sign = "+"
	} else if v < 0 {
		sign = "−"
	}
	return sign + strings.ReplaceAll(strconv.FormatFloat(math.Abs(v), 'f', -1, 64), ".", ",")
}
func short(day string) string { return day[8:10] + "." + day[5:7] }

// visitText is «сегодня до 18:00», «завтра до 14:00» or «25.12 до 18:00» on the day.
func visitText(visit, day string) string {
	next := ""
	if d, err := time.Parse(time.DateOnly, day); err == nil {
		next = d.AddDate(0, 0, 1).Format(time.DateOnly)
	}
	when := short(visit)
	switch visit[:10] {
	case day:
		when = "сегодня"
	case next:
		when = "завтра"
	}
	return when + " до " + visit[11:16]
}

// Late: the time of the request has passed — the term of the contractor or of the part, the visit of the technician.
func Late(q models.EquipmentRequest, now string) bool {
	switch q.Status {
	case models.EquipmentExt, models.EquipmentPart:
		return q.Due != "" && q.Due < now[:10]
	case models.EquipmentWork:
		return q.Visit != "" && q.Visit[:16] < now[:16]
	}
	return false
}

func note(q *models.EquipmentRequest, at, text, author string, user int64) {
	q.Events = append(q.Events, models.EquipmentEvent{At: at, Text: text, Author: author, UserID: user})
}

// Reading is a reading of the store and what was known of the unit before it. Ask — the store asks for a request with the
// Comment for the technician; Control — the time of the next reading (HH:MM, "" — none today); Fix — it corrects the slot
// handed in.
type Reading struct {
	StoreID string
	UnitID  int64
	Value   *float64
	State   string
	Was     *models.TemperatureProblem
	Ask     bool
	Comment string
	Control string
	Fix     bool
	At      string
	Author  string
	UserID  int64
}

// Measure tells what a reading does to the open request of the unit (nil — there is none): a request is opened for a unit
// that does not work, whose restart did not help or by the word of the store; the norm closes it; after a repair a unit out
// of order again returns it to the technician. false — nothing changes.
func Measure(open *models.EquipmentRequest, r Reading) (models.EquipmentRequest, bool) {
	off := r.State == models.TemperatureOff
	tail := ""
	if r.Comment != "" {
		tail = " Комментарий: " + r.Comment
	}
	value := ""
	if r.Value != nil {
		value = Temp(*r.Value) + " °C"
	}
	if open == nil {
		failed := r.State == models.TemperatureCrit && r.Was != nil && r.Was.Restarted
		if r.State == models.TemperatureOK || !off && !failed && !r.Ask {
			return models.EquipmentRequest{}, false
		}
		q := models.EquipmentRequest{Status: models.EquipmentNew, Off: off, OpenedAt: r.At}
		q.Store.ID, q.Unit.ID = r.StoreID, r.UnitID
		text := "Температура не в норме: " + value + ". Перезапуск не помог."
		switch {
		case r.Ask && off:
			text = "Заявку создал магазин: не работает."
		case r.Ask:
			text = "Заявку создал магазин: " + value + "."
			if failed {
				text += " Перезапуск не помог."
			} else if r.State == models.TemperatureCrit {
				text += " Магазин перезапускает оборудование."
			}
			if r.Control != "" {
				text += " Контрольный замер в " + r.Control + "."
			}
		case off:
			text = "Магазин отметил: не работает."
		}
		note(&q, r.At, text+tail, r.Author, r.UserID)
		return q, true
	}
	q, prefix := *open, "Замер магазина"
	if r.Fix {
		prefix = "Магазин исправил замер"
	}
	text := prefix + ": " + value + "."
	switch {
	case r.State == models.TemperatureOK:
		q.Status, q.ClosedAt = models.EquipmentDone, r.At
		text, tail = prefix+" в норме: "+value+". Заявка закрыта.", ""
	case q.Status == models.EquipmentCheck && (off || r.State == models.TemperatureCrit):
		// The technician who has repaired it goes on; the contractor is out of it.
		q.Status, q.Visit, q.Due, q.Off = models.EquipmentBack, "", "", off
		if q.TechnicianID != nil {
			q.ContractorID = nil
		}
		text = "Замер магазина после ремонта: " + value + "."
		if off {
			text = "Магазин отметил: снова не работает."
		}
	case off && q.Off && r.Comment == "":
		return *open, false
	case off:
		q.Off, text = true, "Магазин отметил: не работает."
	case q.Off:
		q.Off, text = false, "Оборудование заработало, замер магазина: "+value+"."
	}
	note(&q, r.At, text+tail, r.Author, r.UserID)
	return q, true
}

// controlEvery is the minutes from the repair to the reading of the store (as between its controls).
const controlEvery = 30

// Repaired marks the problem of a unit repaired after its last reading: the store measures it in half an hour (not later
// than the closing). now — the minutes passed on the day.
func Repaired(p *models.TemperatureProblem, q *models.EquipmentRequest, day string, now int, closes string) {
	if p == nil || q == nil || q.Status != models.EquipmentCheck || q.RepairedAt <= p.At {
		return
	}
	p.Repaired, p.Restarted, p.Failed, p.Due, p.Late = true, false, false, "", false
	if q.RepairedAt[:10] != day || closes == "" {
		return
	}
	at, end := clock(q.RepairedAt[11:16]), clock(closes)
	if at < end {
		due := min(at+controlEvery, end)
		p.Due, p.Late = fmt.Sprintf("%02d:%02d", due/60, due%60), now > due
	}
}
func clock(v string) int {
	var h, m int
	if _, err := fmt.Sscanf(v, "%d:%d", &h, &m); err != nil {
		return 0
	}
	return h*60 + m
}
