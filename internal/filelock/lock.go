// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 alibaba/open-code-review Contributors

// Package filelock coordinates processes through a stable, open lock file.
package filelock

import (
	"context"
	"os"
	"time"
)

// With holds an exclusive lock on f for the duration of fn.
func With(ctx context.Context, f *os.File, fn func() error) error {
	for {
		acquired, err := tryLock(f)
		if err != nil {
			return err
		}
		if acquired {
			defer unlock(f)
			if err := ctx.Err(); err != nil {
				return err
			}
			return fn()
		}
		timer := time.NewTimer(25 * time.Millisecond)
		select {
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		case <-timer.C:
		}
	}
}
