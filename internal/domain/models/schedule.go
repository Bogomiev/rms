package models

// ScheduleStore is a store of «Графики и табели» with its hours, the special days of the period and whose it is.
type ScheduleStore struct {
	ID          string            `json:"id"`
	Code        string            `json:"code"`
	Name        string            `json:"name"`
	Address     string            `json:"address"`
	TU          string            `json:"tu"`
	Owner       string            `json:"owner"`
	LegalEntity string            `json:"legal_entity"`
	Hours       *StoreHours       `json:"hours"`
	SpecialDays []StoreSpecialDay `json:"special_days"`
}

// SchedulePerson is a seller of a store. Rule: c — two days on, two off from RuleFrom, wd — Monday to Friday from it, man — by
// hand; ShiftFrom and ShiftTo empty — the hours of the store. Barcode — what the badge says ("" — not known yet).
type SchedulePerson struct {
	ID        int64  `json:"id"`
	Name      string `json:"name"`
	Post      string `json:"post"`
	Phone     string `json:"phone"`
	TabNo     string `json:"tab_no"`
	StoreID   string `json:"store_id"`
	Rule      string `json:"rule"`
	RuleFrom  string `json:"rule_from"`
	ShiftFrom string `json:"shift_from"`
	ShiftTo   string `json:"shift_to"`
	Blocked   string `json:"blocked_on"`
	Barcode   string `json:"barcode"`
	Created   string `json:"created"`
}

// WorkShift is a day changed by hand over the rule: an absence (vacation, sick, trip), a shift in the store StoreID, or neither —
// a day off. Rule — the day follows the rule again (only when saved).
type WorkShift struct {
	ExecutorID int64  `json:"executor_id"`
	Day        string `json:"day"`
	StoreID    string `json:"store_id"`
	Absence    string `json:"absence"`
	Rule       bool   `json:"rule,omitempty"`
}

// WorkMark is a day of a seller by the badge: In — the first time the seller came in ("" — chosen the day before), Out — the last
// time gone out ("" — still in), Auto — gone out by the end of the day without «Выйти», Last — the last action on the device.
type WorkMark struct {
	ExecutorID int64  `json:"executor_id"`
	Day        string `json:"day"`
	StoreID    string `json:"store_id"`
	In         string `json:"in"`
	Out        string `json:"out"`
	Auto       bool   `json:"auto"`
	Last       string `json:"last"`
}

// TimesheetDay is a day of the timesheet corrected or confirmed by hand.
type TimesheetDay struct {
	ExecutorID int64   `json:"executor_id"`
	Day        string  `json:"day"`
	Code       string  `json:"code"`
	Hours      float64 `json:"hours"`
	Comment    string  `json:"comment"`
	User       string  `json:"user"`
	At         string  `json:"at"`
}

// TimesheetExport is the timesheet of a store for the days From..To handed over to the accounting; Sig — its contents then.
type TimesheetExport struct {
	StoreID string `json:"store_id"`
	From    string `json:"from"`
	To      string `json:"to"`
	Sig     string `json:"sig"`
	User    string `json:"user"`
	At      string `json:"at"`
}

// Schedule is «Графики и табели» for the days From..To; the site works out the plan and the timesheet of a day. Now is the
// time of the stores.
type Schedule struct {
	Now     string            `json:"now"`
	From    string            `json:"from"`
	To      string            `json:"to"`
	Stores  []ScheduleStore   `json:"stores"`
	People  []SchedulePerson  `json:"people"`
	Shifts  []WorkShift       `json:"shifts"`
	Marks   []WorkMark        `json:"marks"`
	Days    []TimesheetDay    `json:"days"`
	Exports []TimesheetExport `json:"exports"`
}

// SchedulePersonInput is the schedule of a seller; the name and the store are not changed (the site before 1.2.17.27 sends them).
type SchedulePersonInput struct {
	Name      string `json:"name"`
	StoreID   string `json:"store_id"`
	Post      string `json:"post"`
	Phone     string `json:"phone"`
	Rule      string `json:"rule"`
	RuleFrom  string `json:"rule_from"`
	ShiftFrom string `json:"shift_from"`
	ShiftTo   string `json:"shift_to"`
}

// TimesheetExportInput is the timesheets handed over at once.
type TimesheetExportInput struct {
	From   string `json:"from"`
	To     string `json:"to"`
	Stores []struct {
		StoreID string `json:"store_id"`
		Sig     string `json:"sig"`
	} `json:"stores"`
}
