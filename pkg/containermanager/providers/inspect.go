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

package providers

import (
	"sort"
	"strings"
)

// publishFromCreateCommand recovers --publish/-p entries from the container's
// creation command. Both "--publish SPEC" and "--publish=SPEC" (and the short
// forms) are handled.
func publishFromCreateCommand(command []string) []string {
	var publish []string
	for i := 0; i < len(command); i++ {
		arg := command[i]
		if arg == "--" {
			break
		}
		switch {
		case arg == "--publish" || arg == "-p":
			if i+1 < len(command) {
				publish = append(publish, command[i+1])
				i++
			}
		case strings.HasPrefix(arg, "--publish="):
			publish = append(publish, strings.TrimPrefix(arg, "--publish="))
		case strings.HasPrefix(arg, "-p="):
			publish = append(publish, strings.TrimPrefix(arg, "-p="))
		case strings.HasPrefix(arg, "-p") && !strings.HasPrefix(arg, "--") && len(arg) > 2:
			publish = append(publish, arg[2:])
		}
	}

	return dedupeStrings(publish)
}

// publishFromPortBindings reconstructs --publish specs from inspect's
// HostConfig.PortBindings map, used when the engine does not record the create
// command (Docker).
func publishFromPortBindings(bindings map[string][]struct {
	HostIP   string `json:"HostIp"`
	HostPort string `json:"HostPort"`
}) []string {
	ports := make([]string, 0, len(bindings))
	for port := range bindings {
		ports = append(ports, port)
	}
	sort.Strings(ports)

	var publish []string
	for _, port := range ports {
		entries := bindings[port]
		if len(entries) == 0 {
			publish = append(publish, port)
			continue
		}
		for _, binding := range entries {
			switch {
			case binding.HostIP != "" && binding.HostPort != "":
				publish = append(publish, binding.HostIP+":"+binding.HostPort+":"+port)
			case binding.HostPort != "":
				publish = append(publish, binding.HostPort+":"+port)
			case binding.HostIP != "":
				publish = append(publish, binding.HostIP+"::"+port)
			default:
				publish = append(publish, port)
			}
		}
	}

	return dedupeStrings(publish)
}

func dedupeStrings(in []string) []string {
	out := make([]string, 0, len(in))
	seen := make(map[string]struct{}, len(in))
	for _, value := range in {
		value = strings.TrimSpace(value)
		if value == "" {
			continue
		}
		if _, ok := seen[value]; ok {
			continue
		}
		seen[value] = struct{}{}
		out = append(out, value)
	}

	if len(out) == 0 {
		return nil
	}

	return out
}

const deviceFlag = "--device"

// devicesFromCreateCommand recovers --device entries from the container's
// creation command. Rootless Podman represents devices as bind mounts instead
// of OCI device nodes, so inspect's HostConfig.Devices is empty for non-privileged
// containers even though devices were requested. The creation command still
// records the original --device flags.
func devicesFromCreateCommand(command []string) []string {
	var devices []string
	for i := 0; i < len(command); i++ {
		arg := command[i]
		if arg == "--" {
			break
		}
		switch {
		case arg == deviceFlag:
			if i+1 < len(command) {
				devices = append(devices, command[i+1])
				i++
			}
		case strings.HasPrefix(arg, deviceFlag+"="):
			devices = append(devices, strings.TrimPrefix(arg, deviceFlag+"="))
		}
	}

	return dedupeStrings(devices)
}
