// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 alibaba/open-code-review Contributors

//go:build linux || darwin

package main

import (
	"bytes"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"syscall"

	"golang.org/x/sys/unix"
)

func checkBatchFile(_ *os.File, info os.FileInfo) error {
	st := info.Sys().(*syscall.Stat_t)
	if st.Nlink != 1 {
		return unsupportedBatchConfig("the file has multiple hard links")
	}
	if int(st.Uid) != os.Geteuid() || info.Mode()&0o200 == 0 || info.Mode()&(os.ModeSetuid|os.ModeSetgid|os.ModeSticky) != 0 {
		return unsupportedBatchConfig("the file has special ownership or permissions")
	}
	return nil
}

// A label inherited from the directory (for example, SELinux) is ordinary
// when a replacement inherits exactly the same value. Never copy attributes.
func batchAttributes(file *os.File) (map[string]string, error) {
	fd := int(file.Fd())
	n, err := unix.Flistxattr(fd, nil)
	if errors.Is(err, unix.ENOTSUP) || err == nil && n == 0 {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	names := make([]byte, n)
	n, err = unix.Flistxattr(fd, names)
	if err != nil {
		return nil, err
	}
	attrs := make(map[string]string)
	for name := range bytes.SplitSeq(bytes.TrimSuffix(names[:n], []byte{0}), []byte{0}) {
		key := string(name)
		size, err := unix.Fgetxattr(fd, key, nil)
		if err != nil {
			return nil, err
		}
		value := make([]byte, size)
		size, err = unix.Fgetxattr(fd, key, value)
		if err != nil {
			return nil, err
		}
		if size > len(value) {
			return nil, errConfigChanged
		}
		attrs[key] = string(value[:size])
	}
	return attrs, nil
}

func checkBatchReplacement(source, tmp *os.File) (err error) {
	defer func() {
		if errors.Is(err, errors.ErrUnsupported) {
			err = unsupportedBatchConfig(err.Error())
		}
	}()
	next, err := tmp.Stat()
	if err != nil {
		return err
	}
	if next.Mode().Perm() != 0o600 {
		return unsupportedBatchConfig("the temporary file is not private")
	}
	if err := compareBatchSecurity(source, tmp); err != nil || source == nil {
		return err
	}
	original, err := source.Stat()
	if err != nil {
		return err
	}
	if original.Sys().(*syscall.Stat_t).Gid != next.Sys().(*syscall.Stat_t).Gid {
		return unsupportedBatchConfig("the replacement would change the file group")
	}
	oldAttrs, err := batchAttributes(source)
	if err != nil {
		return err
	}
	newAttrs, err := batchAttributes(tmp)
	if err != nil {
		return err
	}
	if !maps.Equal(oldAttrs, newAttrs) {
		return unsupportedBatchConfig("the replacement would change extended file attributes")
	}
	return nil
}

func publishConfigFile(path, target string, source *os.File, info os.FileInfo, before, data []byte) (err error) {
	if source != nil {
		if err := checkBatchFile(source, info); err != nil {
			return err
		}
	}
	tmp, err := os.CreateTemp(filepath.Dir(target), ".config-*.tmp")
	if err != nil {
		return batchFilesystemError(err)
	}
	published := false
	defer func() {
		if !published {
			if cleanupErr := os.Remove(tmp.Name()); cleanupErr != nil && !os.IsNotExist(cleanupErr) {
				err = errors.Join(err, cleanupErr)
			}
		}
	}()
	tmpInfo, err := tmp.Stat()
	if err == nil {
		err = checkBatchReplacement(source, tmp)
	}
	if err == nil {
		_, err = tmp.Write(data)
	}
	if err == nil {
		err = tmp.Sync()
	}
	if err == nil {
		err = confirmConfigTarget(path, target, source, tmp, before)
	}
	if err = errors.Join(err, tmp.Close()); err != nil {
		return err
	}
	if staged, err := os.Lstat(tmp.Name()); err != nil || !os.SameFile(tmpInfo, staged) {
		published = true // The path no longer names our temporary file.
		return fmt.Errorf("temporary configuration was replaced: %s", tmp.Name())
	}
	if source == nil {
		err = publishNewBatchFile(tmp.Name(), target)
	} else {
		err = os.Rename(tmp.Name(), target)
	}
	if os.IsExist(err) {
		return errConfigChanged
	}
	published = err == nil
	return batchFilesystemError(err)
}

// Older CLIs do not take the sidecar lock. Reject any observable change to
// the link, file identity, layout or bytes before publishing.
func confirmConfigTarget(path, target string, source, tmp *os.File, before []byte) error {
	if err := verifyConfigSnapshot(path, target, source, before); err != nil || source == nil {
		return err
	}
	now, err := source.Stat()
	if err != nil {
		return err
	}
	if err := checkBatchFile(source, now); err != nil {
		return err
	}
	return checkBatchReplacement(source, tmp)
}
