package ledger

// The outcomes of a ParentDelivered row.
const (
	ParentLeft    = "" // left open, for the janitor and the board's next moves
	ParentClosed  = "closed"
	ParentKept    = "kept"    // a person passed --keep-parent
	ParentSettled = "settled" // the janitor found it closed already
)
