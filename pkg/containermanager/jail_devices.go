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
	"encoding/json"
	"strings"
	"unicode"
)

// SplitJailDevices parses the device list stored in the JailDevicesLabelKey
// label. Ordinary devices are space separated: a container-manager device
// spec may contain commas (a CDI list such as "nvidia.com/gpu=0,1"), so a
// comma-separated list would not round-trip. A spec containing whitespace
// (for example a device path with a space) is stored as a JSON array instead.
func SplitJailDevices(value string) []string {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return nil
	}

	if strings.HasPrefix(trimmed, "[") {
		var devices []string
		if err := json.Unmarshal([]byte(trimmed), &devices); err == nil {
			return devices
		}
	}

	return strings.Fields(value)
}

// JoinJailDevices renders devices for the JailDevicesLabelKey label.
func JoinJailDevices(devices []string) string {
	if len(devices) == 0 {
		return ""
	}

	for _, device := range devices {
		if device == "" || strings.IndexFunc(device, unicode.IsSpace) >= 0 {
			encoded, err := json.Marshal(devices)
			if err == nil {
				return string(encoded)
			}
			break
		}
	}

	return strings.Join(devices, " ")
}

// DeviceHostPath returns the host path a device spec exposes and whether the
// spec refers to one at all.
//
// A spec is either a host path ("/dev/kvm"), a "host:container[:permissions]"
// triplet, or a runtime-defined name such as a CDI device
// ("nvidia.com/gpu=all"). Only the first form has a path that can be checked
// against the host.
func DeviceHostPath(spec string) (string, bool) {
	source, _, _ := strings.Cut(spec, ":")
	source = strings.TrimSpace(source)
	if !strings.HasPrefix(source, "/") {
		return "", false
	}

	return source, true
}

// DeviceIdentity returns the comparison key for a device spec. Inspect reports
// host devices by their host path, while the requested list keeps the full
// spec (for example "/dev/kvm:/dev/kvm:rwm"), so host-path specs compare by
// that path. Runtime-defined specs such as CDI names compare verbatim.
func DeviceIdentity(spec string) string {
	spec = strings.TrimSpace(spec)
	if path, ok := DeviceHostPath(spec); ok {
		return path
	}

	return spec
}

// JailEffectiveDevices reports which of the requested devices can be exposed
// right now, and which ones are gone from the host.
//
// Specs that cannot be verified (CDI names) always count as available. This
// matters beyond correctness: a device that is never dropped can never look
// absent from the spec either, so an unverifiable device cannot make a jail
// recreate itself on every enter.
func JailEffectiveDevices(requested []string, exists func(string) bool) ([]string, []string) {
	effective := make([]string, 0, len(requested))
	missing := make([]string, 0)
	seen := make(map[string]struct{}, len(requested))

	for _, spec := range requested {
		if spec == "" {
			continue
		}
		if _, ok := seen[spec]; ok {
			continue
		}
		seen[spec] = struct{}{}

		if path, ok := DeviceHostPath(spec); ok && !exists(path) {
			missing = append(missing, spec)
			continue
		}
		effective = append(effective, spec)
	}

	return effective, missing
}

// JailDeviceMismatch reports the devices to add to and to drop from a jail's
// configured device set to reach the effective one. Specs are compared by
// DeviceIdentity, so the host paths reported by inspect match the full specs
// kept as requested by the label. An empty add and drop means the spec already
// matches the host and nothing has to be recreated.
func JailDeviceMismatch(configured, effective []string) ([]string, []string) {
	configuredSet := make(map[string]struct{}, len(configured))
	for _, spec := range configured {
		configuredSet[DeviceIdentity(spec)] = struct{}{}
	}
	effectiveSet := make(map[string]struct{}, len(effective))
	for _, spec := range effective {
		effectiveSet[DeviceIdentity(spec)] = struct{}{}
	}

	add := make([]string, 0, len(effective))
	for _, spec := range effective {
		if _, ok := configuredSet[DeviceIdentity(spec)]; !ok {
			add = append(add, spec)
		}
	}

	drop := make([]string, 0, len(configured))
	for _, spec := range configured {
		if _, ok := effectiveSet[DeviceIdentity(spec)]; !ok {
			drop = append(drop, spec)
		}
	}

	return add, drop
}
