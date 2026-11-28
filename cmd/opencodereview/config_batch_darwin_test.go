// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 alibaba/open-code-review Contributors

package main

import (
	"os"

	"golang.org/x/sys/unix"
)

func probeBatchVolume(file *os.File, creating bool) error {
	if err := unix.Flock(int(file.Fd()), unix.LOCK_EX|unix.LOCK_NB); err != nil || !creating {
		return err
	}
	return unix.RenamexNp(file.Name(), file.Name()+".moved", unix.RENAME_EXCL)
}
