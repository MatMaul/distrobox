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
	"os"
	"path/filepath"
	"strings"

	"github.com/89luca89/distrobox/pkg/ui"
)

// jailSensitiveHostPaths lists host filesystem roots that should not be exposed
// to a jail by default, along with what they leak. They are not rejected because
// some workflows legitimately need them, but mounting them crosses the jail's
// trust boundary.
var jailSensitiveHostPaths = []struct {
	path   string
	reason string
}{
	{"/", "exposes the entire host filesystem"},
	{"/proc", "exposes host process metadata and lets /proc/self reach the container engine's process"},
	{"/sys", "exposes host kernel and device metadata"},
	{"/dev", "exposes host devices; prefer --device or --share-host-dev-sys"},
	{"/run", "exposes host runtime state and sockets (D-Bus, keyring, ssh-agent, display servers)"},
	{"/etc", "exposes host configuration and secrets"},
}

// JailSensitiveHostPath reports the sensitive host root that source exposes,
// if any. Both the path as given and its symlink-resolved target are checked so
// a symlink into /proc, /sys, /dev, /run or /etc cannot hide behind another
// name. The returned path is the candidate (source or resolved target) that
// matched.
func JailSensitiveHostPath(source string) (string, string, bool) {
	source = strings.TrimSpace(source)
	if source == "" {
		return "", "", false
	}

	cleanSource := filepath.Clean(source)
	candidates := []string{cleanSource}
	if resolved, err := filepath.EvalSymlinks(source); err == nil && resolved != cleanSource {
		candidates = append(candidates, resolved)
	}

	home, _ := os.UserHomeDir()
	if home != "" {
		home = filepath.Clean(home)
	}

	for _, candidate := range candidates {
		if home != "" && candidate == home {
			return candidate, "exposes the invoking user's home directory", true
		}
		for _, sensitive := range jailSensitiveHostPaths {
			if candidate == sensitive.path || strings.HasPrefix(candidate, sensitive.path+"/") {
				return candidate, sensitive.reason, true
			}
		}
	}

	return "", "", false
}

// PrintJailWarning lists the host resources a jail exposes before entering it.
// The goal is to make the exceptions to the jail boundary explicit, so the user
// knows exactly which host paths, devices, published ports and namespaces the
// workload can reach.
func PrintJailWarning(printer *ui.Printer, containerName string, inspect *InspectResult) {
	resources := jailExposedResources(inspect)
	if len(resources) == 0 {
		printer.PrintWarningln("Warning: '%s' is a jail. No host paths or devices are exposed to it.", containerName)
	} else {
		printer.PrintWarningln("Warning: '%s' is a jail. The following host resources are exposed to it:", containerName)
		for _, resource := range resources {
			printer.Println("  - %s", resource)
		}
		printer.Println("")
	}

	printJailSensitiveWarnings(printer, containerName, inspect)
}

// printJailSensitiveWarnings names every sensitive host path the jail can
// reach and why it matters. Listing the mount is not enough on its own: a path
// such as /run or /etc gives access to sockets and secrets that a user may not
// realize live under it, and a symlink can resolve into one of those roots.
func printJailSensitiveWarnings(printer *ui.Printer, containerName string, inspect *InspectResult) {
	seen := make(map[string]struct{})

	for _, mount := range inspect.Mounts {
		if isInternalJailMount(mount) {
			continue
		}
		if isDeviceExpansionMount(mount, inspect.Devices) {
			continue
		}

		path, reason, sensitive := JailSensitiveHostPath(mount.Source)
		if !sensitive {
			continue
		}
		if _, already := seen[path]; already {
			continue
		}
		seen[path] = struct{}{}

		printer.PrintWarningln(
			"Warning: '%s' exposes sensitive host path %s (%s): %s. This crosses the jail's trust boundary.",
			containerName,
			path,
			formatJailMount(mount),
			reason,
		)
	}
}

// PrintJailDevicesGone warns about devices in a jail's spec that are no longer
// on the host.
//
// A container manager cannot change the device set of an existing container, so
// for managers that do not reconcile it (see the podman heal), the only fix is
// to recreate the jail. Warn before the start fails, and name the devices.
func PrintJailDevicesGone(printer *ui.Printer, containerName string, devices []string) {
	_, gone := JailEffectiveDevices(devices, PathExists)
	if len(gone) == 0 {
		return
	}

	printer.PrintWarningln(
		"Warning: '%s' is a jail referencing %s, which no longer exists on this host: starting it will fail",
		containerName,
		strings.Join(gone, ", "),
	)
	printer.Println("This container manager cannot change the devices of an existing container: recreate the jail to expose it again.")
}

// jailExposedResources derives the host resources a jail exposes from the
// container's inspect data: its bind mounts, devices, published ports and
// shared namespaces.
func jailExposedResources(inspect *InspectResult) []string {
	resources := make([]string, 0)

	devShared, sysShared := false, false
	hostNetwork := isHostNamespace(inspect.NetworkMode)
	for _, mount := range inspect.Mounts {
		if isInternalJailMount(mount) {
			continue
		}

		source := cleanMountPath(mount.Source)
		destination := cleanMountPath(mount.Destination)
		// Only a mount of the host /dev or /sys onto itself is namespace-wide
		// sharing. Another source mounted at /dev or /sys is still a host path
		// exposure and must show its actual source.
		if source == "/dev" && destination == "/dev" {
			devShared = true
			continue
		}
		if source == "/sys" && destination == "/sys" {
			sysShared = true
			continue
		}
		// Rootless Podman represents --device entries as bind mounts. List
		// those once as devices instead of duplicating them here, but only
		// when the mount actually comes from a requested device path: a
		// user volume mounted under /dev is a separate exposure.
		if isDeviceExpansionMount(mount, inspect.Devices) {
			continue
		}
		resources = append(resources, formatJailMount(mount))
	}

	seenDevices := make(map[string]struct{}, len(inspect.Devices))
	for _, device := range inspect.Devices {
		device = strings.TrimSpace(device)
		if device == "" {
			continue
		}
		if _, already := seenDevices[device]; already {
			continue
		}
		seenDevices[device] = struct{}{}
		resources = append(resources, device)
	}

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
	if isHostNamespace(inspect.IpcMode) {
		resources = append(resources, "host IPC namespace")
	}
	if isHostNamespace(inspect.PidMode) {
		resources = append(resources, "host PID namespace")
	}
	if hostNetwork {
		resources = append(resources, "host network namespace")
	}

	// Published ports are the inverse exception: the host accepts traffic
	// into the jail. They are meaningless with the host network namespace.
	if !hostNetwork {
		seenPorts := make(map[string]struct{}, len(inspect.Publish))
		for _, port := range inspect.Publish {
			port = strings.TrimSpace(port)
			if port == "" {
				continue
			}
			if _, already := seenPorts[port]; already {
				continue
			}
			seenPorts[port] = struct{}{}
			resources = append(resources, "published port "+port)
		}
	}

	return resources
}

func isHostNamespace(mode string) bool {
	return strings.EqualFold(strings.TrimSpace(mode), "host")
}

// isDeviceExpansionMount reports whether mount is the bind mount rootless
// Podman creates for a requested --device path (including the child nodes of a
// device directory such as /dev/dri).
func isDeviceExpansionMount(mount MountInfo, devices []string) bool {
	if len(devices) == 0 {
		return false
	}

	source := cleanMountPath(mount.Source)
	if source == "" {
		return false
	}

	for _, spec := range devices {
		devicePath, ok := DeviceHostPath(spec)
		if !ok {
			continue
		}
		devicePath = cleanMountPath(devicePath)
		if devicePath == "" || devicePath == "/" {
			continue
		}
		if source == devicePath || strings.HasPrefix(source, devicePath+"/") {
			return true
		}
	}

	return false
}

func cleanMountPath(path string) string {
	path = strings.TrimSpace(path)
	if path == "" {
		return ""
	}

	return filepath.Clean(path)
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

// isInternalJailMount reports whether a mount belongs to distrobox or the
// container manager itself rather than being an explicit exception to the jail.
//
// The destination alone is not enough: a user volume can be mounted at one of
// these destinations and would then be hidden from the warning. Internal mounts
// are matched by both their destination and their expected source/type.
func isInternalJailMount(mount MountInfo) bool {
	source := cleanMountPath(mount.Source)
	destination := cleanMountPath(mount.Destination)
	mountType := strings.ToLower(strings.TrimSpace(mount.Type))

	// Container-manager-owned filesystems (tmpfs, named/anonymous volumes,
	// devpts, ...) are not host paths exposed by the jail.
	switch mountType {
	case "tmpfs", "volume", "devpts", "mqueue", "cgroup", "cgroup2":
		return true
	}

	// Pseudo-sources identify container-manager filesystems when inspect does
	// not carry a mount type, as older container managers do.
	switch source {
	case "tmpfs", "devpts", "mqueue", "cgroup", "cgroup2":
		return true
	}

	switch destination {
	case "/usr/bin/entrypoint":
		return filepath.Base(source) == "distrobox-init"
	case "/usr/bin/distrobox-export":
		return filepath.Base(source) == "distrobox-export"
	case "/usr/bin/distrobox-host-exec":
		return filepath.Base(source) == "distrobox-host-exec"
	case "/etc/hosts", "/etc/resolv.conf", "/etc/hostname":
		return isInternalNetworkFileMount(source, destination)
	case "/run/.nopasswd", "/run/.distrobox.rootless", "/run/.distrobox.jail":
		return source == "" || source == "/dev/null"
	case "/var/log/journal":
		return source == "" || isContainerStoragePath(source)
	case "/sys/fs/selinux":
		return source == "" || source == "/sys/fs/selinux"
	case "/dev/pts", "/dev/ptmx", "/dev/shm", "/run/shm", "/dev/mqueue":
		// A host bind mount onto these paths is an exposure. Without a mount
		// type (older inspect data), keep the historical same-path match.
		return source == "" || source == "/dev/null" ||
			(mountType != "bind" && source == destination)
	case "/run/host/etc/localtime":
		return source == destination || sameHostFile(source, "/etc/localtime")
	case "/run/host/etc/locale.conf":
		return source == destination || sameHostFile(source, "/etc/locale.conf")
	case "/run/host/etc/default/locale":
		return source == destination || sameHostFile(source, "/etc/default/locale")
	}

	return false
}

// isInternalNetworkFileMount identifies the container manager's own
// /etc/hosts, /etc/resolv.conf and /etc/hostname bind mounts: either the host
// file mounted onto itself (shared host network) or the per-container copy the
// manager generates under its storage.
func isInternalNetworkFileMount(source, destination string) bool {
	if source == destination {
		return true
	}
	if filepath.Base(source) != filepath.Base(destination) {
		return false
	}

	return isContainerStoragePath(source)
}

func isContainerStoragePath(path string) bool {
	return strings.Contains(path, "/containers/") ||
		strings.Contains(path, "/container/") ||
		strings.Contains(path, "/var/lib/docker/")
}

// sameHostFile reports whether two paths refer to the same file after following
// symlinks. It is used for the host clock and locale files a jail mounts
// read-only, whose source may be shown resolved by the container manager.
func sameHostFile(a, b string) bool {
	if a == "" || b == "" {
		return false
	}
	if filepath.Clean(a) == filepath.Clean(b) {
		return true
	}

	ra, errA := filepath.EvalSymlinks(a)
	rb, errB := filepath.EvalSymlinks(b)
	return errA == nil && errB == nil && filepath.Clean(ra) == filepath.Clean(rb)
}
