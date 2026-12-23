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
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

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

func TestJailExposedResourcesSkipsDeviceBindMountsWhenDevicesAreKnown(t *testing.T) {
	inspect := &InspectResult{
		Mounts: []MountInfo{
			{Source: "/dev/dri/card0", Destination: "/dev/dri/card0", Options: "rbind,rw"},
			{Source: "/work", Destination: "/work", Options: "rbind,rw"},
		},
		Devices:     []string{"/dev/dri"},
		NetworkMode: "private",
	}

	assert.Equal(t, []string{"/work:/work", "/dev/dri"}, jailExposedResources(inspect))
}

func TestJailExposedResourcesKeepsDeviceBindMountsWithoutDeviceInfo(t *testing.T) {
	inspect := &InspectResult{
		Mounts: []MountInfo{
			{Source: "/dev/dri/card0", Destination: "/dev/dri/card0", Options: "rbind,rw"},
		},
		NetworkMode: "private",
	}

	assert.Equal(t, []string{"/dev/dri/card0:/dev/dri/card0"}, jailExposedResources(inspect))
}

func TestJailExposedResourcesKeepsUserMountsAtInternalDestinations(t *testing.T) {
	inspect := &InspectResult{
		Mounts: []MountInfo{
			{Source: "/secret/hosts", Destination: "/etc/hosts", Options: "ro"},
			{Source: "/secret/run-host", Destination: "/run/host/secret", Options: "ro"},
			{Source: "/secret/entrypoint", Destination: "/usr/bin/entrypoint", Options: "ro"},
			{Source: "/secret/shm", Destination: "/dev/shm", Options: "rw"},
		},
		NetworkMode: "private",
	}

	assert.Equal(t, []string{
		"/secret/hosts:/etc/hosts:ro",
		"/secret/run-host:/run/host/secret:ro",
		"/secret/entrypoint:/usr/bin/entrypoint:ro",
		"/secret/shm:/dev/shm",
	}, jailExposedResources(inspect))
}

func TestJailExposedResourcesKeepsNonDeviceMountsUnderDev(t *testing.T) {
	inspect := &InspectResult{
		Mounts: []MountInfo{
			{Source: "/dev/dri/card0", Destination: "/dev/dri/card0", Options: "rbind,rw"},
			{Source: "/secret", Destination: "/dev/extra", Options: "ro"},
			{Source: "/work", Destination: "/work", Options: "rbind,rw"},
		},
		Devices:     []string{"/dev/dri"},
		NetworkMode: "private",
	}

	assert.Equal(t, []string{"/secret:/dev/extra:ro", "/work:/work", "/dev/dri"}, jailExposedResources(inspect))
}

func TestJailExposedResourcesDoesNotHideForeignSourceAtDevOrSys(t *testing.T) {
	inspect := &InspectResult{
		Mounts: []MountInfo{
			{Source: "/secret", Destination: "/dev", Options: "rbind,rw"},
			{Source: "/secret/sys", Destination: "/sys", Options: "rbind,rw"},
		},
		NetworkMode: "private",
	}

	assert.Equal(t, []string{"/secret:/dev", "/secret/sys:/sys"}, jailExposedResources(inspect))
}

func TestJailExposedResourcesIncludesPublishedPorts(t *testing.T) {
	inspect := &InspectResult{
		Publish:     []string{"8080:80", "127.0.0.1:9000:9000/udp", "8080:80"},
		NetworkMode: "private",
	}

	assert.Equal(t, []string{
		"published port 8080:80",
		"published port 127.0.0.1:9000:9000/udp",
	}, jailExposedResources(inspect))
}

func TestJailExposedResourcesOmitsIgnoredPublishedPortsWithHostNetwork(t *testing.T) {
	inspect := &InspectResult{
		Publish:     []string{"8080:80"},
		NetworkMode: "host",
	}

	assert.Equal(t, []string{"host network namespace"}, jailExposedResources(inspect))
}

func TestJailExposedResourcesReportsHostRootAndRunHost(t *testing.T) {
	inspect := &InspectResult{
		Mounts: []MountInfo{
			{Source: "/", Destination: "/run/host", Options: "rbind,rw"},
		},
		NetworkMode: "private",
	}

	assert.Equal(t, []string{"/:/run/host"}, jailExposedResources(inspect))
}

func TestJailExposedResourcesSkipsContainerManagedMounts(t *testing.T) {
	inspect := &InspectResult{
		Mounts: []MountInfo{
			{Source: "/dev/shm", Destination: "/dev/shm", Type: "tmpfs"},
			{Source: "/var/lib/containers/storage/volumes/abc/_data", Destination: "/var/log/journal", Type: "volume"},
			{Source: "/run/user/1000/containers/overlay-containers/1/userdata/hosts", Destination: "/etc/hosts", Type: "bind"},
			{Source: "/work", Destination: "/work", Type: "bind"},
		},
		NetworkMode: "private",
	}

	assert.Equal(t, []string{"/work:/work"}, jailExposedResources(inspect))
}

func TestJailExposedResourcesKeepsHostBindMountOntoRuntimePath(t *testing.T) {
	inspect := &InspectResult{
		Mounts: []MountInfo{
			{Source: "/dev/shm", Destination: "/dev/shm", Type: "bind"},
			{Source: "/dev/pts", Destination: "/dev/pts", Type: "bind"},
		},
		NetworkMode: "private",
	}

	assert.Equal(t, []string{"/dev/shm:/dev/shm", "/dev/pts:/dev/pts"}, jailExposedResources(inspect))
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

	t.Run("warns about sensitive mounts and symlink targets", func(t *testing.T) {
		link := filepath.Join(t.TempDir(), "proclink")
		require.NoError(t, os.Symlink("/proc", link))

		var out bytes.Buffer
		printer := ui.NewPrinter(&out, false)
		inspect := &InspectResult{
			Mounts: []MountInfo{
				{Source: "/run/user/1000", Destination: "/run/user/1000", Options: "rw"},
				{Source: link, Destination: "/proc", Options: "ro"},
				{Source: "/work", Destination: "/work", Options: "rw"},
			},
			NetworkMode: "private",
		}

		PrintJailWarning(printer, "agent", inspect)

		output := out.String()
		assert.Contains(t, output, "exposes sensitive host path /run/user/1000")
		assert.Contains(t, output, "runtime state and sockets")
		assert.Contains(t, output, "exposes sensitive host path /proc")
		assert.Contains(t, output, "trust boundary")
		assert.NotContains(t, output, "exposes sensitive host path /work")
	})

	t.Run("warns when the host root is mounted at run host", func(t *testing.T) {
		var out bytes.Buffer
		printer := ui.NewPrinter(&out, false)
		inspect := &InspectResult{
			Mounts:      []MountInfo{{Source: "/", Destination: "/run/host", Options: "rbind,rw"}},
			NetworkMode: "private",
		}

		PrintJailWarning(printer, "agent", inspect)

		assert.Contains(t, out.String(), "/:/run/host")
		assert.Contains(t, out.String(), "exposes sensitive host path /")
	})
}

func TestPrintJailDevicesGone(t *testing.T) {
	var output bytes.Buffer
	printer := ui.NewPrinter(&output, false)

	PrintJailDevicesGone(printer, "jail", []string{"/dev/null", "/dev/distrobox-test-missing-device"})

	// Only the device that is actually gone is named.
	assert.Contains(t, output.String(), "/dev/distrobox-test-missing-device")
	assert.NotContains(t, output.String(), "/dev/null")
	assert.Contains(t, output.String(), "starting it will fail")
	assert.Contains(t, output.String(), "recreate the jail")
}

func TestPrintJailDevicesGoneStaysQuietWhenAllPresent(t *testing.T) {
	var output bytes.Buffer
	printer := ui.NewPrinter(&output, false)

	PrintJailDevicesGone(printer, "jail", []string{"/dev/null", "nvidia.com/gpu=all"})

	// Nothing missing, and an unverifiable CDI spec is never reported.
	assert.Empty(t, output.String())
}
