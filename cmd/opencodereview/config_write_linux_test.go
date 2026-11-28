// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 alibaba/open-code-review Contributors

package main

import (
	"errors"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"golang.org/x/sys/unix"
)

func probeBatchVolume(file *os.File, creating bool) error {
	if err := unix.Flock(int(file.Fd()), unix.LOCK_EX|unix.LOCK_NB); err != nil || !creating {
		return err
	}
	err := unix.Renameat2(unix.AT_FDCWD, file.Name(), unix.AT_FDCWD, file.Name()+".moved", unix.RENAME_NOREPLACE)
	if err == unix.EINVAL { // This filesystem does not implement RENAME_NOREPLACE.
		return errors.ErrUnsupported
	}
	return err
}

func TestConfigSavePreservesBytesOnFileSizeLimit(t *testing.T) {
	const childPath = "OCR_TEST_LIMITED_CONFIG_PATH"
	if path := os.Getenv(childPath); path != "" {
		// Keep the process-wide limit and signal handling out of the parent test.
		signal.Ignore(syscall.SIGXFSZ)
		var previous syscall.Rlimit
		if err := syscall.Getrlimit(syscall.RLIMIT_FSIZE, &previous); err != nil {
			t.Fatal(err)
		}
		if err := syscall.Setrlimit(syscall.RLIMIT_FSIZE, &syscall.Rlimit{Cur: 64, Max: previous.Max}); err != nil {
			t.Fatal(err)
		}
		err := editConfigSet(t.Context(), path, os.Getenv("OCR_TEST_BATCH") == "true", func(cfg *Config) error {
			cfg.Language, cfg.Model = "English", strings.Repeat("x", 512)
			return nil
		})
		if restoreErr := syscall.Setrlimit(syscall.RLIMIT_FSIZE, &previous); restoreErr != nil {
			t.Fatal(restoreErr)
		}
		if !errors.Is(err, syscall.EFBIG) {
			t.Fatalf("batch error = %v, want EFBIG", err)
		}
		return
	}

	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")
	const before = `{"model":"old"}`
	if err := os.WriteFile(path, []byte(before), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, batch := range []string{"false", "true"} {
		cmd := exec.Command(os.Args[0], "-test.run=^TestConfigSavePreservesBytesOnFileSizeLimit$")
		cmd.Env = append(os.Environ(), childPath+"="+path, "OCR_TEST_BATCH="+batch)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("limited process: %v\n%s", err, out)
		}
		if after, err := os.ReadFile(path); err != nil || string(after) != before {
			t.Fatalf("config after failed batch = %q, %v; want %q", after, err, before)
		}
	}
	if temps, err := filepath.Glob(filepath.Join(dir, ".config-*.tmp")); err != nil || len(temps) != 0 {
		t.Fatalf("temporary config files after failed batch: %v, %v", temps, err)
	}
}
