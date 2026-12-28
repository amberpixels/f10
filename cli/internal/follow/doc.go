// Package follow records what a read of the host or the tracker found
// moved, as request_changed and task_status_changed ledger rows, and lays
// those rows over a saved board. It alone decides whether a read is a
// change, so the poller, the watcher, the board and the Day agree.
package follow
