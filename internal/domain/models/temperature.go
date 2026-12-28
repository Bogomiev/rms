package models

// The checks of the temperature of a day: the two slots and the control of the units out of their mode.
const (
	TemperatureMorning = "morning"
	TemperatureEvening = "evening"
	TemperatureControl = "control"
)

// The state of a unit by a reading: ok, warn — out of the allowed range, crit — beyond the alarm threshold, off — it does
// not work.
const (
	TemperatureOK   = "ok"
	TemperatureWarn = "warn"
	TemperatureCrit = "crit"
	TemperatureOff  = "off"
)

// TemperatureReading is a reading of a unit; Value is nil when the unit does not work. Reported — the store told the
// territorial manager. At is YYYY-MM-DDTHH:MM:SS of the timezone of the network.
type TemperatureReading struct {
	UnitID   int64    `json:"-"`
	At       string   `json:"at"`
	Slot     string   `json:"slot"`
	Value    *float64 `json:"value"`
	State    string   `json:"state"`
	Reported bool     `json:"reported"`
	Employee string   `json:"employee"`
}

// TemperatureProblem is a unit out of order: it holds from the first reading out of the mode (Since) till a reading shows
// the norm. Off — it does not work; Crit — beyond the alarm threshold; Value and At — the last reading. Stale — there was
// no reading on the day yet; Restarted — the last reading of the day is critical, so the store has restarted the unit;
// Failed — the restart did not help. Repaired — the technician has repaired it and the store has not measured it since. Due
// is the time of the next control (HH:MM, "" — none today), Late — it is missed.
type TemperatureProblem struct {
	Off       bool     `json:"off"`
	Crit      bool     `json:"crit"`
	Value     *float64 `json:"value"`
	At        string   `json:"at"`
	Since     string   `json:"since"`
	Reported  bool     `json:"reported"`
	Stale     bool     `json:"stale"`
	Restarted bool     `json:"restarted"`
	Failed    bool     `json:"failed"`
	Repaired  bool     `json:"repaired"`
	Due       string   `json:"due"`
	Late      bool     `json:"late"`
}

// TemperatureUnit is a unit with a temperature mode (its own model's or its type's); Name is its name or the name of its
// model. Readings are of the day shown; Request is its open request (of today only).
type TemperatureUnit struct {
	ID       int64                `json:"id"`
	StoreID  string               `json:"store_id"`
	TypeID   int64                `json:"type_id"`
	No       int                  `json:"no"`
	Name     string               `json:"name"`
	Place    string               `json:"place"`
	Mode     TemperatureMode      `json:"mode"`
	Problem  *TemperatureProblem  `json:"problem"`
	Request  *EquipmentRequest    `json:"request"`
	Readings []TemperatureReading `json:"readings"`
}

// TemperatureSlot is a slot of the day. State: ahead (from From), open (till Due), done, late (handed in after Due),
// missed, none (nothing is expected: the journal has not begun). Fill — the store may hand it in now, Fix — correct it.
type TemperatureSlot struct {
	State    string   `json:"state"`
	From     string   `json:"from"`
	Due      string   `json:"due"`
	At       string   `json:"at"`
	Minutes  int      `json:"late_minutes"`
	FixedAt  string   `json:"fixed_at"`
	Employee string   `json:"employee"`
	Room     *float64 `json:"room"`
	Fill     bool     `json:"fill"`
	Fix      bool     `json:"fix"`
}

// TemperatureStore is a store on the day. NA — why nothing is measured: no_units (no equipment is entered), no_cold (none
// is cooled), no_hours (the hours are not set), day_off, "" — it is measured. Off and Alarm count the units that do not
// work and those out of their mode; Last is the last slot handed in.
type TemperatureStore struct {
	ID      string          `json:"id"`
	Code    string          `json:"code"`
	Name    string          `json:"name"`
	Address string          `json:"address"`
	Region  string          `json:"region"`
	TU      string          `json:"tu"`
	Format  string          `json:"format"`
	Opens   string          `json:"opens"`
	Closes  string          `json:"closes"`
	NA      string          `json:"na"`
	Morning TemperatureSlot `json:"morning"`
	Evening TemperatureSlot `json:"evening"`
	Off     int             `json:"off"`
	Alarm   int             `json:"alarm"`
	Last    string          `json:"last"`

	Status  string `json:"-"`
	Testing bool   `json:"-"`
	DayOff  bool   `json:"-"`
	Units   int    `json:"-"`
	Cold    int    `json:"-"`
	ColdDay string `json:"-"` // the day the first cooled unit was entered
}

// TemperatureTime is the moment of an answer: Now (YYYY-MM-DDTHH:MM), Today, the Day shown and the First day to choose.
type TemperatureTime struct {
	Now   string `json:"now"`
	Today string `json:"today"`
	Day   string `json:"day"`
	First string `json:"first"`
}

// TemperatureDay is the journals of all the stores on a day; Problems — the units out of order now (of today only).
// Started is the day of the first check of the network ("" — none yet): before it nothing counts as missed.
type TemperatureDay struct {
	TemperatureTime
	Started  string             `json:"started"`
	Stores   []TemperatureStore `json:"stores"`
	Problems []TemperatureUnit  `json:"problems"`
}

// TemperatureSheet is the journal of a store on a day.
type TemperatureSheet struct {
	TemperatureTime
	Store TemperatureStore  `json:"store"`
	Units []TemperatureUnit `json:"units"`
}

// TemperatureStoreView is the journal of today for the store itself, with the types and the storage groups its units are
// marked by.
type TemperatureStoreView struct {
	TemperatureSheet
	Types  []EquipmentType `json:"types"`
	Groups []StorageGroup  `json:"groups"`
}

// TemperatureLog is the readings of a unit since the day From.
type TemperatureLog struct {
	Today    string               `json:"today"`
	From     string               `json:"from"`
	Unit     TemperatureUnit      `json:"unit"`
	Readings []TemperatureReading `json:"readings"`
}

// TemperatureInput is what a store hands in: Slot with all its cooled units and the room, or the control of some of the
// units. Fix corrects a slot handed in. Employee is the name by the badge (empty — the user signed in).
type TemperatureInput struct {
	StoreID  string                  `json:"store_id"`
	Slot     string                  `json:"slot"`
	Fix      bool                    `json:"fix"`
	Employee string                  `json:"employee"`
	Room     *float64                `json:"room"`
	Readings []TemperatureInputValue `json:"readings"`
}

// TemperatureInputValue is the temperature of a unit or Off; Reported — the store told the territorial manager (asked when
// the restart of a unit did not help and there is no request for it). Request asks for a request for a unit out of its mode;
// Comment is for the technician.
type TemperatureInputValue struct {
	UnitID   int64    `json:"unit_id"`
	Value    *float64 `json:"value"`
	Off      bool     `json:"off"`
	Reported bool     `json:"reported"`
	Request  bool     `json:"request"`
	Comment  string   `json:"comment"`
}

// TemperatureCheck is a check of a store as it is stored; Requests — the requests of the equipment it opens or changes.
type TemperatureCheck struct {
	StoreID  string
	Day      string
	Slot     string
	At       string
	Due      string
	FixedAt  string
	Room     *float64
	Employee string
	UserID   int64
	Readings []TemperatureReading
	Requests []EquipmentRequest
}
