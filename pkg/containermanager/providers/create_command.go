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
	"strings"

	"github.com/89luca89/distrobox/pkg/containermanager"
)

const (
	// initArgsMarker starts the distrobox-init argument block that
	// makeCreateCommand appends after the image, which is what makes the image
	// positional findable.
	initArgsMarker = "--verbose"
	// deviceFlag is the container-manager flag that exposes a host device.
	deviceFlag = "--device"
)

// createCommandArgs strips the engine invocation and any global options from a
// recorded create command, returning the arguments to hand back to the engine.
// It reports false when the record does not look like a create command at all,
// in which case it must not be replayed.
func createCommandArgs(recorded []string) ([]string, bool) {
	for index, arg := range recorded {
		if arg == "create" {
			return append([]string(nil), recorded[index:]...), true
		}
	}

	return nil, false
}

// createCommandImageIndex locates the image positional in a distrobox create
// command. The image always sits right before the distrobox-init argument
// block, which starts with --verbose, so the argument preceding the last
// occurrence of the marker is the image.
func createCommandImageIndex(command []string) (int, bool) {
	for index := len(command) - 1; index > 0; index-- {
		if command[index] != initArgsMarker {
			continue
		}
		image := command[index-1]
		if image == "" || strings.HasPrefix(image, "-") {
			return 0, false
		}

		return index - 1, true
	}

	return 0, false
}

// insertBeforeImage inserts args before the image positional of a create
// command, so the flags stay ahead of the image.
func insertBeforeImage(command, args []string) []string {
	if len(args) == 0 {
		return command
	}

	imageIndex, ok := createCommandImageIndex(command)
	if !ok {
		return command
	}

	updated := make([]string, 0, len(command)+len(args))
	updated = append(updated, command[:imageIndex]...)
	updated = append(updated, args...)
	updated = append(updated, command[imageIndex:]...)

	return updated
}

// filterCreateCommandDevices returns command with every --device entry whose
// spec is not in keep removed. Both the "--device SPEC" and the "--device=SPEC"
// forms are handled, because a recorded command may use either.
func filterCreateCommandDevices(command, keep []string) []string {
	kept := make(map[string]struct{}, len(keep))
	for _, spec := range keep {
		kept[spec] = struct{}{}
	}

	filtered := make([]string, 0, len(command))
	for index := 0; index < len(command); index++ {
		arg := command[index]
		switch {
		case arg == deviceFlag && index+1 < len(command):
			if _, ok := kept[command[index+1]]; ok {
				filtered = append(filtered, arg, command[index+1])
			}
			index++
		case strings.HasPrefix(arg, deviceFlag+"="):
			if _, ok := kept[strings.TrimPrefix(arg, deviceFlag+"=")]; ok {
				filtered = append(filtered, arg)
			}
		default:
			filtered = append(filtered, arg)
		}
	}

	return filtered
}

// setCreateCommandDevices makes the device set of a create command exactly
// devices: entries that are gone are removed and entries that came back are
// added before the image.
func setCreateCommandDevices(command, devices []string) []string {
	filtered := filterCreateCommandDevices(command, devices)

	present := make(map[string]struct{}, len(devices))
	for index := 0; index < len(filtered); index++ {
		arg := filtered[index]
		switch {
		case arg == deviceFlag && index+1 < len(filtered):
			present[filtered[index+1]] = struct{}{}
			index++
		case strings.HasPrefix(arg, deviceFlag+"="):
			present[strings.TrimPrefix(arg, deviceFlag+"=")] = struct{}{}
		}
	}

	missing := make([]string, 0, len(devices))
	for _, spec := range devices {
		if _, ok := present[spec]; ok {
			continue
		}
		missing = append(missing, deviceFlag, spec)
	}

	return insertBeforeImage(filtered, missing)
}

// setCreateCommandLabel sets the jail device request in command, or adds it
// before the image when the command does not set it yet.
func setCreateCommandLabel(command []string, value string) []string {
	key := containermanager.JailDevicesLabelKey
	entry := key + "=" + value

	for index := 0; index < len(command); index++ {
		arg := command[index]
		switch {
		case arg == "--label" && index+1 < len(command) && strings.HasPrefix(command[index+1], key+"="):
			command[index+1] = entry

			return command
		case strings.HasPrefix(arg, "--label="+key+"="):
			command[index] = "--label=" + entry

			return command
		}
	}

	return insertBeforeImage(command, []string{"--label", entry})
}

// requestedJailDevices is the device list a jail asks for: the explicit
// --device entries plus any --device passed through --additional-flags, so a
// device given through additional flags is remembered and replayed too.
func requestedJailDevices(devices, additionalFlags []string) []string {
	specs := make([]string, 0, len(devices))
	specs = append(specs, devices...)
	specs = append(specs, devicesFromCreateCommand(additionalFlags)...)

	requested := make([]string, 0, len(specs))
	seen := make(map[string]struct{}, len(specs))
	for _, spec := range specs {
		spec = strings.TrimSpace(spec)
		if spec == "" {
			continue
		}
		if _, ok := seen[spec]; ok {
			continue
		}
		seen[spec] = struct{}{}
		requested = append(requested, spec)
	}

	return requested
}

// jailDeviceRequestOptions records the devices a jail asks for as a label, so
// that a later enter can reconcile the container spec with the host even when a
// device disappears in the meantime.
func jailDeviceRequestOptions(devices, additionalFlags []string) []string {
	requested := requestedJailDevices(devices, additionalFlags)
	if len(requested) == 0 {
		return nil
	}

	return []string{
		"--label",
		containermanager.JailDevicesLabelKey + "=" + containermanager.JoinJailDevices(requested),
	}
}
