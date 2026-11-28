// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 alibaba/open-code-review Contributors

//go:build !linux && !darwin && !windows

package main

import "os"

func checkBatchFile(*os.File, os.FileInfo) error {
	return unsupportedBatchConfig("cannot verify file layout on this platform")
}

func publishConfigFile(string, string, *os.File, os.FileInfo, []byte, []byte) error {
	return unsupportedBatchConfig("batch replacement is unavailable on this platform")
}
