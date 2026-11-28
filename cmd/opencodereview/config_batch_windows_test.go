// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 alibaba/open-code-review Contributors

package main

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unsafe"

	"golang.org/x/sys/windows"
)

func probeBatchVolume(file *os.File, _ bool) error {
	root, err := windows.UTF16PtrFromString(filepath.VolumeName(file.Name()) + `\`)
	if err != nil {
		return err
	}
	if windows.GetDriveType(root) == windows.DRIVE_REMOTE {
		return errors.ErrUnsupported
	}
	var flags uint32
	if err := windows.GetVolumeInformationByHandle(windows.Handle(file.Fd()), nil, 0, nil, nil, &flags, nil, 0); err != nil {
		return err
	}
	if flags&windows.FILE_SUPPORTS_TRANSACTIONS == 0 {
		return errors.ErrUnsupported
	}
	// A volume can advertise TxF with its transaction resource manager inactive.
	// Open a disposable sibling for writing; closing the transaction discards it.
	for _, proc := range []*windows.LazyProc{createTransaction, createFileTransacted, commitTransaction} {
		if err := proc.Find(); err != nil {
			if errors.Is(err, windows.ERROR_MOD_NOT_FOUND) || errors.Is(err, windows.ERROR_PROC_NOT_FOUND) {
				return errors.ErrUnsupported
			}
			return err
		}
	}
	tx, _, err := createTransaction.Call(0, 0, 0, 0, 0, 0, 0)
	if windows.Handle(tx) == windows.InvalidHandle {
		return err
	}
	defer windows.CloseHandle(windows.Handle(tx))
	path, err := batchWindowsPath(file.Name() + ".txf")
	if err != nil {
		return err
	}
	h, _, err := createFileTransacted.Call(uintptr(unsafe.Pointer(&path[0])), windows.GENERIC_WRITE, windows.FILE_SHARE_READ,
		0, windows.CREATE_NEW, windows.FILE_ATTRIBUTE_NORMAL, 0, tx, 0, 0)
	if windows.Handle(h) == windows.InvalidHandle {
		switch err {
		case windows.ERROR_RM_NOT_ACTIVE, windows.ERROR_TRANSACTIONS_UNSUPPORTED_REMOTE, windows.ERROR_TRANSACTIONAL_OPEN_NOT_ALLOWED, windows.ERROR_EFS_NOT_ALLOWED_IN_TRANSACTION,
			windows.ERROR_INVALID_FUNCTION, windows.ERROR_NOT_SUPPORTED:
			return errors.ErrUnsupported
		}
		return err
	}
	return windows.CloseHandle(windows.Handle(h))
}

func TestConfigSetBatchWindowsStreams(t *testing.T) {
	dir := t.TempDir()
	if !supportsBatchConfig(t, dir, true) {
		t.Skip("the temporary volume lacks local NTFS transactions")
	}
	setTestHome(t, dir)
	path, err := defaultConfigPath()
	if err != nil {
		t.Fatal(err)
	}
	if err := runConfigSet("provider", "openai", "model", "first"); err != nil {
		t.Fatal(err)
	}
	// A reader that shares writes can stay open throughout the transaction.
	reader, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	original, err := reader.Stat()
	if err != nil {
		t.Fatal(err)
	}
	if err := runConfigSet("provider", "openai", "model", "second"); err != nil {
		t.Fatal(err)
	}
	if current, err := os.Stat(path); err != nil || !os.SameFile(original, current) {
		t.Fatalf("existing profile (including its audit policy) must keep its file identity: %v", err)
	}
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	stream := path + ":annotation"
	if err := os.WriteFile(stream, []byte("keep"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := runConfigSet("provider", "openai", "model", "third"); err == nil || !strings.Contains(err.Error(), "one key/value pair") {
		t.Fatalf("batch with a named stream: %v", err)
	}
	if after, err := os.ReadFile(path); err != nil || !bytes.Equal(after, before) {
		t.Fatalf("config changed after refused batch: %q, %v", after, err)
	}
	if err := runConfigSet("model", "single"); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(stream); err != nil || string(data) != "keep" {
		t.Fatalf("named stream after single-field save: %q, %v", data, err)
	}
}
