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

// PickerInput creates or changes a picker.
type PickerInput struct {
	Name  string `json:"name"`
	Badge string `json:"badge"`
}

// ExecutorCreated is a new executor: the user made for it with the token and the PIN to hand over.
type ExecutorCreated struct {
	ID int64 `json:"id"`
	UserCredentials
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
