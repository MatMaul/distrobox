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
	"path/filepath"
	"strings"

	"github.com/urfave/cli/v3"

	"github.com/89luca89/distrobox/pkg/commands"
	"github.com/89luca89/distrobox/pkg/config"
	"github.com/89luca89/distrobox/pkg/containermanager"
	"github.com/89luca89/distrobox/pkg/ui"
)

func newAcpJailCommand(cfg *config.Values) *cli.Command {
	return &cli.Command{
		Name:  "acp-jail",
		Usage: "run an ACP agent inside an existing jail",
		UsageText: `distrobox acp-jail [options] <command> [args...]

Runs an Agent Client Protocol (ACP) agent inside an existing jail created with
'create-jail'. The container name is --name when given, otherwise the name of
the current directory. The jail must expose the current directory through a
--volume mount.

The rest of the command line is executed inside the jail as the agent command.
The jail must already have the agent installed and available on PATH; acp-jail
does not install packages. No TTY is allocated and container startup output
stays on stderr, so stdout carries only the ACP stream.

Examples:
    distrobox acp-jail vibe-acp
    distrobox acp-jail --name myacpjail vibe-acp
    distrobox acp-jail --name myacpjail -- vibe-acp --flag`,
		Flags: []cli.Flag{
			&cli.StringFlag{
				Name:    "name",
				Aliases: []string{"n"},
				Usage:   "name of the jail to use (default: name of the current directory)",
			},
		},
		UseShortOptionHandling: false,
		SkipFlagParsing:        false,
		Action: func(ctx context.Context, cmd *cli.Command) error {
			return acpJailAction(ctx, cmd, cfg)
		},
	}
}

func acpJailAction(ctx context.Context, cmd *cli.Command, cfg *config.Values) error {
	containerManager, ok := ctx.Value(containerManagerKey).(containermanager.ContainerManager)
	if !ok {
		return errors.New("container manager not found in context")
	}

	customCommand := cmd.Args().Slice()
	if len(customCommand) == 0 {
		return errors.New("missing ACP agent command; usage: distrobox acp-jail [--name NAME] <command> [args...]")
	}

	cwd, err := os.Getwd()
	if err != nil {
		return fmt.Errorf("failed to determine the current directory: %w", err)
	}

	if err := ensureAcpJailRootless(ctx, containerManager); err != nil {
		return err
	}

	containerName := resolveAcpJailName(cmd.String("name"), cwd)
	if containerName == "" {
		return fmt.Errorf("cannot derive a container name from the current directory %q; pass --name", cwd)
	}

	if !containerManager.Exists(ctx, containerName) {
		return fmt.Errorf(
			"no container named %q found; create the jail with 'distrobox create-jail .'",
			containerName,
		)
	}

	inspect, err := containerManager.InspectContainer(ctx, containerName)
	if err != nil {
		return fmt.Errorf("failed to inspect container %q: %w", containerName, err)
	}
	if !inspect.Jail {
		return fmt.Errorf(
			"container %q is not a jail; acp-jail only runs agents inside jails created with 'distrobox create-jail'",
			containerName,
		)
	}

	if err := verifyJailConfinement(containerName, inspect); err != nil {
		return err
	}

	mappedWorkDir, covered := containermanager.MapWorkDirToJail(cwd, inspect.Mounts)
	if !covered {
		return fmt.Errorf(
			"jail %q does not have access to the current directory %q; recreate it with '--volume %s'",
			containerName, cwd, cwd,
		)
	}
	if filepath.Clean(mappedWorkDir) != filepath.Clean(cwd) {
		return fmt.Errorf(
			"jail %q exposes the current directory at %q instead of %q; ACP clients send absolute host paths, so mount it at the same path inside the jail",
			containerName, mappedWorkDir, cwd,
		)
	}

	progress := ui.NewProgress(os.Stderr)
	printer := ui.NewPrinter(os.Stderr, true)

	enterCmd := commands.NewEnterCommand(cfg, containerManager, progress, printer)
	_, err = enterCmd.Execute(ctx, commands.EnterOptions{
		ContainerName: containerName,
		CustomCommand: customCommand,
		Stream:        true,
		Verbose:       cmd.Bool("verbose"),
	})
	if err != nil {
		return fmt.Errorf("failed to execute acp-jail command: %w", err)
	}

	return nil
}

// ensureAcpJailRootless refuses to run an agent when the container manager is
// rootful: a rootful container is not a security boundary for a jail, and the
// jail label alone cannot prove otherwise.
func ensureAcpJailRootless(ctx context.Context, cm containermanager.ContainerManager) error {
	if os.Getuid() == 0 {
		return errors.New("acp-jail requires a rootless container manager; rootful jails are not a security boundary")
	}

	rootless, err := cm.IsRootless(ctx)
	if err != nil {
		return fmt.Errorf("cannot verify that the container manager is rootless: %w", err)
	}
	if !rootless {
		return errors.New("acp-jail requires a rootless container manager; rootful jails are not a security boundary")
	}

	return nil
}

// verifyJailConfinement rejects a container that carries the jail label but
// still exposes the host through mounts or namespaces a regular distrobox uses.
// This catches a forged label on a regular container, not only a missing one.
func verifyJailConfinement(containerName string, inspect *containermanager.InspectResult) error {
	home, _ := os.UserHomeDir()

	for _, mount := range inspect.Mounts {
		source := filepath.Clean(mount.Source)
		destination := filepath.Clean(mount.Destination)

		if sameHostPath(source, "/") || destination == "/run/host" {
			return fmt.Errorf(
				"container %q mounts the host root; acp-jail refuses containers that are not confined jails",
				containerName,
			)
		}
		if home != "" && sameHostPath(source, home) && destination == filepath.Clean(home) {
			return fmt.Errorf(
				"container %q mounts the host home directory; acp-jail refuses containers that are not confined jails",
				containerName,
			)
		}
		if source == "/dev" && destination == "/dev" {
			return fmt.Errorf(
				"container %q bind-mounts the host /dev; acp-jail refuses containers that are not confined jails",
				containerName,
			)
		}
		if source == "/sys" && destination == "/sys" {
			return fmt.Errorf(
				"container %q bind-mounts the host /sys; acp-jail refuses containers that are not confined jails",
				containerName,
			)
		}
	}

	for _, namespace := range []struct {
		name string
		mode string
	}{
		{name: "network", mode: inspect.NetworkMode},
		{name: "IPC", mode: inspect.IpcMode},
		{name: "PID", mode: inspect.PidMode},
	} {
		if strings.EqualFold(namespace.mode, "host") {
			return fmt.Errorf(
				"container %q shares the host %s namespace; acp-jail refuses containers that are not confined jails",
				containerName,
				namespace.name,
			)
		}
	}

	return nil
}

func sameHostPath(a, b string) bool {
	if filepath.Clean(a) == filepath.Clean(b) {
		return true
	}
	ra, errA := filepath.EvalSymlinks(a)
	rb, errB := filepath.EvalSymlinks(b)
	return errA == nil && errB == nil && ra == rb
}

// resolveAcpJailName picks the jail name: an explicit --name wins, otherwise
// the base name of the current directory.
func resolveAcpJailName(name, cwd string) string {
	if name != "" {
		return name
	}

	base := filepath.Base(cwd)
	if base == "." || base == string(filepath.Separator) || base == "" {
		return ""
	}

	return base
}
