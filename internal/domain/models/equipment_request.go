package models

// The statuses of a request of the equipment: nobody has taken it, a technician has, out of order again after the repair, a
// contractor has it, waits for a part, the unit is to be replaced, repaired — waits for a reading of the store, closed.
const (
	EquipmentNew     = "new"
	EquipmentWork    = "work"
	EquipmentBack    = "back"
	EquipmentExt     = "ext"
	EquipmentPart    = "part"
	EquipmentReplace = "repl"
	EquipmentCheck   = "check"
	EquipmentDone    = "done"
)

// ServiceStore is the store of a request; Opens and Closes are the hours of today (for a technician).
type ServiceStore struct {
	ID       string `json:"id"`
	Code     string `json:"code"`
	Name     string `json:"name"`
	Address  string `json:"address"`
	RegionID *int64 `json:"region_id"`
	Region   string `json:"region"`
	TU       string `json:"tu"`
	Opens    string `json:"opens"`
	Closes   string `json:"closes"`
}

// EquipmentUnit is the unit of a request; Mode is nil for one without cooling. Value (nil — it does not work or was never
// measured), State and At are its last reading (for a closed request — the one that closed it).
type EquipmentUnit struct {
	ID     int64            `json:"id"`
	TypeID int64            `json:"type_id"`
	No     int              `json:"no"`
	Name   string           `json:"name"`
	Model  string           `json:"model"`
	InvNo  string           `json:"inv_no"`
	Place  string           `json:"place"`
	Mode   *TemperatureMode `json:"mode"`
	Value  *float64         `json:"value"`
	State  string           `json:"state"`
	At     string           `json:"at"`
}

// EquipmentRequest is a request of the equipment. Off — the unit does not work, else it is out of its mode. Visit is the
// time the technician comes by, Due — the day the contractor finishes or the part comes. Late — that time has passed.
// The stamps are YYYY-MM-DDTHH:MM:SS of the timezone of the network, "" — none.
type EquipmentRequest struct {
	ID              int64            `json:"id"`
	Number          string           `json:"number"`
	Store           ServiceStore     `json:"store"`
	Unit            EquipmentUnit    `json:"unit"`
	Status          string           `json:"status"`
	Off             bool             `json:"off"`
	OpenedAt        string           `json:"opened_at"`
	TechnicianID    *int64           `json:"technician_id"`
	Technician      string           `json:"technician"`
	TechnicianPhone string           `json:"technician_phone"`
	ContractorID    *int64           `json:"contractor_id"`
	Contractor      string           `json:"contractor"`
	ContractorPhone string           `json:"contractor_phone"`
	Visit           string           `json:"visit"`
	Due             string           `json:"due"`
	Part            string           `json:"part"`
	RepairedAt      string           `json:"repaired_at"`
	ClosedAt        string           `json:"closed_at"`
	Late            bool             `json:"late"`
	Version         int              `json:"-"`
	Events          []EquipmentEvent `json:"events"`
}

// EquipmentEvent is a line of the history of a request; one with ID 0 is not stored yet.
type EquipmentEvent struct {
	ID     int64  `json:"-"`
	At     string `json:"at"`
	Text   string `json:"text"`
	Author string `json:"author"`
	UserID int64  `json:"-"`
}

// EquipmentFilter chooses the requests: by the id, the store, the unit (zero — any); the closed ones since ClosedFrom
// ("" — only the open ones). An id finds a request in any status.
type EquipmentFilter struct {
	ID         int64
	StoreID    string
	UnitID     int64
	ClosedFrom string
}

// EquipmentContractor is a contractor with the stores it works for; Days — its usual term.
type EquipmentContractor struct {
	ID       int64    `json:"id"`
	Name     string   `json:"name"`
	Contact  string   `json:"contact"`
	Phone    string   `json:"phone"`
	Email    string   `json:"email"`
	Days     int      `json:"days"`
	Note     string   `json:"note"`
	Active   bool     `json:"active"`
	StoreIDs []string `json:"store_ids"`
}

type EquipmentContractorInput struct {
	Name     string   `json:"name"`
	Contact  string   `json:"contact"`
	Phone    string   `json:"phone"`
	Email    string   `json:"email"`
	Days     int      `json:"days"`
	Note     string   `json:"note"`
	Active   bool     `json:"active"`
	StoreIDs []string `json:"store_ids"`
}

// Technician is a user whose role opens the page of a technician; no regions — all of them.
type Technician struct {
	ID        int64    `json:"id"`
	Name      string   `json:"name"`
	Phone     string   `json:"phone"`
	RegionIDs []int64  `json:"region_ids"`
	Regions   []string `json:"regions"`
}

// TechnicianInput creates or changes a technician; an empty Name keeps the one of a technician there is.
type TechnicianInput struct {
	Name      string  `json:"name"`
	Phone     string  `json:"phone"`
	RegionIDs []int64 `json:"region_ids"`
}

// EquipmentOffice is «Заявки» for the office: the open requests and the ones closed since the day From.
type EquipmentOffice struct {
	Now         string                `json:"now"`
	From        string                `json:"from"`
	Requests    []EquipmentRequest    `json:"requests"`
	Technicians []Technician          `json:"technicians"`
	Contractors []EquipmentContractor `json:"contractors"`
	Stores      []ServiceStore        `json:"stores"`
}

// EquipmentService is the page of a technician: his requests, the free ones and the ones of the contractors in his regions,
// what he closed since the day From.
type EquipmentService struct {
	Now         string                `json:"now"`
	From        string                `json:"from"`
	Me          Technician            `json:"me"`
	Requests    []EquipmentRequest    `json:"requests"`
	Contractors []EquipmentContractor `json:"contractors"`
	EquipmentMarks
}

// EquipmentCard is a unit for a technician: its open request (or the one asked for), nil — none; the readings since From.
type EquipmentCard struct {
	Now      string               `json:"now"`
	From     string               `json:"from"`
	Store    ServiceStore         `json:"store"`
	Unit     EquipmentUnit        `json:"unit"`
	Request  *EquipmentRequest    `json:"request"`
	Readings []TemperatureReading `json:"readings"`
}

// EquipmentStoreRequests is the requests of a store for itself: the open ones and the ones closed today.
type EquipmentStoreRequests struct {
	Now      string             `json:"now"`
	Requests []EquipmentRequest `json:"requests"`
	EquipmentMarks
}

// EquipmentMarks is what the units are marked by: their types and the storage groups.
type EquipmentMarks struct {
	Types  []EquipmentType `json:"types"`
	Groups []StorageGroup  `json:"groups"`
}

// EquipmentAssign gives a request to a technician (Visit — YYYY-MM-DDTHH:MM, "" — he tells it himself) or to a contractor
// till the day Due; just one of them.
type EquipmentAssign struct {
	TechnicianID int64  `json:"technician_id"`
	ContractorID int64  `json:"contractor_id"`
	Visit        string `json:"visit"`
	Due          string `json:"due"`
	Comment      string `json:"comment"`
}

// The actions of a technician: take a request (free or from a contractor), tell the time of the visit, hand it over to a
// contractor (or change the term), finish: repaired (Works, Value — the temperature after it), a part is needed (Part till
// Due), the unit is to be replaced (Comment — why); return a repaired one to the work.
const (
	EquipmentActTake    = "take"
	EquipmentActVisit   = "visit"
	EquipmentActExt     = "contractor"
	EquipmentActRepair  = "repaired"
	EquipmentActPart    = "part"
	EquipmentActReplace = "replace"
	EquipmentActReopen  = "reopen"
)

type EquipmentAction struct {
	Action       string   `json:"action"`
	Visit        string   `json:"visit"`
	ContractorID int64    `json:"contractor_id"`
	Due          string   `json:"due"`
	Comment      string   `json:"comment"`
	Works        []string `json:"works"`
	Value        *float64 `json:"value"`
	Part         string   `json:"part"`
}
