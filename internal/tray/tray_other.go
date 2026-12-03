//go:build !windows

package tray

import (
	"context"
	"errors"
)

func Open(string) error                  { return errors.New("desktop shell integration is available on Windows only") }
func run(ctx context.Context, a Actions) { <-ctx.Done() }
