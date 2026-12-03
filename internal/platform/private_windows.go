//go:build windows

package platform

import (
	"golang.org/x/sys/windows"
)

// PrivateHome establishes an inheritable current-user-only ACL on DocSync's
// dedicated runtime directory. Unlike chmod, this protects Windows files.
func PrivateHome(home string) error {
	if err := checkHome(home); err != nil {
		return err
	}
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return err
	}
	sd, err := windows.SecurityDescriptorFromString("D:P(A;OICI;FA;;;" + user.User.Sid.String() + ")")
	if err != nil {
		return err
	}
	acl, _, err := sd.DACL()
	if err != nil {
		return err
	}
	if err = windows.SetNamedSecurityInfo(home, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION|windows.PROTECTED_DACL_SECURITY_INFORMATION, nil, nil, acl, nil); err != nil {
		return err
	}
	return markHome(home)
}
