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

package commands

import (
	"context"
	"fmt"

	"github.com/89luca89/distrobox/pkg/config"
	"github.com/89luca89/distrobox/pkg/containermanager"
	"github.com/89luca89/distrobox/pkg/ui"
)

type ExecResult struct{}

type ExecOptions struct {
	ContainerName   string
	AdditionalFlags string
	CustomCommand   []string
	DryRun          bool
	TTY             bool
	NoStart         bool
	NoWorkDir       bool
	CleanPath       bool
	Verbose         bool
	WorkDir         string
}

type ExecCommand struct {
	cfg              *config.Values
	containerManager containermanager.ContainerManager
	progress         *ui.Progress
	printer          *ui.Printer
}

func NewExecCommand(
	cfg *config.Values,
	cm containermanager.ContainerManager,
	progress *ui.Progress,
	printer *ui.Printer,
) *ExecCommand {
	return &ExecCommand{
		cfg:              cfg,
		containerManager: cm,
		progress:         progress,
		printer:          printer,
	}
}

func (c *ExecCommand) Execute(ctx context.Context, opts ExecOptions) (*ExecResult, error) {
	cmdOpts := containermanager.ExecOptions{
		ContainerName:   opts.ContainerName,
		AdditionalFlags: opts.AdditionalFlags,
		CustomCommand:   opts.CustomCommand,
		DryRun:          opts.DryRun,
		TTY:             opts.TTY,
		NoStart:         opts.NoStart,
		NoWorkDir:       opts.NoWorkDir,
		CleanPath:       opts.CleanPath,
		Verbose:         opts.Verbose,
		WorkDir:         opts.WorkDir,
	}

	if err := c.containerManager.Exec(ctx, cmdOpts, c.progress, c.printer); err != nil {
		return nil, fmt.Errorf("failed to exec in the container: %w", err)
	}

	return &ExecResult{}, nil
}
