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
	"bytes"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/89luca89/distrobox/pkg/ui"
)

func TestJailExposedResources(t *testing.T) {
	inspect := &InspectResult{
		Mounts: []MountInfo{
			{Source: "/path/to/distrobox-init", Destination: "/usr/bin/entrypoint", Options: "ro"},
			{Source: "/etc/hosts", Destination: "/etc/hosts", Options: "ro"},
			{Source: "/run/host/etc/localtime", Destination: "/run/host/etc/localtime", Options: "ro"},
			{Source: "/work", Destination: "/work", Options: "rbind,rw"},
			{Source: "/src", Destination: "/src", Options: "ro"},
			{Source: "/dev", Destination: "/dev", Options: "rbind"},
			{Source: "/sys", Destination: "/sys", Options: "rbind"},
		},
		Devices:     []string{"/dev/kvm", "/dev/dri"},
		IpcMode:     "host",
		PidMode:     "host",
		NetworkMode: "host",
	}

	assert.Equal(t, []string{
		"/work:/work",
		"/src:/src:ro",
		"/dev/kvm",
		"/dev/dri",
		"/dev, /sys",
		"host IPC namespace",
		"host PID namespace",
		"host network namespace",
	}, jailExposedResources(inspect))
}

func TestJailExposedResourcesEmpty(t *testing.T) {
	inspect := &InspectResult{
		Mounts: []MountInfo{
			{Source: "/path/to/distrobox-init", Destination: "/usr/bin/entrypoint"},
			{Source: "/etc/resolv.conf", Destination: "/etc/resolv.conf"},
		},
		NetworkMode: "private",
	}

	assert.Empty(t, jailExposedResources(inspect))
}

func TestPrintJailWarning(t *testing.T) {
	t.Run("lists resources", func(t *testing.T) {
		var out bytes.Buffer
		printer := ui.NewPrinter(&out, false)
		inspect := &InspectResult{
			Mounts:      []MountInfo{{Source: "/work", Destination: "/work", Options: "rw"}},
			Devices:     []string{"/dev/kvm"},
			NetworkMode: "private",
		}

		PrintJailWarning(printer, "agent", inspect)

		assert.Contains(t, out.String(), "Warning: 'agent' is a jail.")
		assert.Contains(t, out.String(), "  - /work:/work")
		assert.Contains(t, out.String(), "  - /dev/kvm")
	})

	t.Run("reports when nothing is exposed", func(t *testing.T) {
		var out bytes.Buffer
		printer := ui.NewPrinter(&out, false)
		inspect := &InspectResult{NetworkMode: "private"}

		PrintJailWarning(printer, "agent", inspect)

		assert.Contains(t, out.String(), "No host paths or devices are exposed")
	})
}
