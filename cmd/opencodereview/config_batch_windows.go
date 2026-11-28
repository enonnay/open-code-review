// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 alibaba/open-code-review Contributors

package main

import (
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	ktm                  = windows.NewLazySystemDLL("KtmW32.dll")
	createTransaction    = ktm.NewProc("CreateTransaction")
	commitTransaction    = ktm.NewProc("CommitTransaction")
	createFileTransacted = windows.NewLazySystemDLL("kernel32.dll").NewProc("CreateFileTransactedW")
)

func checkBatchFile(file *os.File, _ os.FileInfo) error {
	h := windows.Handle(file.Fd())
	var info windows.ByHandleFileInformation
	if err := windows.GetFileInformationByHandle(h, &info); err != nil {
		return err
	}
	if info.NumberOfLinks != 1 || info.FileAttributes & ^uint32(windows.FILE_ATTRIBUTE_NORMAL|windows.FILE_ATTRIBUTE_ARCHIVE) != 0 {
		return unsupportedBatchConfig("file has multiple hard links or special Windows attributes")
	}
	// FILE_STREAM_INFO is a linked list. An ordinary file has just its
	// unnamed data stream. A longer list can also overflow this small buffer.
	var stream struct {
		Next, NameBytes  uint32
		Size, Allocation int64
		Name             [8]uint16
	}
	err := windows.GetFileInformationByHandleEx(h, windows.FileStreamInfo, (*byte)(unsafe.Pointer(&stream)), uint32(unsafe.Sizeof(stream)))
	switch err {
	case nil:
		if stream.Next == 0 && stream.NameBytes == 14 && windows.UTF16ToString(stream.Name[:]) == "::$DATA" {
			return nil
		}
	case windows.ERROR_MORE_DATA, windows.ERROR_INSUFFICIENT_BUFFER, windows.ERROR_HANDLE_EOF,
		windows.ERROR_INVALID_FUNCTION, windows.ERROR_NOT_SUPPORTED:
	default:
		return err
	}
	return unsupportedBatchConfig("cannot verify a single unnamed Windows data stream")
}

// Keep the same file object, including SACL entries a regular user cannot
// inspect. TxF stages writes privately until commit and rolls them back when
// an uncommitted transaction is closed. No sibling file is needed.
func publishConfigFile(path, target string, source *os.File, original os.FileInfo, before, data []byte) error {
	for _, proc := range []*windows.LazyProc{createTransaction, createFileTransacted, commitTransaction} {
		if err := proc.Find(); err != nil {
			return unsupportedBatchConfig("Windows file transactions are unavailable")
		}
	}
	tx, _, err := createTransaction.Call(0, 0, 0, 0, 0, 0, 0)
	if windows.Handle(tx) == windows.InvalidHandle {
		return err
	}
	defer windows.CloseHandle(windows.Handle(tx))
	to, err := batchWindowsPath(target)
	if err != nil {
		return err
	}
	// Some network providers accept CreateFileTransacted but do not participate
	// in the transaction. Verify the volume before even creating a new file.
	volume := make([]uint16, len(to)+1)
	if err := windows.GetVolumePathName(&to[0], &volume[0], uint32(len(volume))); err != nil {
		return batchFilesystemError(err)
	}
	if windows.GetDriveType(&volume[0]) == windows.DRIVE_REMOTE {
		return unsupportedBatchConfig("Windows file transactions require a local volume")
	}
	var flags uint32
	if err := windows.GetVolumeInformation(&volume[0], nil, 0, nil, nil, &flags, nil, 0); err != nil {
		return batchFilesystemError(err)
	}
	if flags&windows.FILE_SUPPORTS_TRANSACTIONS == 0 {
		return unsupportedBatchConfig("the volume does not support Windows file transactions")
	}
	disposition := uint32(windows.OPEN_EXISTING)
	var sa *windows.SecurityAttributes
	if source == nil {
		disposition = windows.CREATE_NEW
		user, err := windows.GetCurrentProcessToken().GetTokenUser()
		if err != nil {
			return err
		}
		sd, err := windows.SecurityDescriptorFromString("D:P(A;;FA;;;" + user.User.Sid.String() + ")")
		if err != nil {
			return err
		}
		sa = &windows.SecurityAttributes{Length: uint32(unsafe.Sizeof(windows.SecurityAttributes{})), SecurityDescriptor: sd}
	}
	h, _, err := createFileTransacted.Call(uintptr(unsafe.Pointer(&to[0])), windows.GENERIC_READ|windows.GENERIC_WRITE,
		windows.FILE_SHARE_READ, uintptr(unsafe.Pointer(sa)), uintptr(disposition), windows.FILE_FLAG_OPEN_REPARSE_POINT, 0, tx, 0, 0)
	if windows.Handle(h) == windows.InvalidHandle {
		switch err {
		case windows.ERROR_RM_NOT_ACTIVE, windows.ERROR_TRANSACTIONS_UNSUPPORTED_REMOTE, windows.ERROR_TRANSACTIONAL_OPEN_NOT_ALLOWED, windows.ERROR_EFS_NOT_ALLOWED_IN_TRANSACTION,
			windows.ERROR_INVALID_FUNCTION, windows.ERROR_NOT_SUPPORTED:
			return unsupportedBatchConfig("the volume does not support Windows file transactions")
		case windows.ERROR_FILE_EXISTS, windows.ERROR_ALREADY_EXISTS:
			return errConfigChanged
		}
		return batchFilesystemError(&os.PathError{Op: "open transaction", Path: target, Err: err})
	}
	file := os.NewFile(h, target)
	err = func() error {
		if source == nil {
			actual, err := windows.GetSecurityInfo(windows.Handle(h), windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION)
			if err != nil {
				return err
			}
			if want := sa.SecurityDescriptor.String(); want == "" || actual.String() != want {
				return unsupportedBatchConfig("the volume cannot protect new configuration files")
			}
		} else {
			opened, err := file.Stat()
			if err != nil || !os.SameFile(original, opened) {
				return errConfigChanged
			}
			if err := checkBatchFile(file, opened); err != nil {
				return err
			}
			latest, err := io.ReadAll(file)
			if err != nil {
				return err
			}
			if !bytes.Equal(before, latest) {
				return errConfigChanged
			}
		}
		if _, err := file.WriteAt(data, 0); err != nil {
			return err
		}
		return file.Truncate(int64(len(data)))
	}()
	if err = errors.Join(err, file.Close()); err != nil {
		return err
	}
	current, err := configSetTarget(path)
	if err != nil || current != target {
		return errConfigChanged
	}
	if ok, _, err := commitTransaction.Call(tx); ok == 0 {
		return err
	}
	return nil
}

func batchWindowsPath(path string) ([]uint16, error) {
	path, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	switch {
	case strings.HasPrefix(path, `\\?\`), strings.HasPrefix(path, `\\.\`):
	case strings.HasPrefix(path, `\\`):
		path = `\\?\UNC\` + path[2:]
	default:
		path = `\\?\` + path
	}
	return windows.UTF16FromString(path)
}
