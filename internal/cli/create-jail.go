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
	"slices"

	"github.com/urfave/cli/v3"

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
		"unshare-process",
		"unshare-all",
	}

	flags := make([]cli.Flag, 0, len(createCmd.Flags)+4)
	for _, flag := range createCmd.Flags {
		if slices.Contains(removedFlags, flag.Names()[0]) {
			continue
		}
		// Reuse the create flag definitions, but describe the jail semantics.
		switch f := flag.(type) {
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
		&cli.BoolFlag{
			Name:  "share-host-dev-sys",
			Usage: "bind-mount the host's /dev and /sys into the jail. Without this flag only the devices passed with --device are visible.",
		},
		&cli.BoolFlag{
			Name:  "share-host-ipc",
			Usage: "share the host IPC namespace with the jail",
		},
		&cli.BoolFlag{
			Name:  "share-host-pid",
			Usage: "share the host PID namespace with the jail (ignored with --init, which must own PID 1)",
		},
	)

	createCmd.Name = "create-jail"
	createCmd.Usage = "create a restricted distrobox container for untrusted or AI workloads"
	createCmd.UsageText = `distrobox create-jail [options] [container_name]

Creates a distrobox container that only sees the host paths passed with
--volume. The host home, host root (/run/host), /dev, /sys and /tmp are not
mounted. HOME lives inside the container unless --home is given.

Examples:
    distrobox create-jail --image alpine:latest --name agent --volume ~/project
    distrobox create-jail -i ubuntu:24.04 -n sandbox --volume ~/src:/src:ro --volume ~/work
    distrobox create-jail -i fedora:latest -n gpu-agent --volume ~/models --device dri --device kvm
    distrobox create-jail -i alpine -n isolated --unshare-netns
    distrobox create-jail -i fedora:latest -n shared --volume ~/work --share-host-pid`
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
