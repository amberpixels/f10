package ledger

// The outcomes of a ParentDelivered row.
const (
	ParentLeft    = "" // left open, for the janitor and the board's next moves
	ParentClosed  = "closed"
	ParentUnread  = "unread"  // could not be checked, for the janitor to try again
	ParentKept    = "kept"    // a person passed --keep-parent
	ParentSettled = "settled" // the janitor found it closed already
)
