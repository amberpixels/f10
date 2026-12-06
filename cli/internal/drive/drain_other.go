//go:build !unix

package drive

import "os"

// WatchDrain catches nothing here: there is no daemon to drain a drive.
func WatchDrain(bool) (<-chan os.Signal, func()) { return nil, func() {} }

// WatchNudge catches nothing here: there is no daemon to nudge a drive.
func WatchNudge(bool) (<-chan os.Signal, func()) { return nil, func() {} }
