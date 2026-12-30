package models

// TaskServicePhotoReport is the store task «Фотоотчёт».
const TaskServicePhotoReport = "photo_report"

// The states of a photo report: being shot, sent to be checked, some photos to be taken again, accepted.
const (
	PhotoDraft  = "draft"
	PhotoSent   = "sent"
	PhotoRetake = "retake"
	PhotoOK     = "ok"
	// PhotoProblem is the object of the photos of the places the store points at.
	PhotoProblem = "problem"
)

// PhotoRule is how to shoot: Orient — v, h or empty (any), the distance in metres (nil — any), Hint — what is to be seen.
type PhotoRule struct {
	Orient   string   `json:"orient"`
	DistFrom *float64 `json:"dist_from"`
	DistTo   *float64 `json:"dist_to"`
	Hint     string   `json:"hint"`
}

// PhotoItem is an object to shoot at a store: ID — e<unit> of the equipment (Group e) or a<area> (Group a). Frames are the
// names of the photos to take, Sample — the set of the examples kept by the site, Comment — what matters at this store.
type PhotoItem struct {
	ID      string   `json:"id"`
	Group   string   `json:"group"`
	Sample  string   `json:"sample"`
	Name    string   `json:"name"`
	Place   string   `json:"place"`
	Frames  []string `json:"frames"`
	Comment string   `json:"comment"`
	PhotoRule
}

// PhotoArea is an area of a store to shoot, one list for the network.
type PhotoArea struct {
	ID     int64  `json:"id"`
	Name   string `json:"name"`
	Frames int    `json:"frames"`
	Sample string `json:"sample"`
	PhotoRule
}

// PhotoAreaInput is an area to save; StoreIDs — the stores to shoot it (nil — as it is).
type PhotoAreaInput struct {
	Name   string `json:"name"`
	Frames int    `json:"frames"`
	PhotoRule
	StoreIDs *[]string `json:"store_ids"`
}

// PhotoAreaStore is an area at a store. On and Comment nil — as they are (only when saved).
type PhotoAreaStore struct {
	AreaID  int64   `json:"area_id"`
	StoreID string  `json:"store_id"`
	On      *bool   `json:"on"`
	Comment *string `json:"comment"`
}

// PhotoUnit is a unit of equipment to shoot with the rules of its type.
type PhotoUnit struct {
	ID      int64
	StoreID string
	Type    string
	No      int
	Same    int // how many units of the type the store has
	Name    string
	Place   string
	Frames  int
	PhotoRule
}

// PhotoShot is a photo: Frame counts from 0, Round — of which retake it is, Note — what is wrong there (a problem).
type PhotoShot struct {
	ID      string `json:"id"`
	Object  string `json:"object"`
	Frame   int    `json:"frame"`
	Round   int    `json:"round"`
	Note    string `json:"note"`
	TakenAt string `json:"taken_at"`

	Key         string `json:"-"`
	ContentType string `json:"-"`
	Size        int    `json:"-"`
}

// PhotoRemark asks to take a photo again or, Extra, one more photo of the object; Round — the retake it began.
type PhotoRemark struct {
	Round  int    `json:"round"`
	Object string `json:"object"`
	Frame  int    `json:"frame"`
	Extra  bool   `json:"extra"`
	Text   string `json:"text"`
}

// PhotoLate is a word of the store that the report will be late: Till — by when (HH:MM), At — when it was told.
type PhotoLate struct {
	Reason string `json:"reason"`
	Till   string `json:"till"`
	At     string `json:"at"`
}

// PhotoReport is the report of a store and a day. Items are what is to be shot now, or what was when it was sent; Skipped —
// why an object was not shot. The times are YYYY-MM-DDTHH:MM ("" — not yet).
type PhotoReport struct {
	ID        int64             `json:"id"`
	StoreID   string            `json:"store_id"`
	Day       string            `json:"day"`
	Status    string            `json:"status"`
	Due       string            `json:"due"`
	Round     int               `json:"round"`
	Items     []PhotoItem       `json:"items"`
	Shots     []PhotoShot       `json:"shots"`
	Remarks   []PhotoRemark     `json:"remarks"`
	Skipped   map[string]string `json:"skipped"`
	Late      *PhotoLate        `json:"late"`
	Employee  string            `json:"employee"`
	SentAt    string            `json:"sent_at"`
	RedoneAt  string            `json:"redone_at"`
	RetakeAt  string            `json:"retake_at"`
	CheckedBy string            `json:"checked_by"`
	CheckedAt string            `json:"checked_at"`

	CheckedByID int64 `json:"-"`
}

// PhotoPrevious is the same photo of an earlier report; Remark — what was wrong with it.
type PhotoPrevious struct {
	Object string `json:"object"`
	Frame  int    `json:"frame"`
	ID     string `json:"id"`
	Day    string `json:"day"`
	Remark string `json:"remark"`
}

// PhotoReportView is a report with the photos of the earlier ones.
type PhotoReportView struct {
	PhotoReport
	Previous []PhotoPrevious `json:"previous"`
}

// PhotoStore is a store of the reports and whose it is.
type PhotoStore struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Address string `json:"address"`
	TU      string `json:"tu"`
	Owner   string `json:"owner"`

	Opens  string `json:"-"`
	DayOff bool   `json:"-"`
}

// PhotoRow is a store of the day: ID 0 — nothing was shot yet. Ready of Objects are shot, Shots — how many photos, Thumbs — the
// first of them, Remarks — the photos to take again.
type PhotoRow struct {
	ID       int64      `json:"id"`
	Store    PhotoStore `json:"store"`
	Status   string     `json:"status"`
	Due      string     `json:"due"`
	SentAt   string     `json:"sent_at"`
	RedoneAt string     `json:"redone_at"`
	Late     *PhotoLate `json:"late"`
	Ready    int        `json:"ready"`
	Objects  int        `json:"objects"`
	Shots    int        `json:"shots"`
	Problems int        `json:"problems"`
	Remarks  int        `json:"remarks"`
	Thumbs   []string   `json:"thumbs"`
}

// PhotoDay is «Фотоотчёты» of a day; Days are the days of the task lately, the last first.
type PhotoDay struct {
	Now  string     `json:"now"`
	Day  string     `json:"day"`
	Days []string   `json:"days"`
	Rows []PhotoRow `json:"rows"`
}

// PhotoStoreView is what a store has to do: the report of today and those to take again.
type PhotoStoreView struct {
	Now     string        `json:"now"`
	Reports []PhotoReport `json:"reports"`
}

// PhotoStoreConfig is what a store shoots: the equipment from its list and the areas by the settings.
type PhotoStoreConfig struct {
	PhotoStore
	Equipment []PhotoItem      `json:"equipment"`
	On        []int64          `json:"on"`
	Comments  map[int64]string `json:"comments"`
}

// PhotoConfig is «Что снимать».
type PhotoConfig struct {
	Areas  []PhotoArea        `json:"areas"`
	Stores []PhotoStoreConfig `json:"stores"`
}

// PhotoCheck is the decision of the manager: accept, the remarks to take some photos again, or Reopen — check an accepted
// report once more.
type PhotoCheck struct {
	Accept  bool          `json:"accept"`
	Reopen  bool          `json:"reopen"`
	Remarks []PhotoRemark `json:"remarks"`
}

// PhotoShotInput is a photo of a store.
type PhotoShotInput struct {
	Object  string `json:"object"`
	Frame   int    `json:"frame"`
	Note    string `json:"note"`
	Content []byte `json:"content"`
}
