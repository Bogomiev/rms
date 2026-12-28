package models

// RequestReason is a typical reason a store chooses in a request of a kind (Enabled — for the new ones). Other is
// «Другое»: always there, with a comment of the store, decided by the office. Requests — how many requests have it.
type RequestReason struct {
	ID       int64  `json:"id"`
	Kind     string `json:"kind"`
	Name     string `json:"name"`
	Enabled  bool   `json:"enabled"`
	Other    bool   `json:"other"`
	Requests int    `json:"requests"`
}

type RequestReasonInput struct {
	Kind    string `json:"kind"`
	Name    string `json:"name"`
	Enabled bool   `json:"enabled"`
}

// The condition of a rule on the shelf life: by the rule of the product (LifeItem) or the days left (LifeDays).
const (
	LifeItem = "item"
	LifeDays = "days"
)

// RequestRuleInput is a rule of the automatic approval of the requests of a kind: the request has one of Reasons and
// meets the conditions — the shelf life (Life, Days), a photo, the sum not above MaxSum (nil — any). It is approved
// Delay minutes after it is sent, a markdown — with Discount; Review — it is shown to the office for the check.
type RequestRuleInput struct {
	Kind     string   `json:"kind"`
	Enabled  bool     `json:"enabled"`
	Default  bool     `json:"default"`
	Reasons  []int64  `json:"reasons"`
	Life     string   `json:"life"`
	Days     *int     `json:"days"`
	Photo    bool     `json:"photo"`
	MaxSum   *float64 `json:"max_sum"`
	Discount *int     `json:"discount"`
	Review   bool     `json:"review"`
	Delay    int      `json:"delay"`
}

// RequestRule is a rule with its code (У-1, В-1, С-1), how many requests it approved in the last 7 days and how many
// of these approvals the office cancelled (Undone); Used — it has ever approved one, such a rule is not deleted.
type RequestRule struct {
	ID   int64  `json:"id"`
	Code string `json:"code"`
	RequestRuleInput
	Hits   int  `json:"hits"`
	Undone int  `json:"undone"`
	Used   bool `json:"used"`
}

// DiscountVariants are the discounts of a markdown the office chooses from; Default — the index of the one offered first.
type DiscountVariants struct {
	List    []DiscountVariant `json:"list"`
	Default int               `json:"default"`
}

type DiscountVariant struct {
	Name    string `json:"name"`
	Percent int    `json:"percent"`
	On      bool   `json:"on"`
}

// RequestRules is the reasons, the rules and the discounts of «Правила и сроки»; On — the stores choose a reason and
// the rules approve the requests (off — any markdown is approved after a while as before).
type RequestRules struct {
	On        bool             `json:"on"`
	Reasons   []RequestReason  `json:"reasons"`
	Rules     []RequestRule    `json:"rules"`
	Discounts DiscountVariants `json:"discounts"`
}

// StoreReasons is what the form of a store offers: Required — a reason is chosen (the rules are on).
type StoreReasons struct {
	Required bool            `json:"required"`
	Reasons  []RequestReason `json:"reasons"`
}

// RequestFacts is what the rules look at in a pending request: the reason, the days left to the expiry, the photos, the
// sum by the current price (nil — no price), the minutes it waits, and the part of the rules of the product in force for
// its kind (Mode empty — not set, Days — of the part, Rule — the rule chosen for the product, 0 — the default one).
type RequestFacts struct {
	ID       int64
	Kind     string
	Reason   int64
	Left     int
	Photos   int
	Sum      *float64
	Waits    float64
	StatusAt string
	Manual   bool
	Judged   bool
	Mode     string
	Days     int
	Rule     int64
}

// RequestVerdict is how the rules look at a pending request: the rule for it (nil — the kind has none), why RMS does not
// approve it whatever the conditions (Blocked: unset — the product has no rule, office — the office approves by the rule
// of the product, off — the rule is off, none — no rule, manual — the office took it over, judged — looked at already)
// and the conditions with their results.
type RequestVerdict struct {
	Rule    *RequestRule   `json:"rule"`
	Blocked string         `json:"blocked"`
	Checks  []RequestCheck `json:"checks"`
}

// RequestCheck is a condition of a rule: reason, life, photo or sum.
type RequestCheck struct {
	Kind string `json:"kind"`
	OK   bool   `json:"ok"`
}

// RequestRuleTest is how many requests of the kind wait for approval and how many of them meet the rule.
type RequestRuleTest struct {
	All  int `json:"all"`
	Fits int `json:"fits"`
}
