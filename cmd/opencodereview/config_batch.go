// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 alibaba/open-code-review Contributors

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"syscall"
	"time"

	"github.com/alibaba/open-code-review/internal/filelock"
)

type batchLayoutError string

func (e batchLayoutError) Error() string {
	return fmt.Sprintf("cannot replace this configuration atomically (%s); use ocr config set with one key/value pair at a time", string(e))
}

func unsupportedBatchConfig(reason string) error { return batchLayoutError(reason) }

// Never retry an I/O, synchronization or cleanup failure by truncating the live file.
func batchFilesystemError(err error) error {
	if errors.Is(err, os.ErrPermission) || errors.Is(err, errors.ErrUnsupported) ||
		errors.Is(err, syscall.EROFS) || errors.Is(err, syscall.EBUSY) || errors.Is(err, syscall.EXDEV) {
		return unsupportedBatchConfig(err.Error())
	}
	return err
}

func batchLayoutOnly(err error) bool {
	if joined, ok := err.(interface{ Unwrap() []error }); ok {
		for _, cause := range joined.Unwrap() {
			if !batchLayoutOnly(cause) {
				return false
			}
		}
		return true
	}
	var layout batchLayoutError
	return errors.As(err, &layout)
}

var errConfigChanged = errors.New("configuration changed during save; retry the operation")

// Resolve an existing profile link to its target. A missing ordinary file may
// be created, but an existing link with a missing target needs single-field set.
func configSetTarget(path string) (string, error) {
	target, err := filepath.EvalSymlinks(path)
	if err == nil {
		return target, nil
	}
	if _, statErr := os.Lstat(path); !os.IsNotExist(statErr) {
		return "", err
	}
	dir, err := filepath.EvalSymlinks(filepath.Dir(path))
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, filepath.Base(path)), nil
}

func editConfigSet(ctx context.Context, path string, batch bool, edit func(*Config) error) error {
	return updateConfigFile(ctx, path, batch, func(before []byte) ([]byte, error) {
		var cfg Config
		if before != nil {
			if err := json.Unmarshal(before, &cfg); err != nil {
				return nil, fmt.Errorf("load config: parse config: %w", err)
			}
		}
		if err := edit(&cfg); err != nil {
			return nil, err
		}
		return json.MarshalIndent(&cfg, "", "    ")
	})
}

func updateConfigFile(ctx context.Context, path string, batch bool, transform func([]byte) ([]byte, error)) error {
	// Reject an invalid first save before creating the directory or lock.
	// Reapply under the lock in case another process created the profile.
	if _, err := os.Stat(path); os.IsNotExist(err) {
		if _, err := transform(nil); err != nil {
			return err
		}
	}
	inPlace := func(target string) error {
		before, err := os.ReadFile(target)
		if err != nil && !os.IsNotExist(err) {
			return fmt.Errorf("load config: %w", err)
		}
		data, err := transform(before)
		if err != nil {
			return err
		}
		return writeConfigInPlace(target, data)
	}
	var fallback func() error
	if !batch {
		fallback = func() error { return inPlace(path) }
	}
	return withConfigLock(ctx, path, fallback, func(target string) error {
		err := editConfigFile(path, target, transform)
		if fallback != nil && batchLayoutOnly(err) {
			return inPlace(target)
		}
		return err
	})
}

// A stable sidecar serializes read-modify-write across renames and profile aliases.
func withConfigLock(ctx context.Context, path string, fallback func() error, locked func(string) error) error {
	unavailable := func(err error) error {
		if fallback != nil && batchLayoutOnly(err) {
			return fallback()
		}
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return unavailable(batchFilesystemError(err))
	}
	target, err := configSetTarget(path)
	if err != nil {
		if os.IsNotExist(err) { // a dangling profile link
			return unavailable(unsupportedBatchConfig(err.Error()))
		}
		return unavailable(batchFilesystemError(err))
	}
	lockPath := target + ".lock"
	// Exclusive creation never follows a dangling link. Reopen an existing
	// regular entry without O_CREATE so a changed link cannot create its target.
	lock, err := os.OpenFile(lockPath, os.O_CREATE|os.O_EXCL|os.O_RDWR, 0o600)
	if os.IsExist(err) {
		entry, err := os.Lstat(lockPath)
		if err != nil {
			return err
		}
		if !entry.Mode().IsRegular() {
			return unavailable(unsupportedBatchConfig("the lock path is not a regular file"))
		}
		lock, err = os.OpenFile(lockPath, os.O_RDWR, 0)
		if err != nil {
			return unavailable(batchFilesystemError(err))
		}
	} else if err != nil {
		// A valid Windows target plus the suffix can exceed a component or path limit.
		const winInvalidName, winFilenameExcedRange = syscall.Errno(123), syscall.Errno(206)
		if errors.Is(err, syscall.ENAMETOOLONG) || (runtime.GOOS == "windows" &&
			(errors.Is(err, winInvalidName) || errors.Is(err, winFilenameExcedRange))) {
			return unavailable(unsupportedBatchConfig(err.Error()))
		}
		return unavailable(batchFilesystemError(err))
	}
	defer lock.Close()
	info, err := lock.Stat()
	if err != nil {
		return err
	}
	wait, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	entered := false
	err = filelock.With(wait, lock, func() error {
		entered = true
		entry, err := os.Lstat(lockPath)
		if err != nil || !entry.Mode().IsRegular() || !os.SameFile(info, entry) {
			return errConfigChanged
		}
		current, err := configSetTarget(path)
		if err != nil || current != target {
			return errConfigChanged
		}
		return locked(target)
	})
	if !entered && (errors.Is(err, errors.ErrUnsupported) || errors.Is(err, os.ErrPermission)) {
		return unavailable(unsupportedBatchConfig(err.Error()))
	}
	return err
}

func editConfigFile(path, target string, transform func([]byte) ([]byte, error)) error {
	var before []byte
	var source *os.File
	info, err := os.Lstat(target)
	if err == nil {
		if !info.Mode().IsRegular() {
			return unsupportedBatchConfig("the target is not a regular file")
		}
		source, err = os.Open(target)
		if err != nil {
			return err
		}
		defer source.Close()
		opened, err := source.Stat()
		if err != nil || !os.SameFile(info, opened) {
			return errConfigChanged
		}
		if before, err = io.ReadAll(source); err != nil {
			return err
		}
	} else if !os.IsNotExist(err) {
		return err
	}
	data, err := transform(before)
	if err != nil {
		return err
	}
	return publishConfigFile(path, target, source, info, before, data)
}

func verifyConfigSnapshot(path, target string, source *os.File, before []byte) error {
	current, err := configSetTarget(path)
	if err != nil || current != target {
		return errConfigChanged
	}
	if source == nil {
		return nil // Exclusive publication also checks that an absent file stays absent.
	}
	info, err := source.Stat()
	if err != nil {
		return err
	}
	now, err := os.Lstat(target)
	if err != nil || !os.SameFile(info, now) {
		return errConfigChanged
	}
	if _, err := source.Seek(0, io.SeekStart); err != nil {
		return err
	}
	latest, err := io.ReadAll(source)
	if err != nil {
		return err
	}
	if !bytes.Equal(before, latest) {
		return errConfigChanged
	}
	return nil
}
