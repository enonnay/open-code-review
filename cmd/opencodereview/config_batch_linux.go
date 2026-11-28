// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 alibaba/open-code-review Contributors

package main

import (
	"os"
	"unsafe"

	"golang.org/x/sys/unix"
)

type batchInodeAttrs struct {
	flags     int
	projectID int64 // -1 if the filesystem does not expose project IDs
}

func batchInodeAttributes(file *os.File) (batchInodeAttrs, error) {
	var attrs batchInodeAttrs
	flags, err := unix.IoctlGetInt(int(file.Fd()), unix.FS_IOC_GETFLAGS)
	if err == unix.ENOTTY || err == unix.EOPNOTSUPP {
		flags = 0
	} else if err == unix.EPERM || err == unix.EACCES {
		return attrs, unsupportedBatchConfig("permission denied inspecting filesystem flags")
	} else if err != nil {
		return attrs, err
	}
	const storage = 0x80000 | 0x10000000 // FS_EXTENT_FL and FS_INLINE_DATA_FL describe storage layout.
	attrs.flags = flags &^ storage
	// FS_IOC_FSGETXATTR is _IOR('X', 31, struct fsxattr). The _IOR direction
	// differs on Linux architectures, but is the same as FS_IOC_GETFLAGS.
	var fsx struct {
		_         [3]uint32
		projectID uint32
		_         [3]uint32
	}
	const fsGetXAttr = (unix.FS_IOC_GETFLAGS & 0xc0000000) | (unsafe.Sizeof(fsx) << 16) | ('X' << 8) | 31
	_, _, errno := unix.Syscall(unix.SYS_IOCTL, file.Fd(), fsGetXAttr, uintptr(unsafe.Pointer(&fsx)))
	switch errno {
	case 0:
		attrs.projectID = int64(fsx.projectID)
	case unix.ENOTTY, unix.EOPNOTSUPP:
		attrs.projectID = -1
	case unix.EPERM, unix.EACCES:
		return attrs, unsupportedBatchConfig("permission denied inspecting the file's project ID")
	default:
		return attrs, errno
	}
	return attrs, nil
}

func compareBatchSecurity(source, tmp *os.File) error {
	if source == nil {
		return nil // mode 0600 also masks named POSIX ACL entries
	}
	previous, err := batchInodeAttributes(source)
	if err != nil {
		return err
	}
	next, err := batchInodeAttributes(tmp)
	if err != nil {
		return err
	}
	if previous != next {
		return unsupportedBatchConfig("the replacement would change filesystem flags or the project ID")
	}
	return nil
}

func publishNewBatchFile(temp, target string) error {
	err := unix.Renameat2(unix.AT_FDCWD, temp, unix.AT_FDCWD, target, unix.RENAME_NOREPLACE)
	if err == unix.EINVAL {
		return unsupportedBatchConfig("the filesystem does not support exclusive rename")
	}
	return err
}
