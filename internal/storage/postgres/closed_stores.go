package postgres

// A store closed in 1C has its name starting with «ЯЯЯ». The sales plans, the equipment and the counts of the stores
// of the stoppers leave such stores out: they are not listed, their plans and sales are not counted and not taken
// as the base of a new plan.
func closedStore(alias string) string { return alias + `.name ~ '^\s*[Яя]{3}'` }

// closedStoreIDs is the subquery of the ids of the closed stores.
var closedStoreIDs = `(SELECT cs.id FROM stores cs WHERE ` + closedStore("cs") + `)`
