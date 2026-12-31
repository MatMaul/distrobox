// SPDX-License-Identifier: GPL-3.0-only
//
// This file is part of the distrobox project:
//    https://github.com/89luca89/distrobox
//
// Copyright (C) 2021 distrobox contributors
//
// distrobox is free software; you can redistribute it and/or modify it
// under the terms of the GNU General Public License version 3
// as published by the Free Software Foundation.
//
// distrobox is distributed in the hope that it will be useful, but
// WITHOUT ANY WARRANTY; without even the implied warranty of
// MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the GNU
// General Public License for more details.
//
// You should have received a copy of the GNU General Public License
// along with distrobox; if not, see <http://www.gnu.org/licenses/>.

package providers

import (
	"os"
	"testing"

	"github.com/stretchr/testify/require"
	"golang.org/x/sys/unix"
)

// forceNonTTY points this process' real fd 0/1 at /dev/null so IsTTY()
// reports false for the duration of the test.
func forceNonTTY(t *testing.T) {
	t.Helper()

	devNull, err := os.OpenFile(os.DevNull, os.O_RDWR, 0)
	require.NoError(t, err, "open %s", os.DevNull)
	defer devNull.Close()

	savedStdin, err := unix.Dup(unix.Stdin)
	require.NoError(t, err, "dup stdin")
	savedStdout, err := unix.Dup(unix.Stdout)
	require.NoError(t, err, "dup stdout")
	t.Cleanup(func() {
		_ = unix.Dup2(savedStdin, unix.Stdin)
		_ = unix.Dup2(savedStdout, unix.Stdout)
		_ = unix.Close(savedStdin)
		_ = unix.Close(savedStdout)
	})

	require.NoError(t, unix.Dup2(int(devNull.Fd()), unix.Stdin), "dup2 stdin")
	require.NoError(t, unix.Dup2(int(devNull.Fd()), unix.Stdout), "dup2 stdout")
}
