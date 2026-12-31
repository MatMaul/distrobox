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

package cli

import (
	"context"
	"errors"
	"fmt"
	"os"

	"github.com/urfave/cli/v3"

	"github.com/89luca89/distrobox/pkg/commands"
	"github.com/89luca89/distrobox/pkg/config"
	"github.com/89luca89/distrobox/pkg/containermanager"
	"github.com/89luca89/distrobox/pkg/ui"
)

func newExecCommand(cfg *config.Values) *cli.Command {
	return &cli.Command{
		Name:  "exec",
		Usage: "execute a command in an existing distrobox",
		UsageText: `distrobox exec [options] [--name NAME] [NAME] -- <command> [args...]

Runs a one-shot command in an existing distrobox. Unlike enter, exec never
creates a distrobox: it fails if the container does not exist. A stopped
container is started and waited for unless --no-start is given. The command is
required, no TTY is allocated unless --tty is given, and stdout carries only
the command's output (container startup output goes to stderr).

Examples:
    distrobox exec my-distrobox -- echo hello
    distrobox exec --name my-distrobox -- sh -c 'uname -a'
    distrobox exec my-distrobox --tty -- bash
    distrobox exec my-distrobox --no-start -- true`,
		Flags: []cli.Flag{
			&cli.StringFlag{
				Name:    "name",
				Aliases: []string{"n"},
				Value:   cfg.ContainerName,
				Usage:   "name for the distrobox",
			},
			&cli.StringFlag{
				Name:    "additional-flags",
				Aliases: []string{"a"},
				Usage:   "additional flags to pass to the container manager command",
			},
			&cli.BoolFlag{
				Name:    "dry-run",
				Aliases: []string{"d"},
				Usage:   "only print the container manager command generated",
			},
			&cli.BoolFlag{
				Name:    "clean-path",
				Aliases: []string{"c"},
				Value:   cfg.CleanPath,
				Usage:   "reset PATH inside the container to FHS standard",
			},
			&cli.BoolFlag{
				Name:  "no-workdir",
				Value: cfg.SkipWorkDir,
				Usage: "always run the command from the container's home directory",
			},
			&cli.StringFlag{
				Name:    "workdir",
				Aliases: []string{"w"},
				Usage:   "working directory inside the container (overrides --no-workdir)",
			},
			&cli.BoolFlag{
				Name:    "tty",
				Aliases: []string{"t"},
				Usage:   "allocate a tty for the command",
			},
			&cli.BoolFlag{
				Name:  "no-start",
				Usage: "fail if the distrobox is not running instead of starting it",
			},
		},
		UseShortOptionHandling: false,
		SkipFlagParsing:        false,
		Action: func(ctx context.Context, cmd *cli.Command) error {
			return execAction(ctx, cmd, cfg)
		},
	}
}

func execAction(ctx context.Context, cmd *cli.Command, cfg *config.Values) error {
	containerManager, ok := ctx.Value(containerManagerKey).(containermanager.ContainerManager)
	if !ok {
		return errors.New("container manager not found in context")
	}

	// --name (or DBX_CONTAINER_NAME) wins; otherwise the first positional is
	// the name. PrepareArgs (parse.go) already split the command off behind a
	// "--", so the tail is [name?] + command.
	containerName := cmd.String("name")
	args := cmd.Args().Slice()

	var customCommand []string
	if containerName == "" && len(args) > 0 {
		containerName = args[0]
		customCommand = args[1:]
	} else {
		customCommand = args
	}

	if containerName == "" {
		containerName = cfg.DefaultContainerName
	}
	if containerName == "" {
		return errors.New("missing distrobox name; usage: distrobox exec [options] <distrobox> -- <command> [args...]")
	}
	if len(customCommand) == 0 {
		return errors.New("missing command to execute; usage: distrobox exec [options] <distrobox> -- <command> [args...]")
	}

	workDir := cmd.String("workdir")
	noWorkDir := cmd.Bool("no-workdir")
	if workDir != "" && noWorkDir {
		return errors.New("--workdir and --no-workdir cannot be used together")
	}

	dryRun := cmd.Bool("dry-run")

	// exec never creates a container. Let dry-run build the command from host
	// state, matching enter's dry-run behavior.
	if !dryRun && !containerManager.Exists(ctx, containerName) {
		return fmt.Errorf(
			"no distrobox named %q found; create it with 'distrobox create %s' or run 'distrobox enter %s'",
			containerName,
			containerName,
			containerName,
		)
	}

	options := commands.ExecOptions{
		ContainerName:   containerName,
		AdditionalFlags: cmd.String("additional-flags"),
		CustomCommand:   customCommand,
		DryRun:          dryRun,
		TTY:             cmd.Bool("tty"),
		NoStart:         cmd.Bool("no-start"),
		NoWorkDir:       noWorkDir,
		CleanPath:       cmd.Bool("clean-path"),
		Verbose:         cmd.Bool("verbose"),
		WorkDir:         workDir,
	}

	progress := ui.NewProgress(os.Stderr)
	printer := ui.NewPrinter(os.Stderr, true)

	execCmd := commands.NewExecCommand(cfg, containerManager, progress, printer)
	if _, err := execCmd.Execute(ctx, options); err != nil {
		return fmt.Errorf("failed to execute exec command: %w", err)
	}

	return nil
}
