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
	"context"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"syscall"

	"github.com/89luca89/distrobox/internal/userenv"
	"github.com/89luca89/distrobox/pkg/containermanager"
	"github.com/89luca89/distrobox/pkg/ui"
)

// execve is swapped by tests so they can inspect the replacement without
// replacing the test binary itself.
var execve = syscall.Exec

// execCommandOptions holds the shared inputs for building an engine exec
// command and, when needed, starting the container first.
type execCommandOptions struct {
	containerName   string
	additionalFlags string
	customCommand   []string
	// noTTY suppresses TTY allocation (and the pty wrapper for unshared
	// groups). forceTTY requests one even when stdio is not a terminal;
	// otherwise TTY allocation follows IsTTY().
	noTTY     bool
	forceTTY  bool
	noWorkDir bool
	cleanPath bool
	verbose   bool
	dryRun    bool
	workDir   string
	stream    bool
	// noStart fails instead of starting a stopped container.
	noStart bool
}

// execCommandBackend is the provider-specific part of preparing an exec
// command. Docker and Podman both provide it.
type execCommandBackend interface {
	Name() string
	generateExecCommand(
		ctx context.Context,
		opts execCommandOptions,
	) ([]string, *containermanager.InspectResult, error)
	startContainer(ctx context.Context, containerName string, progress *ui.Progress, stream bool) error
	waitForSetup(
		ctx context.Context,
		containerName string,
		since string,
		progress *ui.Progress,
		printer *ui.Printer,
		stream bool,
	) error
}

// prepareExecCommand builds the engine exec invocation for Enter and Exec and
// starts the container, waiting for setup, when it is not running yet. The
// boolean result reports whether this was a dry run that already printed the
// command.
func prepareExecCommand(
	ctx context.Context,
	backend execCommandBackend,
	opts execCommandOptions,
	progress *ui.Progress,
	printer *ui.Printer,
) ([]string, bool, error) {
	command, config, err := backend.generateExecCommand(ctx, opts)
	if err != nil {
		return nil, false, fmt.Errorf("err: %w", err)
	}

	user := userenv.LoadUserEnvironment(ctx).User
	commandArgs := containermanager.BuildCommandArgs(opts.customCommand, user, opts.noTTY, config.UnshareGroups)
	command = append(command, commandArgs...)

	if opts.dryRun {
		//nolint:forbidigo // Print command in dry-run mode
		fmt.Println(backend.Name() + " " + strings.Join(command, "\n"))
		return nil, true, nil
	}

	if config.ContainerStatus != containermanager.RunningStatus {
		if opts.noStart {
			return nil, false, fmt.Errorf(
				"container %q is not running; start it with 'distrobox enter %s' or omit --no-start",
				opts.containerName,
				opts.containerName,
			)
		}
		logTimestamp := containermanager.TimestampNow()
		if err := backend.startContainer(ctx, opts.containerName, progress, opts.stream); err != nil {
			return nil, false, err
		}
		if err := backend.waitForSetup(ctx, opts.containerName, logTimestamp, progress, printer, opts.stream); err != nil {
			return nil, false, err
		}
		progress.Finalize("Container Setup Complete!")
	}

	return command, false, nil
}

// replaceWithEngine replaces the current process with the container engine
// command. Streamed sessions use this so the engine is the direct child of the
// caller: signals, stdio, and the exit status pass through without an
// intermediate distrobox process.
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
