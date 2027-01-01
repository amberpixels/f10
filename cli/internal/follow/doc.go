// Package follow records what a read of the host or the tracker found
// moved, as request_changed, task_status_changed and task_size_set ledger rows, and
// lays the first two over a saved board. It alone decides whether a read is a
// change, so the poller, the watcher, the board and the Day agree.
package follow
