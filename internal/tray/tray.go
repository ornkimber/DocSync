// Package tray isolates the optional desktop shell from the daemon core.
package tray

import "context"

type Status struct {
	Paused, BrowserConnected bool
	Pending                  int
}
type Actions struct {
	Dashboard, Repository, Logs func() error
	Sync                        func() error
	Pause                       func(bool) error
	Status                      func() (Status, error)
	Quit                        func()
	Report                      func(error)
}

func Run(ctx context.Context, a Actions) { run(ctx, a) }
