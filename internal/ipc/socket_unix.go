//go:build !windows

package ipc

import (
	"context"
	"errors"
	"net"
	"os"
	"path/filepath"
	"strconv"
)

func userKey() (string, error) { return strconv.Itoa(os.Getuid()), nil }
func homeIdentity(home string) (string, error) {
	absolute, err := filepath.Abs(home)
	if err != nil {
		return "", err
	}
	return filepath.EvalSymlinks(absolute)
}
func endpoint(home string) (string, error) {
	absolute, err := filepath.Abs(home)
	return filepath.Join(absolute, "docsync.sock"), err
}
func Listen(home string) (net.Listener, error) {
	name, err := endpoint(home)
	if err != nil {
		return nil, err
	}
	if err = os.MkdirAll(home, 0700); err != nil {
		return nil, err
	}
	if _, err = os.Lstat(name); err == nil {
		return nil, errors.New("IPC socket already exists; verify no daemon is running before removing stale socket")
	}
	listener, err := net.Listen("unix", name)
	if err != nil {
		return nil, err
	}
	if err = os.Chmod(name, 0600); err != nil {
		listener.Close()
		return nil, err
	}
	return listener, nil
}
func Dial(ctx context.Context, home string) (net.Conn, error) {
	name, err := endpoint(home)
	if err != nil {
		return nil, err
	}
	return (&net.Dialer{}).DialContext(ctx, "unix", name)
}
