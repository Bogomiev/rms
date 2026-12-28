package models

// «Хозснабжение»: the requests of the stores for stationery and household goods.

// The statuses of a supply request.
const (
	SupplyNew = iota
	SupplySubmitted
	SupplyPicking
	SupplyShipped
	SupplyReceived
)

// The kinds of a request made by the office out of the schedule: an extra one and the first one of a new store.
const (
	SupplyExtra    = "add"
	SupplyNewStore = "new"
)

type SupplyCategory struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
	Icon string `json:"icon"`
}

// SupplyItem is a position the stores may order. Photo — the stamp of its photo ("" — none); Used — some request has it.
type SupplyItem struct {
	ID           int64  `json:"id"`
	CategoryID   int64  `json:"category_id"`
	Name         string `json:"name"`
	Unit         string `json:"unit"`
	Pack         int    `json:"pack"`
	Max          int    `json:"max"`
	Note         string `json:"note"`
	RestRequired bool   `json:"rest_required"`
	Active       bool   `json:"active"`
	Kit          int    `json:"kit"`
	Photo        string `json:"photo"`
	Used         bool   `json:"used"`
}

// SupplyItemInput adds or changes a position; Photo nil keeps the photo, an empty one removes it.
type SupplyItemInput struct {
	CategoryID   int64   `json:"category_id"`
	Name         string  `json:"name"`
	Unit         string  `json:"unit"`
	Pack         int     `json:"pack"`
	Max          int     `json:"max"`
	Note         string  `json:"note"`
	RestRequired bool    `json:"rest_required"`
	Active       bool    `json:"active"`
	Photo        *[]byte `json:"photo"`
	PhotoType    string  `json:"-"`
}

// SupplyItemPatch changes one setting of a position from the list: its switches and the quantity in the typical set.
type SupplyItemPatch struct {
	RestRequired *bool `json:"rest_required"`
	Active       *bool `json:"active"`
	Kit          *int  `json:"kit"`
}

type SupplyPhoto struct {
	Type    string
	Content []byte
}

// SupplyCatalog is the categories in their order and the positions.
type SupplyCatalog struct {
	Categories []SupplyCategory `json:"categories"`
	Items      []SupplyItem     `json:"items"`
}

// Item finds a position by its id.
func (c SupplyCatalog) Item(id int64) (SupplyItem, bool) {
	for _, v := range c.Items {
		if v.ID == id {
			return v, true
		}
	}
	return SupplyItem{}, false
}

// SupplyGroup is a group of stores with its order of the requests. Skipped — the cancelled days of the weekly schedule.
// Windows — it has dates set by the office; Requests — some of its windows have requests.
type SupplyGroup struct {
	ID          int64    `json:"id"`
	Name        string   `json:"name"`
	Weekly      bool     `json:"weekly"`
	OrderDay    int      `json:"order_day"`
	DeliveryDay int      `json:"delivery_day"`
	Stores      []string `json:"stores"`
	Skipped     []string `json:"skipped"`
	Windows     bool     `json:"windows"`
	Requests    bool     `json:"requests"`
}

type SupplyGroupInput struct {
	Name        string   `json:"name"`
	Weekly      bool     `json:"weekly"`
	OrderDay    int      `json:"order_day"`
	DeliveryDay int      `json:"delivery_day"`
	Stores      []string `json:"stores"`
}

// SupplyStore is a store to choose; Requests — it has had requests.
type SupplyStore struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	GroupID  int64  `json:"group_id"`
	Requests bool   `json:"requests"`
}

// SupplyWindow is a window of the schedule (the dates YYYY-MM-DD, "" — not known); Requests and Submitted — how many
// requests it has and how many of them the stores have filled.
type SupplyWindow struct {
	ID        int64  `json:"id"`
	GroupID   int64  `json:"group_id"`
	From      string `json:"from"`
	To        string `json:"to"`
	Deliver   string `json:"deliver"`
	Nominal   string `json:"nominal"`
	Requests  int    `json:"requests"`
	Submitted int    `json:"submitted"`
}

// SupplyWindowInput sets the dates of a window; Repeat (a new one) — the same dates of so many next months.
type SupplyWindowInput struct {
	GroupID int64  `json:"group_id"`
	From    string `json:"from"`
	To      string `json:"to"`
	Deliver string `json:"deliver"`
	Repeat  int    `json:"repeat"`
}

// SupplySetup is what the office works with besides the requests.
type SupplySetup struct {
	Today string `json:"today"`
	SupplyCatalog
	Groups []SupplyGroup `json:"groups"`
	Stores []SupplyStore `json:"stores"`
}

// SupplyLine is a line of a request: ordered by the store, to ship, shipped, received; Picked — marked by the picker,
// Needed — how many had to be gathered; Rest — the rest the store told.
type SupplyLine struct {
	ItemID   int64 `json:"item_id"`
	Ordered  int   `json:"ordered"`
	ToShip   int   `json:"to_ship"`
	Shipped  *int  `json:"shipped"`
	Received *int  `json:"received"`
	Picked   bool  `json:"picked"`
	Needed   *int  `json:"needed"`
	Rest     *int  `json:"rest"`
}

// Leaving is how many go to the store: shipped once it is known, before it — to ship.
func (l SupplyLine) Leaving() int {
	if l.Shipped != nil {
		return *l.Shipped
	}
	return l.ToShip
}

type SupplyHistory struct {
	At     string `json:"at"`
	Text   string `json:"text"`
	Author string `json:"author"`
	UserID int64  `json:"-"`
}

// SupplyPrevious is the last request the store filled before: «Как в прошлый раз».
type SupplyPrevious struct {
	ID    int64         `json:"id"`
	Items map[int64]int `json:"items"`
}

// SupplyRequest is a request of a store. The dates are YYYY-MM-DD, "" — not known; Dates — the days of the statuses by
// their number. Gone — a weekly request the store did not fill before the next one opened. The counts are of the lines.
type SupplyRequest struct {
	ID       int64     `json:"id"`
	StoreID  string    `json:"store_id"`
	Store    string    `json:"store"`
	GroupID  int64     `json:"group_id"`
	Group    string    `json:"group"`
	Kind     string    `json:"kind"`
	Status   int       `json:"status"`
	From     string    `json:"from"`
	To       string    `json:"to"`
	Deliver  string    `json:"deliver"`
	Extended string    `json:"extended"`
	Reason   string    `json:"reason"`
	Comment  string    `json:"comment"`
	Dates    [5]string `json:"dates"`
	PickedBy string    `json:"picked_by"`
	PickedAt string    `json:"picked_at"`
	Gone     bool      `json:"gone"`

	Positions int `json:"positions"`
	Fixed     int `json:"fixed"`
	Short     int `json:"short"`
	PickTotal int `json:"pick_total"`
	PickDone  int `json:"pick_done"`

	Lines    []SupplyLine    `json:"lines,omitempty"`
	History  []SupplyHistory `json:"history,omitempty"`
	Previous *SupplyPrevious `json:"previous,omitempty"`
}

// Deadline is the last day the store may fill the request.
func (r SupplyRequest) Deadline() string {
	if r.Extended != "" {
		return r.Extended
	}
	return r.To
}

// Line finds the line of a position (nil — none).
func (r *SupplyRequest) Line(item int64) *SupplyLine {
	for i := range r.Lines {
		if r.Lines[i].ItemID == item {
			return &r.Lines[i]
		}
	}
	return nil
}

// SupplyRequests is the list of the office: the requests of a month and all the unfinished ones of any month.
type SupplyRequests struct {
	Today    string          `json:"today"`
	First    string          `json:"first"`
	Requests []SupplyRequest `json:"requests"`
}

// SupplyFilter chooses requests: Month YYYY-MM (with every unfinished one), "all"; IDs; the store with its unfinished and
// lately received ones (Since); the queue of the picking (Queue — the ones gathered today among them).
type SupplyFilter struct {
	Month   string
	IDs     []int64
	StoreID string
	Since   string
	Queue   bool
	Lines   bool
	History bool
}

// SupplySchedule is the windows of the months shown.
type SupplySchedule struct {
	Today   string         `json:"today"`
	Windows []SupplyWindow `json:"windows"`
}

type SupplyRequestInput struct {
	Kind    string `json:"kind"`
	StoreID string `json:"store_id"`
	To      string `json:"to"`
	Deliver string `json:"deliver"`
}

// SupplyLineInput changes a line in the card of the office: ordered (a request out of the schedule the office fills
// itself), to_ship, shipped — by the status of the request. Add adds a position the store did not order.
type SupplyLineInput struct {
	ItemID int64 `json:"item_id"`
	Value  int   `json:"value"`
	Add    bool  `json:"add"`
}

// SupplyDraftLine is a line of the form of the store.
type SupplyDraftLine struct {
	ItemID  int64 `json:"item_id"`
	Ordered int   `json:"ordered"`
	Rest    *int  `json:"rest"`
}

// SupplyDraft is the form of the store: kept while it is filled, sent when ready.
type SupplyDraft struct {
	StoreID string            `json:"store_id"`
	Lines   []SupplyDraftLine `json:"lines"`
	Comment string            `json:"comment"`
}

// SupplyAccept is the receipt of the goods in the store: what is short of the shipped by position.
type SupplyAccept struct {
	StoreID string        `json:"store_id"`
	Lack    map[int64]int `json:"lack"`
	Comment string        `json:"comment"`
}

// SupplyStoreView is the tile and the window of a store: its current requests with their lines.
type SupplyStoreView struct {
	Today string `json:"today"`
	SupplyCatalog
	Requests []SupplyRequest `json:"requests"`
}

// SupplyPicker is who gathers: the warehouse signs in as one user, every picker comes in by the badge — a user of his own. 0 —
// the user signed in.
type SupplyPicker struct {
	Picker int64 `json:"picker"`
}

// SupplyPickerFound is the picker with the badge scanned.
type SupplyPickerFound struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}

// SupplyMark is a mark of the picker on a line: gathered (Quantity — how many there are) or not.
type SupplyMark struct {
	SupplyPicker
	Picked   bool `json:"picked"`
	Quantity int  `json:"quantity"`
}

// SupplyFound tells the picker why a scanned request is not in the queue.
type SupplyFound struct {
	ID     int64 `json:"id"`
	Status int   `json:"status"`
}
