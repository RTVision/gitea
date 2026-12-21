// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

//go:build !windows

package localstate

import (
	"errors"
	"os"
	"syscall"
)

func ownerStopped(pid int) bool {
	process, err := os.FindProcess(pid)
	if err != nil {
		return false
	}
	err = process.Signal(syscall.Signal(0))
	_ = process.Release()
	return errors.Is(err, os.ErrProcessDone) || errors.Is(err, syscall.ESRCH)
}
