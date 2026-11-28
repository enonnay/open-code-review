// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 alibaba/open-code-review Contributors

//go:build !linux && !darwin && !windows

package main

import (
	"errors"
	"os"
)

func probeBatchVolume(*os.File, bool) error { return errors.ErrUnsupported }
