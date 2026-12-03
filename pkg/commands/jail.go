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
)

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

	if !isHostPath(parts[0]) {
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

	source, err := expandHostPath(parts[0])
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

func isHostPath(path string) bool {
	return path == "~" || path == "." || path == ".." ||
		filepath.IsAbs(path) ||
		strings.HasPrefix(path, "~/") ||
		strings.HasPrefix(path, "./") ||
		strings.HasPrefix(path, "../")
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
