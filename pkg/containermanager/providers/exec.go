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
	"fmt"
	"os"
	"os/exec"
	"syscall"
)

// execve is swapped by tests so they can inspect the replacement without
// replacing the test binary itself.
var execve = syscall.Exec

// replaceWithEngine replaces the current process with the container engine
// command. Streamed sessions (acp-jail) use this so the engine is the direct
// child of the caller: signals, stdio, and the exit status pass through
// without an intermediate distrobox process.
func replaceWithEngine(root bool, sudoCommand, engine string, args []string) error {
	command := engine
	if root {
		args = append([]string{engine}, args...)
		command = sudoCommand
	}

	path, err := exec.LookPath(command)
	if err != nil {
		return fmt.Errorf("failed to locate container manager %q: %w", command, err)
	}

	argv := append([]string{command}, args...)
	if err := execve(path, argv, os.Environ()); err != nil {
		return fmt.Errorf("failed to execute container manager %q: %w", command, err)
	}

	return nil
}
