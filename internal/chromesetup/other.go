//go:build !windows

package chromesetup

import "errors"

const Supported = false

func (*Setup) Connect(string) error { return errors.New("Chrome setup requires Windows") }
