package models

import "github.com/google/uuid"

// TaskServiceShelfLife is the store task «Контроль сроков годности».
const TaskServiceShelfLife = "shelf_life"

// ShelfLifeRule is the rules of a group of the own product hierarchy (loaded in the administration) or of a product: a part not set (nil) is taken
// from the nearest group above.
type ShelfLifeRule struct {
	// Accept: the least share of the shelf life left (mode "pct", value — percent) or days left ("days") a batch is
	// accepted with.
	Accept *ShelfLifeAccept `json:"accept,omitempty"`
	// Task: the product goes to the store task always, when the shelf life left is below Days ("left") or by hand.
	Task *ShelfLifeTaskRule `json:"task,omitempty"`
	// Return: not accepted (none), by the approval of the office (approve) or approved automatically (auto), not
	// later than Days before the expiry.
	Return *ShelfLifeReturn `json:"return,omitempty"`
	// Markdown: none, approve or auto starting Days before the expiry, by the scheme Scheme (0 — none: the discount is
	// given by the approval).
	Markdown *ShelfLifeMarkdown `json:"markdown,omitempty"`
	// Writeoff: who utilizes (store, hand — handed over), whose the loss is (store, office), the compensation of the
	// supplier in percent (0 — none), by the approval of the office (approve, when empty too) or automatically (auto).
	// Rule of a part with the automatic approval — the rule approving the requests (0 — the default one of the kind).
	Writeoff *ShelfLifeWriteoff `json:"writeoff,omitempty"`
}

type ShelfLifeAccept struct {
	Mode  string `json:"mode"`
	Value int    `json:"value"`
}

type ShelfLifeTaskRule struct {
	Mode string `json:"mode"`
	Days int    `json:"days,omitempty"`
}

type ShelfLifeReturn struct {
	Mode string `json:"mode"`
	Days int    `json:"days,omitempty"`
	Rule int64  `json:"rule,omitempty"`
}

type ShelfLifeMarkdown struct {
	Mode   string `json:"mode"`
	Scheme int64  `json:"scheme,omitempty"`
	Days   int    `json:"days,omitempty"`
	Rule   int64  `json:"rule,omitempty"`
}

type ShelfLifeWriteoff struct {
	Utilization  string `json:"utilization"`
	Result       string `json:"result"`
	Compensation int    `json:"compensation"`
	Mode         string `json:"mode,omitempty"`
	Rule         int64  `json:"rule,omitempty"`
}

// MarkdownScheme is a scheme of the markdown: the first step from the start of the markdown (its days come from the
// rule), the next ones Days before the expiry.
type MarkdownScheme struct {
	ID    int64          `json:"id"`
	Steps []MarkdownStep `json:"steps"`
}

type MarkdownStep struct {
	Days    *int `json:"days,omitempty"`
	Percent int  `json:"percent"`
}

// ShelfLifeClass is a class of the shelf life of the producer: up to Days (the last one — any longer); a class not on
// gives its range to the next one on.
type ShelfLifeClass struct {
	Name string `json:"name"`
	Days *int   `json:"days,omitempty"`
	On   bool   `json:"on"`
}

// ShelfLifeSettings is the classes of the shelf life and the time the store task is due by (HH:MM).
type ShelfLifeSettings struct {
	Classes []ShelfLifeClass `json:"classes"`
	TaskDue string           `json:"task_due"`
}

// ShelfLifeSetup is the section «Настройка сроков годности»: the groups of the own hierarchy and the products of the
// assortment with their own rules (ParentID of a product — its node in the own hierarchy, nil — not in it), the
// schemes and the settings.
type ShelfLifeSetup struct {
	ShelfLifeSettings
	Schemes  []MarkdownScheme   `json:"schemes"`
	Groups   []ShelfLifeGroup   `json:"groups"`
	Products []ShelfLifeProduct `json:"products"`
}

type ShelfLifeGroup struct {
	ID       uuid.UUID     `json:"id"`
	ParentID *uuid.UUID    `json:"parent_id"`
	Code     string        `json:"code"`
	Name     string        `json:"name"`
	Level    int           `json:"level"`
	Rule     ShelfLifeRule `json:"rule"`
}

type ShelfLifeProduct struct {
	ID           uuid.UUID     `json:"id"`
	ParentID     *uuid.UUID    `json:"parent_id"`
	Code         string        `json:"code"`
	Name         string        `json:"name"`
	IsWeight     bool          `json:"is_weight"`
	StorageGroup string        `json:"storage_group"`
	ShelfLife    *int          `json:"shelf_life"`
	Rule         ShelfLifeRule `json:"rule"`
}

// ShelfLifeRuleInput replaces the rules of a group or a product (ShelfLife — of a product only).
type ShelfLifeRuleInput struct {
	ShelfLife *int          `json:"shelf_life"`
	Rule      ShelfLifeRule `json:"rule"`
}

// ShelfLifeRulesInput changes the rules of many products at once: the parts of Set become their own, the parts of Clear
// (accept, task, return, markdown, writeoff) are inherited again; the other parts and the shelf life stay.
type ShelfLifeRulesInput struct {
	Products []uuid.UUID   `json:"products"`
	Set      ShelfLifeRule `json:"set"`
	Clear    []string      `json:"clear"`
}

// ShelfLifeTask is the store screen of a task «Контроль сроков годности».
type ShelfLifeTask struct {
	TaskID       int64               `json:"task_id"`
	Status       string              `json:"status"`
	Start        string              `json:"start"`
	Due          string              `json:"due"`
	Today        string              `json:"today"`
	StoreID      uuid.UUID           `json:"store_id"`
	StoreName    string              `json:"store_name"`
	StoreAddress string              `json:"store_address"`
	Items        []ShelfLifeTaskItem `json:"items"`
}

// ShelfLifeTaskItem is a position of the task: the product with its shelf life and rules (as in force), the stock and
// the sales of a week (the last four weeks), the earliest date on sale found at the last control (Last), the dates
// found now (Lots; checked — saved) and the requests of the product in the store of the last 30 days.
type ShelfLifeTaskItem struct {
	ProductID    uuid.UUID          `json:"product_id"`
	Code         string             `json:"code"`
	Name         string             `json:"name"`
	IsWeight     bool               `json:"is_weight"`
	Marked       bool               `json:"marked"`
	Barcode      string             `json:"barcode"`
	StorageGroup string             `json:"storage_group"`
	Stock        *float64           `json:"stock"`
	SalesWeek    float64            `json:"sales_week"`
	Price        *float64           `json:"price"`
	ShelfLife    int                `json:"shelf_life"`
	Return       *ShelfLifeReturn   `json:"return"`
	Markdown     *ShelfLifeMarkdown `json:"markdown"`
	Steps        []MarkdownStep     `json:"steps"`
	Source       string             `json:"source"`
	Last         *ShelfLifeLast     `json:"last"`
	Lots         []ShelfLifeLot     `json:"lots"`
	CheckedAt    string             `json:"checked_at"`
	Requests     []ShelfLifeRequest `json:"requests"`
}

// ShelfLifeLast is the earliest date on sale found at the last control of the product in the store (Date — the day of
// the control) and the quantity with it.
type ShelfLifeLast struct {
	Date     string  `json:"date"`
	Produced string  `json:"produced"`
	Quantity float64 `json:"quantity"`
}

// ShelfLifeLot is a date found by the store: the production date, the quantity with it (0 — sold out) and the request
// made for it (Action markdown, return or writeoff with MarkdownID; none — on sale).
type ShelfLifeLot struct {
	Produced   string  `json:"produced"`
	Quantity   float64 `json:"quantity"`
	Action     string  `json:"action,omitempty"`
	MarkdownID *int64  `json:"markdown_id,omitempty"`
}

type ShelfLifeRequest struct {
	ID       int64   `json:"id"`
	Kind     string  `json:"kind"`
	Status   string  `json:"status"`
	Quantity float64 `json:"quantity"`
	Produced string  `json:"produced"`
	Created  string  `json:"created"`
	Discount *int    `json:"discount"`
}

// ShelfLifeItemInput saves the dates of a position.
type ShelfLifeItemInput struct {
	Lots []ShelfLifeLot `json:"lots"`
}

// ShelfLifeTaskRow is a store task «Контроль сроков годности» for «Контроль заданий»: the day, the status, the start
// (the first saved position) and the end (completed), the positions checked, the expired dates found and the dates
// given to a return, a markdown and a write-off.
type ShelfLifeTaskRow struct {
	TaskID    int64     `json:"task_id"`
	StoreID   uuid.UUID `json:"store_id"`
	StoreCode string    `json:"store_code"`
	StoreName string    `json:"store_name"`
	Date      string    `json:"date"`
	Manual    bool      `json:"manual"`
	Status    string    `json:"status"`
	Started   string    `json:"started"`
	Finished  string    `json:"finished"`
	Items     int       `json:"items"`
	Checked   int       `json:"checked"`
	Expired   int       `json:"expired"`
	Return    int       `json:"return"`
	Markdown  int       `json:"markdown"`
	Writeoff  int       `json:"writeoff"`
}

// ShelfLifeTasks is the store tasks of the last days (Today — the day of the stores; TaskDue — when a task is due).
type ShelfLifeTasks struct {
	Today   string             `json:"today"`
	TaskDue string             `json:"task_due"`
	Tasks   []ShelfLifeTaskRow `json:"tasks"`
}
