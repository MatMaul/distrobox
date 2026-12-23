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
	"slices"

	"github.com/urfave/cli/v3"

	"github.com/89luca89/distrobox/pkg/commands"
	"github.com/89luca89/distrobox/pkg/config"
	"github.com/89luca89/distrobox/pkg/ui"
)

// newCreateJailCommand builds `distrobox create-jail` from the regular create
// command: same pull/create/entry pipeline, but with isolation-first defaults
// and a device-sharing flag.
func newCreateJailCommand(cfg *config.Values) *cli.Command {
	createCmd := newCreateCommand(cfg)

	// Flags that would either expose the host wholesale or invert the jail
	// defaults. They are replaced by the share-host-* flags below.
	removedFlags := []string{
		"absolutely-disable-root-password-i-am-really-positively-sure",
		"nvidia",
		"unshare-devsys",
		"unshare-ipc",
		"unshare-netns",
		"unshare-process",
		"unshare-all",
	}

	flags := make([]cli.Flag, 0, len(createCmd.Flags)+6)
	for _, flag := range createCmd.Flags {
		if slices.Contains(removedFlags, flag.Names()[0]) {
			continue
		}
		// Reuse the create flag definitions, but describe the jail semantics.
		switch f := flag.(type) {
		case *cli.BoolFlag:
			if f.Name == "pull" {
				// -p is --publish in a jail, as it is in podman. --pull keeps
				// its long form.
				f.Aliases = nil
			}
		case *cli.StringFlag:
			if f.Name == "home" {
				// Ignore DBX_CONTAINER_CUSTOM_HOME / DBX_CONTAINER_HOME_PREFIX by
				// default so a jail never exposes a host home implicitly.
				f.Value = ""
				f.Usage = "mount a host directory as the container's HOME. When omitted, HOME lives inside the container and nothing from the host home is mounted."
			}
		case *cli.StringSliceFlag:
			if f.Name == "volume" {
				f.Usage = "host path to expose to the jail (repeatable). Accepts PATH or SOURCE:DEST[:ro|rw]; a bare PATH is mounted read-write at the same absolute path."
			}
		}
		flags = append(flags, flag)
	}
	flags = append(flags,
		&cli.StringSliceFlag{
			Name:  "device",
			Usage: "host device to expose to the jail (repeatable). Accepts a /dev path or a runtime device spec.\nShort names are available for common devices: dri, kvm, snd, input, usb, fuse, tun, vhost-net, vfio.",
		},
		&cli.StringSliceFlag{
			Name:    "publish",
			Aliases: []string{"p"},
			Usage:   "publish a container port on the host (repeatable). The value is passed to the container manager as-is: [ip:][hostPort:]containerPort[/proto], for example 8080:80 or 127.0.0.1:8080:80/udp.\nRequires the jail's own network namespace, so it is ignored with --share-host-netns.",
		},
		&cli.BoolFlag{
			Name:  "share-host-dev-sys",
			Usage: "bind-mount the host's /dev and /sys into the jail. Without this flag only the devices passed with --device are visible.",
		},
		&cli.BoolFlag{
			Name:  "share-host-ipc",
			Usage: "share the host IPC namespace with the jail",
		},
		&cli.BoolFlag{
			Name:  "share-host-netns",
			Usage: "share the host network namespace with the jail. --publish is ignored in that mode, since published ports need a private namespace.",
		},
		&cli.BoolFlag{
			Name:  "share-host-pid",
			Usage: "share the host PID namespace with the jail (ignored with --init, which must own PID 1)",
		},
	)

	createCmd.Name = "create-jail"
	createCmd.Usage = "create a restricted distrobox container for untrusted or AI workloads"
	createCmd.UsageText = `distrobox create-jail [options] [workspace|container_name]

Creates a distrobox container that only sees the host paths passed with
--volume. The host home, host root (/run/host), /dev, /sys and /tmp are not
mounted. HOME lives inside the container unless --home is given. The jail has
its own network namespace; reach it from the host with --publish.

A single positional argument written as a path is the workspace to work on:
".", "./project", "~/project" or "/srv/project" is mounted read-write at the
same absolute path and gives the jail its name, unless --name is given. A bare
word is always the container name, so "mybox" never mounts a directory.

Examples:
    distrobox create-jail .                       # jail named after the current directory
    distrobox create-jail ./project               # jail named "project", ./project mounted
    distrobox create-jail ~/project               # same, from any directory
    distrobox create-jail mybox                   # jail named "mybox", nothing mounted
    distrobox create-jail --image alpine:latest --name agent --volume ~/project
    distrobox create-jail -i ubuntu:24.04 -n sandbox --volume ~/src:/src:ro --volume ~/work
    distrobox create-jail -i fedora:latest -n gpu-agent --volume ~/models --device dri --device kvm
    distrobox create-jail -i alpine -n web --publish 8080:80
    distrobox create-jail -i fedora:latest -n shared --volume ~/work --share-host-netns --share-host-pid`
	createCmd.Flags = flags
	createCmd.Action = func(ctx context.Context, cmd *cli.Command) error {
		return runCreateAction(ctx, cmd, cfg, true)
	}

	return createCmd
}

func printJailCompleted(progress *ui.Progress, containerName string) {
	msg := "Jail '%s' successfully created.\nTo enter, run:\n\ndistrobox enter %s\n\n"

	progress.Finalize(msg, containerName, containerName)
}

// resolveJailWorkspace resolves the positional path argument of create-jail to
// the absolute workspace directory the jail should mount.
func resolveJailWorkspace(arg string) (string, error) {
	workspace, err := commands.ExpandHostPath(arg)
	if err != nil {
		return "", fmt.Errorf("cannot resolve workspace %q: %w", arg, err)
	}

	if workspace == string(filepath.Separator) {
		return "", errors.New("refusing to use the host root as a workspace; pass the directory the jail should see")
	}

	info, statErr := os.Stat(workspace)
	if statErr != nil {
		return "", fmt.Errorf("workspace %q: %w", arg, statErr)
	}
	if !info.IsDir() {
		return "", fmt.Errorf("workspace %q is not a directory", arg)
	}

	return workspace, nil
}

// warnBareDirectoryName points out the likely confusion when a positional
// container name is also a directory: only a path mounts a directory, so the
// jail would be created without it.
func warnBareDirectoryName(printer *ui.Printer, name string) {
	if !isDirectory(name) {
		return
	}

	printer.PrintWarningln(
		"Warning: '%s' is a container name, not a workspace. The jail will not see that directory; pass ./%s to mount it.",
		name, name)
}

func isDirectory(path string) bool {
	info, statErr := os.Stat(path)
	return statErr == nil && info.IsDir()
}
