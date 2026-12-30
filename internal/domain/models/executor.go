package models

// ExecutorSeller is a seller for the period: the days worked (by the actions on a device of a store and by the receipts),
// the receipts of the cash desk with their sum, the temperature checks handed in.
type ExecutorSeller struct {
	Name     string   `json:"name"`
	Stores   []string `json:"stores"`
	Shifts   int      `json:"shifts"`
	Receipts int      `json:"receipts"`
	Amount   float64  `json:"amount"`
	Checks   int      `json:"checks"`
	Last     string   `json:"last"`
}

// ExecutorPicker is a picker of the warehouse for the period: the requests gathered, their positions and pieces. ID — the user
// (0 — gathered under a name that no picker has now), Badge — the barcode of the badge ("" — none: the user is the device of
// the warehouse).
type ExecutorPicker struct {
	ID        int64  `json:"id"`
	Badge     string `json:"badge"`
	Name      string `json:"name"`
	Requests  int    `json:"requests"`
	Positions int    `json:"positions"`
	Pieces    int    `json:"pieces"`
	Last      string `json:"last"`
}

// ExecutorTechnician is a technician: his requests now (Late of them; Ext — handed over to the contractors), the ones closed
// for the period with the mean time from the opening to the closing in hours (nil — none).
type ExecutorTechnician struct {
	Technician
	Work   int      `json:"work"`
	Ext    int      `json:"ext"`
	Late   int      `json:"late"`
	Closed int      `json:"closed"`
	Hours  *float64 `json:"hours"`
	Last   string   `json:"last"`
}

// The types of the executors.
const (
	ExecutorSellerType     = "seller"
	ExecutorWarehouseType  = "warehouse"
	ExecutorCourierType    = "courier"
	ExecutorPickerType     = "picker"
	ExecutorTechnicianType = "technician"
)

// ExecutorPlace is a store where the seller came in by the badge: At — the last time, Now — is in it now.
type ExecutorPlace struct {
	StoreID string `json:"store_id"`
	At      string `json:"at"`
	Now     bool   `json:"now"`
}

// Executor is a person of «Исполнители». OneC — the seller of 1C, OneCBadge — its badge there (known after the first scan);
// Badge — the badge made by RMS with the day it was made and the day it was printed. Boss nil — the territorial manager of the
// store. The regions are of a technician. Places are the last ones first.
type Executor struct {
	ID        int64           `json:"id"`
	Type      string          `json:"type"`
	Name      string          `json:"name"`
	StoreID   string          `json:"store_id"`
	Post      string          `json:"post"`
	TabNo     string          `json:"tab_no"`
	Phone     string          `json:"phone"`
	BossID    *int64          `json:"boss_id"`
	UserID    *int64          `json:"user_id"`
	OneC      bool            `json:"onec"`
	OneCBadge string          `json:"onec_badge"`
	Badge     string          `json:"badge"`
	BadgeAt   string          `json:"badge_at"`
	PrintedAt string          `json:"printed_at"`
	Blocked   bool            `json:"blocked"`
	BlockedOn string          `json:"blocked_on"`
	RegionIDs []int64         `json:"region_ids"`
	Places    []ExecutorPlace `json:"places"`
}

// ExecutorStore is a store an executor may belong to with its territorial manager; ExecutorUser — a user to link with.
type ExecutorStore struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	TUID *int64 `json:"tu_id"`
}
type ExecutorUser struct {
	ID       int64  `json:"id"`
	Name     string `json:"name"`
	Position string `json:"position"`
}

// ExecutorPeople is the list of «Исполнители» with what their cards choose from.
type ExecutorPeople struct {
	Today     string          `json:"today"`
	Executors []Executor      `json:"executors"`
	Stores    []ExecutorStore `json:"stores"`
	Users     []ExecutorUser  `json:"users"`
	Regions   []Region        `json:"regions"`
}

// ExecutorInput creates or changes an executor.
type ExecutorInput struct {
	Type      string  `json:"type"`
	Name      string  `json:"name"`
	StoreID   string  `json:"store_id"`
	Post      string  `json:"post"`
	TabNo     string  `json:"tab_no"`
	Phone     string  `json:"phone"`
	BossID    *int64  `json:"boss_id"`
	UserID    *int64  `json:"user_id"`
	Blocked   bool    `json:"blocked"`
	RegionIDs []int64 `json:"region_ids"`
}

// ExecutorCreated is a new executor: ID and, for a technician, the token and the PIN of the user made for the technician.
type ExecutorCreated struct {
	ID int64 `json:"id"`
	*UserCredentials
}

// OneCSeller is a seller as 1C knows it: UserID — the user of 1C put into the documents.
type OneCSeller struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	UserID string `json:"user_id"`
}

// SellerCheck is a badge scanned on a device of a store; Seller — what 1C answered for it (nil — it was not asked yet).
type SellerCheck struct {
	Badge  string      `json:"badge"`
	Seller *OneCSeller `json:"seller"`
}

// AdminSellerPrefix begins the id of an administrator working in a store as a seller («Войти админом»): «admin-» and the id of
// the user. It is kept in the events of the stores as any seller, but is not an executor: no card, no timesheet.
const AdminSellerPrefix = "admin-"

// SellerChecked is the answer: the seller RMS knows by the badge of its own (nil — ask 1C), Refused — why the badge does not
// work: blocked or reissued.
type SellerChecked struct {
	Seller  *OneCSeller `json:"seller"`
	Refused string      `json:"refused"`
}

// Executors is «Исполнители» for the days From..To.
type Executors struct {
	Today       string               `json:"today"`
	From        string               `json:"from"`
	To          string               `json:"to"`
	Sellers     []ExecutorSeller     `json:"sellers"`
	Pickers     []ExecutorPicker     `json:"pickers"`
	Technicians []ExecutorTechnician `json:"technicians"`
	Regions     []Region             `json:"regions"`
}
