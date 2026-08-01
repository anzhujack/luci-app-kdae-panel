//go:build !linux

package daeinstall

import "os"

func preserveFileOwner(_ string, _ os.FileInfo) error {
	return nil
}
