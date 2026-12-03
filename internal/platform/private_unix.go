//go:build !windows

package platform

import "os"

func PrivateHome(home string) error {
	if err := checkHome(home); err != nil {
		return err
	}
	if err := os.Chmod(home, 0700); err != nil {
		return err
	}
	return markHome(home)
}
