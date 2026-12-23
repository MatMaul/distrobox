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
	"testing"

	"github.com/stretchr/testify/assert"
)

// jailCreateCommand is a create command shaped like the one makeCreateCommand
// emits: flags, image, then the distrobox-init argument block.
func jailCreateCommand(devices ...string) []string {
	command := []string{"podman", "create", "--name", "jail", "--label", "distrobox.jail=1"}
	for _, device := range devices {
		command = append(command, "--device", device)
	}

	return append(command,
		"alpine",
		"--verbose", "--name", "user", "--user", "1000",
	)
}

func TestCreateCommandArgs(t *testing.T) {
	args, ok := createCommandArgs(jailCreateCommand("/dev/kvm"))
	assert.True(t, ok)
	assert.Equal(t, "create", args[0])
	assert.NotContains(t, args, "podman")

	_, ok = createCommandArgs([]string{"podman", "run", "alpine"})
	assert.False(t, ok)
}

func TestCreateCommandImageIndex(t *testing.T) {
	index, ok := createCommandImageIndex(jailCreateCommand("/dev/kvm"))
	assert.True(t, ok)
	assert.Equal(t, "alpine", jailCreateCommand("/dev/kvm")[index])

	// A command without the distrobox-init block has no locatable image.
	_, ok = createCommandImageIndex([]string{"create", "--name", "jail", "alpine"})
	assert.False(t, ok)

	// A flag right before the marker is not an image.
	_, ok = createCommandImageIndex([]string{"create", "--name", "jail", "--entrypoint", "--verbose", "--name"})
	assert.False(t, ok)
}

func TestFilterCreateCommandDevices(t *testing.T) {
	command := []string{
		"create", "--device", "/dev/kvm", "--device=/dev/dri",
		"--device", "/dev/snd", "alpine", "--verbose",
	}

	filtered := filterCreateCommandDevices(command, []string{"/dev/kvm", "/dev/snd"})

	assert.Equal(t, []string{
		"create", "--device", "/dev/kvm",
		"--device", "/dev/snd", "alpine", "--verbose",
	}, filtered)
}

func TestSetCreateCommandLabel(t *testing.T) {
	t.Run("adds the label before the image", func(t *testing.T) {
		command := setCreateCommandLabel(jailCreateCommand("/dev/kvm"), "/dev/kvm /dev/dri")

		assert.Contains(t, command, "distrobox.jail.devices=/dev/kvm /dev/dri")
		index, ok := createCommandImageIndex(command)
		assert.True(t, ok)
		assert.Equal(t, "alpine", command[index])
	})

	t.Run("replaces an existing value", func(t *testing.T) {
		command := []string{"create", "--label", "distrobox.jail.devices=/dev/kvm", "alpine", "--verbose"}
		command = setCreateCommandLabel(command, "/dev/kvm /dev/dri")

		assert.Contains(t, command, "distrobox.jail.devices=/dev/kvm /dev/dri")
		assert.NotContains(t, command, "distrobox.jail.devices=/dev/kvm")
	})

	t.Run("replaces the inline form", func(t *testing.T) {
		command := []string{"create", "--label=distrobox.jail.devices=/dev/kvm", "alpine", "--verbose"}
		command = setCreateCommandLabel(command, "/dev/dri")

		assert.Contains(t, command, "--label=distrobox.jail.devices=/dev/dri")
	})
}

func TestRequestedJailDevices(t *testing.T) {
	// A device smuggled through --additional-flags is remembered too, and a
	// repeated entry is collapsed.
	requested := requestedJailDevices(
		[]string{"/dev/kvm"},
		[]string{"--device", "/dev/dri", "--device=/dev/kvm"},
	)

	assert.Equal(t, []string{"/dev/kvm", "/dev/dri"}, requested)
	assert.Empty(t, requestedJailDevices(nil, nil))
}
