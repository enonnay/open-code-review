// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 alibaba/open-code-review Contributors

package main

import (
	"bytes"
	"os"
	"syscall"
	"unsafe"

	"golang.org/x/sys/unix"
)

// Darwin stores ACLs separately from the extended attributes. Ask the kernel
// for the required buffer size before reading the security payload.
func batchACL(file *os.File) ([]byte, error) {
	attrs := unix.Attrlist{Bitmapcount: unix.ATTR_BIT_MAP_COUNT, Commonattr: unix.ATTR_CMN_EXTENDED_SECURITY}
	var header [3]uint32
	_, _, err := unix.Syscall6(unix.SYS_FGETATTRLIST, file.Fd(), uintptr(unsafe.Pointer(&attrs)),
		uintptr(unsafe.Pointer(&header)), unsafe.Sizeof(header), unix.FSOPT_REPORT_FULLSIZE, 0)
	if err != 0 {
		return nil, err
	}
	if header[2] == 0 {
		return nil, nil
	}
	data := make([]byte, header[0])
	_, _, err = unix.Syscall6(unix.SYS_FGETATTRLIST, file.Fd(), uintptr(unsafe.Pointer(&attrs)),
		uintptr(unsafe.Pointer(&data[0])), uintptr(len(data)), unix.FSOPT_REPORT_FULLSIZE, 0)
	if err != 0 {
		return nil, err
	}
	return data, nil
}

func compareBatchSecurity(source, tmp *os.File) error {
	next, err := batchACL(tmp)
	if err != nil {
		return err
	}
	if source == nil {
		if len(next) != 0 {
			return unsupportedBatchConfig("the temporary file inherits an ACL")
		}
		return nil
	}
	previous, err := batchACL(source)
	if err != nil {
		return err
	}
	if !bytes.Equal(previous, next) {
		return unsupportedBatchConfig("the replacement would change the file ACL")
	}
	a, err := source.Stat()
	if err != nil {
		return err
	}
	b, err := tmp.Stat()
	if err != nil {
		return err
	}
	if a.Sys().(*syscall.Stat_t).Flags != b.Sys().(*syscall.Stat_t).Flags {
		return unsupportedBatchConfig("the replacement would change file flags")
	}
	return nil
}

func publishNewBatchFile(temp, target string) error {
	return unix.RenamexNp(temp, target, unix.RENAME_EXCL)
}
