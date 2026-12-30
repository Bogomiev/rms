package models

// TemperatureMode is the temperature mode of equipment in °C: Set (уставка) inside Lo…Hi (допустимо),
// optional alarm thresholds below Lo and above Hi, and Delay — the minutes the temperature may stay beyond
// a threshold before it is an alarm.
type TemperatureMode struct {
	Set     float64  `json:"set"`
	Lo      float64  `json:"lo"`
	Hi      float64  `json:"hi"`
	AlarmLo *float64 `json:"alarm_lo"`
	AlarmHi *float64 `json:"alarm_hi"`
	Delay   int      `json:"delay"`
}

// EquipmentType is a type of store equipment. Kind is its class: trade (торговое — holds products), it, furniture,
// engineering or other; only trade types have a temperature mode and storage groups. Class is the temperature class:
// cool, low, frz or none; a type of class none has no temperature mode (Mode is nil). Code (up to 3 characters) marks the type on the plan, empty — its number
// within its storage group; Color is a key of the palette of the page. Frames and Hint are the rules of
// shooting the equipment with the bot. IconGroupID is the storage group whose icon marks the type (one of the groups it
// is allowed for; nil — chosen automatically: the group it is the default type of, else the first one).
type EquipmentType struct {
	ID     int64            `json:"id"`
	Name   string           `json:"name"`
	Kind   string           `json:"kind"`
	Class  string           `json:"class"`
	Mode   *TemperatureMode `json:"mode"`
	Code   string           `json:"code"`
	Color  string           `json:"color"`
	Frames int              `json:"frames"`
	Hint   string           `json:"hint"`
	IconGroupID *int64      `json:"icon_group_id"`
	// How to shoot it for «Фотоотчёты»: Orient — v, h or empty (any), the distance in metres (nil — any).
	Orient   string   `json:"orient"`
	DistFrom *float64 `json:"dist_from"`
	DistTo   *float64 `json:"dist_to"`
}

// EquipmentTypeInput is a type to save. GroupIDs are the storage groups the type is allowed for (nil — keep them);
// a type that is not trade equipment has none.
type EquipmentTypeInput struct {
	Name     string           `json:"name"`
	Kind     string           `json:"kind"`
	GroupIDs *[]int64         `json:"group_ids"`
	Class    string           `json:"class"`
	Mode     *TemperatureMode `json:"mode"`
	Code     string           `json:"code"`
	Color    string           `json:"color"`
	Frames   int              `json:"frames"`
	Hint     string           `json:"hint"`
	IconGroupID *int64        `json:"icon_group_id"`
	Orient      string        `json:"orient"`
	DistFrom    *float64      `json:"dist_from"`
	DistTo      *float64      `json:"dist_to"`
}

// EquipmentModel is a model of store equipment. It belongs to a type and by default takes its temperature mode;
// a model of a cooled type may have the manufacturer's passport range (PassLo…PassHi) and its own Mode (nil —
// the mode of the type). Dimensions are width × depth × height in mm (nil — unknown). Standard marks the
// standard model of the type: used when the exact model is unknown, created and deleted with the type.
type EquipmentModel struct {
	ID           int64            `json:"id"`
	TypeID       int64            `json:"type_id"`
	Name         string           `json:"name"`
	Standard     bool             `json:"standard"`
	Manufacturer string           `json:"manufacturer"`
	Doors        int              `json:"doors"`
	Shelves      int              `json:"shelves"`
	Width        *int             `json:"width_mm"`
	Depth        *int             `json:"depth_mm"`
	Height       *int             `json:"height_mm"`
	Volume       *int             `json:"volume_l"`
	PassLo       *float64         `json:"pass_lo"`
	PassHi       *float64         `json:"pass_hi"`
	Mode         *TemperatureMode `json:"mode"`
}

// EquipmentModelInput is a model to save; the standard model keeps its type.
type EquipmentModelInput struct {
	TypeID       int64            `json:"type_id"`
	Name         string           `json:"name"`
	Manufacturer string           `json:"manufacturer"`
	Doors        int              `json:"doors"`
	Shelves      int              `json:"shelves"`
	Width        *int             `json:"width_mm"`
	Depth        *int             `json:"depth_mm"`
	Height       *int             `json:"height_mm"`
	Volume       *int             `json:"volume_l"`
	PassLo       *float64         `json:"pass_lo"`
	PassHi       *float64         `json:"pass_hi"`
	Mode         *TemperatureMode `json:"mode"`
}
