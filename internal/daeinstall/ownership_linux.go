//go:build linux

package daeinstall

import (
	"fmt"
	"os"
	"syscall"
)

func preserveFileOwner(path string, source os.FileInfo) error {
	stat, ok := source.Sys().(*syscall.Stat_t)
	if !ok {
		return fmt.Errorf("读取原 dae 所有者失败")
	}
	if err := os.Chown(path, int(stat.Uid), int(stat.Gid)); err != nil {
		return fmt.Errorf("保留原 dae 所有者: %w", err)
	}
	return nil
}
