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
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/89luca89/distrobox/pkg/containermanager"
	"github.com/89luca89/distrobox/pkg/ui"
)

// jailForbiddenAdditionalFlags lists container-manager flags that would undo
// the jail boundary when passed through --additional-flags. Resource limits and
// other non-isolation flags stay allowed.
var jailForbiddenAdditionalFlags = map[string]string{
	"--privileged":         "it exposes all host devices",
	"--volume":             "mount host paths with the jail --volume flag so they are validated and reported",
	"-v":                   "mount host paths with the jail --volume flag so they are validated and reported",
	"--mount":              "mount host paths with the jail --volume flag so they are validated and reported",
	"--tmpfs":              "tmpfs mounts must be requested through the jail options",
	"--rootfs":             "the jail root filesystem must come from the image",
	"--volume-driver":      "host volume drivers must not be added to a jail",
	"--device":             "expose devices with the jail --device or --share-host-dev-sys flag",
	"--device-cgroup-rule": "expose devices with the jail --device or --share-host-dev-sys flag",
	"--gpus":               "expose GPUs with the jail --device flag (for example a CDI device)",
	"--network":            "share the network with --share-host-netns instead",
	"--net":                "share the network with --share-host-netns instead",
	"--pod":                "a jail must not join a pod",
	"--pid":                "share the PID namespace with --share-host-pid instead",
	"--ipc":                "share the IPC namespace with --share-host-ipc instead",
	"--userns":             "the jail relies on the container manager's rootless user namespace",
	"--uidmap":             "the jail relies on the container manager's rootless user namespace",
	"--gidmap":             "the jail relies on the container manager's rootless user namespace",
	"--subuidname":         "the jail relies on the container manager's rootless user namespace",
	"--subgidname":         "the jail relies on the container manager's rootless user namespace",
	"--uts":                "a jail must not share the host UTS namespace",
	"--cgroupns":           "a jail must not share the host cgroup namespace",
	"--security-opt":       "the jail sets its own LSM and seccomp options",
	"--env-host":           "copying the host environment into a jail would leak host secrets",
}

// validateJailAdditionalFlags rejects --additional-flags entries that would
// undermine the jail's mount, device, namespace or user-namespace isolation.
func validateJailAdditionalFlags(flags []string) error {
	for i := 0; i < len(flags); i++ {
		token := flags[i]
		if token == "--" {
			return errors.New("jail does not allow '--' in --additional-flags")
		}

		name, value, hasValue := jailFlagToken(token)
		if name == "" {
			continue
		}

		if reason, blocked := jailForbiddenAdditionalFlags[name]; blocked {
			return fmt.Errorf("jail does not allow %s in --additional-flags: %s", name, reason)
		}

		if name == "--label" || name == "-l" {
			if !hasValue && i+1 < len(flags) {
				value = flags[i+1]
			}
			if strings.HasPrefix(strings.TrimSpace(value), "distrobox.") {
				return fmt.Errorf("jail does not allow overriding the %q label in --additional-flags", value)
			}
		}
	}

	return nil
}

// jailFlagToken returns the flag name of a token (long flag or short flag),
// its inline value if any, and whether a value was attached with '=' or directly
// to a short flag. Bare words, "-" and "--" are not flags.
func jailFlagToken(token string) (string, string, bool) {
	if len(token) < 2 || token[0] != '-' || token == "--" {
		return "", "", false
	}

	if strings.HasPrefix(token, "--") {
		if name, value, found := strings.Cut(token, "="); found {
			return name, value, true
		}
		return token, "", false
	}

	name := token[:2]
	if len(token) == 2 {
		return name, "", false
	}
	if token[2] == '=' {
		return name, token[3:], true
	}
	if _, blocked := jailForbiddenAdditionalFlags[name]; blocked {
		return name, token[2:], true
	}
	// Combined short boolean flags (for example -itv) can hide a blocked
	// shorthand. Scan the leading shorthand letters, stopping at a value.
	for i := 1; i < len(token); i++ {
		c := token[i]
		if c == '=' || !((c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z')) {
			break
		}
		if _, blocked := jailForbiddenAdditionalFlags["-"+string(c)]; blocked {
			return "-" + string(c), "", false
		}
	}

	return name, token[2:], true
}

// resolveJailDeviceAlias maps convenient names to the host device paths they
// expose. Anything else is passed through unchanged so CDI names such as
// "nvidia.com/gpu=all" keep working.
func resolveJailDeviceAlias(device string) (string, bool) {
	switch device {
	case "dri":
		return "/dev/dri", true
	case "kvm":
		return "/dev/kvm", true
	case "snd", "alsa":
		return "/dev/snd", true
	case "input":
		return "/dev/input", true
	case "usb":
		return "/dev/bus/usb", true
	case "fuse":
		return "/dev/fuse", true
	case "tun":
		return "/dev/net/tun", true
	case "vhost-net":
		return "/dev/vhost-net", true
	case "vfio":
		return "/dev/vfio", true
	default:
		return "", false
	}
}

// normalizeJailVolumes turns the convenience forms accepted by create-jail into
// regular container-manager volume specs. A bare host path is mounted at the
// same absolute path, read-write. Sources that look like host paths are ~ and
// relative expanded, then checked for existence so a typo fails before the
// container is created. Names without a path prefix (e.g. "myvol:/data") are
// left alone and treated as runtime-defined volumes.
func normalizeJailVolumes(volumes []string) ([]string, error) {
	normalized := make([]string, 0, len(volumes))
	for _, volume := range volumes {
		if strings.TrimSpace(volume) == "" {
			continue
		}

		spec, err := normalizeJailVolume(volume)
		if err != nil {
			return nil, err
		}
		normalized = append(normalized, spec)
	}

	return normalized, nil
}

func normalizeJailVolume(volume string) (string, error) {
	parts := strings.Split(volume, ":")

	if len(parts) == 1 {
		return normalizeBareHostVolume(volume)
	}

	if !IsHostPath(parts[0]) {
		// Podman treats any source that does not start with '/', '.', or '~'
		// as a named volume. A source that contains a slash is almost always a
		// relative path the user forgot to prefix, and letting Podman fail on
		// the volume name later is confusing, so reject it here.
		if strings.Contains(parts[0], "/") {
			return "", fmt.Errorf(
				"ambiguous jail volume source %q: use %q to mount a host path, or a plain name for a named volume",
				parts[0], "./"+parts[0],
			)
		}

		return volume, nil
	}

	source, err := ExpandHostPath(parts[0])
	if err != nil {
		return "", err
	}
	if source == "/" {
		return "", errors.New("refusing to mount the host root as a volume; mount the directories you need instead")
	}
	if err := ensureHostPath(source); err != nil {
		return "", err
	}
	parts[0] = source

	return strings.Join(parts, ":"), nil
}

// IsHostPath reports whether a volume source or a create-jail positional
// argument is written as a host path rather than as a name: ".", "..", "~", an
// absolute path, or one of the ~/, ./, ../ prefixes. A bare word is a name, so
// `myvol:/data` is a named volume and `create-jail mybox` is a container name.
func IsHostPath(path string) bool {
	return path == "~" || path == "." || path == ".." ||
		filepath.IsAbs(path) ||
		strings.HasPrefix(path, "~/") ||
		strings.HasPrefix(path, "./") ||
		strings.HasPrefix(path, "../")
}

// jailVolumeSensitivePath reports the sensitive host root that source exposes,
// if any, including through a symlink. The shared implementation keeps the
// create-time and enter-time warnings in agreement.
func jailVolumeSensitivePath(source string) (string, string, bool) {
	return containermanager.JailSensitiveHostPath(source)
}

// warnJailSensitiveVolumes warns about normalized jail volumes whose host
// source is (or resolves into) a sensitive host filesystem. --volume is a full
// trust boundary: anything mounted there is visible to everything in the jail.
func warnJailSensitiveVolumes(printer *ui.Printer, volumes []string) {
	if printer == nil {
		return
	}

	for _, volume := range volumes {
		source := volume
		if before, _, found := strings.Cut(volume, ":"); found {
			source = before
		}
		if !IsHostPath(source) {
			continue
		}

		path, reason, sensitive := jailVolumeSensitivePath(source)
		if !sensitive {
			continue
		}

		printer.PrintWarningln(
			"Warning: jail volume %q exposes host path %s: %s. --volume is a full trust boundary.",
			volume, path, reason,
		)
	}
}

// normalizeJailDevices resolves the short device names accepted by create-jail.
// Unknown values (device paths, CDI names) are passed through untouched. Entries
// are not split on commas: the container manager's own device syntax uses commas
// (for example a CDI list such as "nvidia.com/gpu=0,1"), so multiple devices are
// passed by repeating --device instead.
func normalizeJailDevices(devices []string) ([]string, error) {
	normalized := make([]string, 0, len(devices))
	for _, entry := range devices {
		device := strings.TrimSpace(entry)
		if device == "" {
			continue
		}
		if device == "all" {
			return nil, errors.New("--device all is not supported; use --share-host-dev-sys to expose all host devices")
		}
		if alias, ok := resolveJailDeviceAlias(device); ok {
			device = alias
		}
		normalized = append(normalized, device)
	}

	return normalized, nil
}
