//go:build !darwin && !linux

package services

import "context"

// Listeners reads nothing on a platform with no reader: no server started
// outside is found, and a taken port is reported without its holder.
func Listeners(context.Context) ([]Listener, error) { return nil, nil }
