package models

// Units of the pay of a product of a motivation action: rubles per piece, rubles per kilogram, a percent of the sum.
const (
	MotivationPiece   = "pc"
	MotivationKilo    = "kg"
	MotivationPercent = "pct"
)

// MotivationAll is the key of the pay and of the results of an action without groups of stores.
const MotivationAll = "_"

// MotivationFileRef is a file of an action (motivation_files): RMS fills the name and the type from the file.
type MotivationFileRef struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Type string `json:"type"`
}

// MotivationGroup is a group of the stores of an action with a pay of its own; a store is in one group at most.
type MotivationGroup struct {
	ID     string   `json:"id"`
	Name   string   `json:"name"`
	Stores []string `json:"stores"`
}

// MotivationItem is a product of an action: the pay by group (the key MotivationAll without groups) in Unit. Code,
// Name and Weight are filled by RMS from the catalog.
type MotivationItem struct {
	ProductID string             `json:"product_id"`
	Code      string             `json:"code"`
	Name      string             `json:"name"`
	Weight    bool               `json:"weight"`
	Unit      string             `json:"unit"`
	Pay       map[string]float64 `json:"pay"`
}

// MotivationShow is what the widget of an action shows: its name, the line under it, the days left, the result of
// the seller.
type MotivationShow struct {
	Name bool `json:"name"`
	Pay  bool `json:"pay"`
	Left bool `json:"left"`
	My   bool `json:"my"`
}

// MotivationWidget is the widget of an action on the screen of the seller, shown From..To (may differ from the
// action: an announcement before it). Name and Sub: the short name and the line under it (empty: the name of the
// action, the pay by the products). Details: what «Подробнее» opens — "list" (the note and the products) or "file".
type MotivationWidget struct {
	Name        string             `json:"name"`
	Sub         string             `json:"sub"`
	Image       *MotivationFileRef `json:"image"`
	Background  string             `json:"background"`
	Show        MotivationShow     `json:"show"`
	From        string             `json:"from"`
	To          string             `json:"to"`
	Details     string             `json:"details"`
	DetailsFile *MotivationFileRef `json:"details_file"`
}

// MotivationResultRow is a seller in the results of an action.
type MotivationResultRow struct {
	Seller string  `json:"seller"`
	Store  string  `json:"store"`
	Sum    float64 `json:"sum"`
	Earn   float64 `json:"earn"`
}

// MotivationResultData is a table of the results uploaded from a file.
type MotivationResultData struct {
	File string                `json:"file"`
	At   string                `json:"at"`
	User string                `json:"user"`
	Rows []MotivationResultRow `json:"rows"`
}

// MotivationResults is what «итоги» on the widget opens From..To: Mode "template" — the sellers of the uploaded
// tables (Data) by the Template "podium" or "top"; "file" — a ready file (Files). Scope "groups" gives each group of
// stores its own results (the keys — the ids of the groups), "all" — one for the action (the key MotivationAll).
type MotivationResults struct {
	From     string                          `json:"from"`
	To       string                          `json:"to"`
	Mode     string                          `json:"mode"`
	Template string                          `json:"template"`
	Scope    string                          `json:"scope"`
	Files    map[string]*MotivationFileRef   `json:"files"`
	Data     map[string]MotivationResultData `json:"data"`
}

// MotivationAction is an action: all the stores (All), a list of them (Stores) or groups (Groups). Status: draft,
// planned, active, finished (by the dates once published).
type MotivationAction struct {
	ID          int64             `json:"id"`
	Name        string            `json:"name"`
	From        string            `json:"from"`
	To          string            `json:"to"`
	Note        string            `json:"note"`
	All         bool              `json:"all"`
	Stores      []string          `json:"stores"`
	Groups      []MotivationGroup `json:"groups"`
	Items       []MotivationItem  `json:"items"`
	Widget      MotivationWidget  `json:"widget"`
	Results     MotivationResults `json:"results"`
	Status      string            `json:"status"`
	PublishedAt string            `json:"published_at"`
	PublishedBy string            `json:"published_by"`
	UpdatedAt   string            `json:"updated_at"`
	UpdatedBy   string            `json:"updated_by"`
}

// MotivationList is the section «Мотивационные акции»: the actions, the stores to choose from, today.
type MotivationList struct {
	Actions []MotivationAction `json:"actions"`
	Stores  []SalesPlanStore   `json:"stores"`
	Today   string             `json:"today"`
}

// MotivationSave saves an action; Publish publishes a draft.
type MotivationSave struct {
	Action  MotivationAction `json:"action"`
	Publish bool             `json:"publish"`
}

// MotivationFileInput is an uploaded file.
type MotivationFileInput struct {
	Name    string `json:"name"`
	Content []byte `json:"content"`
}

// MotivationFile is the content of a file.
type MotivationFile struct {
	Name    string
	Type    string
	Content []byte
}

// MotivationProduct is a product found for an action.
type MotivationProduct struct {
	ID     string `json:"id"`
	Code   string `json:"code"`
	Name   string `json:"name"`
	Weight bool   `json:"weight"`
}

// MotivationCardItem is a product of an action with the pay of the group of the store.
type MotivationCardItem struct {
	Code string  `json:"code"`
	Name string  `json:"name"`
	Unit string  `json:"unit"`
	Pay  float64 `json:"pay"`
}

// MotivationMine is the result of the seller: the sales of the products of the action and the pay for them.
type MotivationMine struct {
	Sum  float64 `json:"sum"`
	Earn float64 `json:"earn"`
}

// MotivationCardResults is what «итоги» opens for the store: the rows of its group (or of the action) by Template, or
// a ready File.
type MotivationCardResults struct {
	Mode     string                `json:"mode"`
	Template string                `json:"template"`
	File     *MotivationFileRef    `json:"file"`
	Rows     []MotivationResultRow `json:"rows"`
}

// MotivationCard is an action on the widget of a store today: State "run" (the conditions; before the start too) or
// "results". Name: the short name of the widget (the name of the action when empty); Group: the group of the store.
type MotivationCard struct {
	ID          int64                  `json:"id"`
	Name        string                 `json:"name"`
	Title       string                 `json:"title"`
	From        string                 `json:"from"`
	To          string                 `json:"to"`
	Note        string                 `json:"note"`
	Sub         string                 `json:"sub"`
	Image       *MotivationFileRef     `json:"image"`
	Background  string                 `json:"background"`
	Show        MotivationShow         `json:"show"`
	Details     string                 `json:"details"`
	DetailsFile *MotivationFileRef     `json:"details_file"`
	Group       string                 `json:"group"`
	Items       []MotivationCardItem   `json:"items"`
	State       string                 `json:"state"`
	Mine        *MotivationMine        `json:"mine"`
	Results     *MotivationCardResults `json:"results"`
}

// MotivationCards is the widget of a store.
type MotivationCards struct {
	Today string           `json:"today"`
	Cards []MotivationCard `json:"cards"`
}
