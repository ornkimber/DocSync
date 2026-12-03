//go:build windows

package core

// Windows file handles are flushed before replacement. Opening a directory for
// fsync is not supported by os.File.Sync; startup reconciliation repairs gaps.
func syncDirectory(string) error { return nil }
