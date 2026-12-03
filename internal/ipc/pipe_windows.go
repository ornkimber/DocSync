//go:build windows

package ipc

import (
	"context"
	"fmt"
	"github.com/Microsoft/go-winio"
	"golang.org/x/sys/windows"
	"net"
)

// Directory identity fences aliases too: casing, junctions, symlinks and short
// Windows paths must not allow another daemon to recover the same database.
func homeIdentity(home string) (string, error) {
	name, err := windows.UTF16PtrFromString(home)
	if err != nil {
		return "", err
	}
	handle, err := windows.CreateFile(name, 0, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE, nil, windows.OPEN_EXISTING, windows.FILE_FLAG_BACKUP_SEMANTICS, 0)
	if err != nil {
		return "", err
	}
	defer windows.CloseHandle(handle)
	var info windows.ByHandleFileInformation
	if err = windows.GetFileInformationByHandle(handle, &info); err != nil {
		return "", err
	}
	return fmt.Sprintf("%08x:%08x:%08x", info.VolumeSerialNumber, info.FileIndexHigh, info.FileIndexLow), nil
}

func userKey() (string, error) {
	token := windows.GetCurrentProcessToken()
	user, err := token.GetTokenUser()
	if err != nil {
		return "", err
	}
	return user.User.Sid.String(), nil
}
func endpoint(home string) (string, error) {
	key, err := homeKey(home)
	return `\\.\pipe\docsync-` + key, err
}
func Listen(home string) (net.Listener, error) {
	name, err := endpoint(home)
	if err != nil {
		return nil, err
	}
	sid, err := userKey()
	if err != nil {
		return nil, err
	}
	// Deny NETWORK, permit only this user's SID, disable inherited ACLs.
	return winio.ListenPipe(name, &winio.PipeConfig{SecurityDescriptor: "D:P(D;;GA;;;NU)(A;;GA;;;" + sid + ")", InputBufferSize: 65536, OutputBufferSize: 65536})
}
func Dial(ctx context.Context, home string) (net.Conn, error) {
	name, err := endpoint(home)
	if err != nil {
		return nil, err
	}
	return winio.DialPipeContext(ctx, name)
}
