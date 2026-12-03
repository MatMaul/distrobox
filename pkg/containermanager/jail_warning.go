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

package containermanager

import (
	"strings"

	"github.com/89luca89/distrobox/pkg/ui"
)

// PrintJailWarning lists the host resources a jail exposes before entering it.
// The goal is to make the exceptions to the jail boundary explicit, so the user
// knows exactly which host paths and devices the workload can reach.
func PrintJailWarning(printer *ui.Printer, containerName string, inspect *InspectResult) {
	resources := jailExposedResources(inspect)
	if len(resources) == 0 {
		printer.PrintWarningln("Warning: '%s' is a jail. No host paths or devices are exposed to it.", containerName)
		return
	}

	printer.PrintWarningln("Warning: '%s' is a jail. The following host resources are exposed to it:", containerName)
	for _, resource := range resources {
		printer.Println("  - %s", resource)
	}
}

// jailExposedResources derives the host resources a jail exposes from the
// container's inspect data: its bind mounts, devices and shared namespaces.
func jailExposedResources(inspect *InspectResult) []string {
	resources := make([]string, 0)

	devShared, sysShared := false, false
	for _, mount := range inspect.Mounts {
		switch mount.Destination {
		case "/dev":
			devShared = true
			continue
		case "/sys":
			sysShared = true
			continue
		}
		if isInternalJailMount(mount.Destination) {
			continue
		}
		resources = append(resources, formatJailMount(mount))
	}

	resources = append(resources, inspect.Devices...)

	if devShared || sysShared {
		shared := make([]string, 0, 2)
		if devShared {
			shared = append(shared, "/dev")
		}
		if sysShared {
			shared = append(shared, "/sys")
		}
		resources = append(resources, strings.Join(shared, ", "))
	}
	if inspect.IpcMode == "host" {
		resources = append(resources, "host IPC namespace")
	}
	if inspect.PidMode == "host" {
		resources = append(resources, "host PID namespace")
	}
	if inspect.NetworkMode == "host" {
		resources = append(resources, "host network namespace")
	}

	return resources
}

// formatJailMount keeps the CLI's SOURCE:DEST[:ro] shape.
func formatJailMount(mount MountInfo) string {
	if mount.Source == "" {
		return mount.Destination
	}

	spec := mount.Source + ":" + mount.Destination
	if isReadOnlyMount(mount.Options) {
		spec += ":ro"
	}

	return spec
}

func isReadOnlyMount(options string) bool {
	for _, option := range strings.Split(options, ",") {
		if option == "ro" {
			return true
		}
	}

	return false
}

// isInternalJailMount reports whether a mount destination belongs to distrobox
// itself rather than being an explicit exception to the jail.
func isInternalJailMount(destination string) bool {
	switch destination {
	case "/usr/bin/distrobox-export",
		"/usr/bin/distrobox-host-exec",
		"/usr/bin/entrypoint",
		"/etc/hosts",
		"/etc/resolv.conf",
		"/etc/hostname",
		"/run/.nopasswd",
		"/run/.distrobox.rootless",
		"/run/.distrobox.jail",
		"/var/log/journal",
		"/sys/fs/selinux",
		"/dev/pts",
		"/dev/ptmx",
		"/dev/shm",
		"/run/shm":
		return true
	}

	return strings.HasPrefix(destination, "/run/host/")
}
