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
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/89luca89/distrobox/pkg/containermanager"
	"github.com/89luca89/distrobox/pkg/ui"
)

// missingDevice is a host path no test machine has, standing in for a device
// that was unplugged after the jail was created.
const missingDevice = "/dev/distrobox-test-missing-device"

// presentDevice is one of the two host paths used for the "device came back"
// direction. Both /dev/null and /dev/zero always exist.
const (
	presentDevice  = "/dev/null"
	presentDevice2 = "/dev/zero"
)

// installLoggingFakePodman puts a fake podman first on PATH that records every
// invocation into a log file, so a test can assert the exact command sequence a
// heal runs without a container runtime.
func installLoggingFakePodman(t *testing.T) string {
	t.Helper()

	logFile := filepath.Join(t.TempDir(), "podman.log")
	t.Setenv("FAKE_LOG_FILE", logFile)

	runtimeDir := t.TempDir()
	runtimePath := filepath.Join(runtimeDir, "podman")

	const script = `#!/bin/sh
cmd="$1"
shift
if [ "$cmd" = "inspect" ]; then
  if [ -n "$FAKE_INSPECT_STDOUT" ]; then
    printf "%s" "$FAKE_INSPECT_STDOUT"
  fi
  exit 0
fi
{
  printf 'cmd %s\n' "$cmd"
  for a in "$@"; do
    printf 'arg %s\n' "$a"
  done
} >> "$FAKE_LOG_FILE"
case "$cmd" in
  container)
    case "$1" in
      diff) [ -n "$FAKE_DIFF_STDOUT" ] && printf "%s" "$FAKE_DIFF_STDOUT" ;;
    esac
    ;;
  images)
    [ -n "$FAKE_IMAGES_STDOUT" ] && printf "%s" "$FAKE_IMAGES_STDOUT"
    ;;
esac
exit 0
`

	require.NoError(t, os.WriteFile(runtimePath, []byte(script), 0o755))
	t.Setenv("PATH", runtimeDir+":"+os.Getenv("PATH"))

	return logFile
}

// fakeEngineCalls returns the recorded invocations, one space-joined line each.
func fakeEngineCalls(t *testing.T, logFile string) []string {
	t.Helper()

	raw, err := os.ReadFile(logFile)
	if err != nil && !os.IsNotExist(err) {
		require.NoError(t, err)
	}

	calls := make([]string, 0)
	for _, line := range strings.Split(strings.TrimSpace(string(raw)), "\n") {
		switch {
		case strings.HasPrefix(line, "cmd "):
			calls = append(calls, strings.TrimPrefix(line, "cmd "))
		case strings.HasPrefix(line, "arg ") && len(calls) > 0:
			calls[len(calls)-1] += " " + strings.TrimPrefix(line, "arg ")
		}
	}

	return calls
}

// jailInspectResult is a stopped jail asking for the given devices, with the
// create command the engine recorded for it.
func jailInspectResult(requested []string) *containermanager.InspectResult {
	return &containermanager.InspectResult{
		ContainerID:     "jail-id",
		ContainerStatus: "exited",
		ContainerImage:  "alpine",
		Devices:         requested,
		Jail:            true,
		Labels: map[string]string{
			containermanager.JailLabelKey:        "1",
			containermanager.JailDevicesLabelKey: containermanager.JoinJailDevices(requested),
		},
		CreateCommand: jailCreateCommand(requested...),
	}
}

func healCommand(t *testing.T, output *bytes.Buffer) (*Podman, *ui.Printer) {
	t.Helper()

	return NewPodman(false, "sudo", false, false), ui.NewPrinter(output, false)
}

func TestHealJailDevicesDropsMissingDevice(t *testing.T) {
	logFile := installLoggingFakePodman(t)
	t.Setenv("FAKE_DIFF_STDOUT", "A /etc/changed")
	t.Setenv("FAKE_IMAGES_STDOUT", "localhost/jail-heal:20200101-000000\n")

	config := jailInspectResult([]string{presentDevice, missingDevice})
	output := &bytes.Buffer{}
	podman, printer := healCommand(t, output)

	healed, err := podman.healJailDevices(t.Context(), "jail", config, printer, false)
	require.NoError(t, err)
	require.True(t, healed)

	assert.Contains(t, output.String(), missingDevice)
	assert.Contains(t, output.String(), "no longer exists")

	calls := fakeEngineCalls(t, logFile)
	require.Len(t, calls, 6, strings.Join(calls, "\n"))

	// The container filesystem is committed before the container is removed, so
	// changes made inside the jail survive.
	assert.Contains(t, calls[0], "container diff jail")
	assert.Contains(t, calls[1], "container commit jail-id localhost/jail-heal:")
	assert.Contains(t, calls[2], "rm --force --volumes jail")

	recreate := calls[3]
	assert.True(t, strings.HasPrefix(recreate, "create "), recreate)
	assert.Contains(t, recreate, "--device "+presentDevice)
	assert.NotContains(t, recreate, missingDevice+" --verbose")
	assert.Contains(t, recreate, "distrobox.jail.devices="+presentDevice+" "+missingDevice)
	assert.Contains(t, recreate, "localhost/jail-heal:")
	assert.NotContains(t, recreate, " alpine ")

	// The previous heal image is pruned, the new one is kept.
	assert.Contains(t, calls[4], "images ")
	assert.Contains(t, calls[5], "rmi localhost/jail-heal:20200101-000000")
}

func TestHealJailDevicesExposesReturnedDevice(t *testing.T) {
	logFile := installLoggingFakePodman(t)

	// The jail was created while presentDevice2 was gone, so it is missing from
	// the spec while the request still asks for it and the host has it again.
	config := jailInspectResult([]string{presentDevice, presentDevice2})
	config.Devices = []string{presentDevice}
	config.CreateCommand = jailCreateCommand(presentDevice)

	output := &bytes.Buffer{}
	podman, printer := healCommand(t, output)

	healed, err := podman.healJailDevices(t.Context(), "jail", config, printer, false)
	require.NoError(t, err)
	require.True(t, healed)

	assert.Contains(t, output.String(), "available again")

	calls := fakeEngineCalls(t, logFile)
	// No diff change, so the recreated container reuses its current image.
	require.Len(t, calls, 3, strings.Join(calls, "\n"))
	assert.Equal(t, "container diff jail", calls[0])
	assert.Contains(t, calls[1], "rm --force --volumes jail")

	recreate := calls[2]
	assert.Contains(t, recreate, "--device "+presentDevice+" --device "+presentDevice2)
	assert.Contains(t, recreate, " alpine ")
}

func TestHealJailDevicesLeavesMatchingJailAlone(t *testing.T) {
	logFile := installLoggingFakePodman(t)

	config := jailInspectResult([]string{presentDevice})
	output := &bytes.Buffer{}
	podman, printer := healCommand(t, output)

	healed, err := podman.healJailDevices(t.Context(), "jail", config, printer, false)
	require.NoError(t, err)
	assert.False(t, healed)
	assert.Empty(t, fakeEngineCalls(t, logFile))
	assert.Empty(t, output.String())
}

// TestHealJailDevicesMatchesInspectHostPathToSpec guards against churn: inspect
// reports only the host path while the requested label keeps the full spec.
func TestHealJailDevicesMatchesInspectHostPathToSpec(t *testing.T) {
	logFile := installLoggingFakePodman(t)

	spec := presentDevice + ":" + presentDevice + ":rwm"
	config := jailInspectResult([]string{spec})
	config.Devices = []string{presentDevice}

	output := &bytes.Buffer{}
	podman, printer := healCommand(t, output)

	healed, err := podman.healJailDevices(t.Context(), "jail", config, printer, false)
	require.NoError(t, err)
	assert.False(t, healed)
	assert.Empty(t, fakeEngineCalls(t, logFile))
	assert.Empty(t, output.String())
}

func TestHealJailDevicesRoundTripsDevicePathWithSpace(t *testing.T) {
	logFile := installLoggingFakePodman(t)

	spec := "/dev/distrobox test device"
	config := jailInspectResult([]string{spec})
	config.Devices = []string{presentDevice}

	output := &bytes.Buffer{}
	podman, printer := healCommand(t, output)

	healed, err := podman.healJailDevices(t.Context(), "jail", config, printer, false)
	require.NoError(t, err)
	require.True(t, healed)

	calls := fakeEngineCalls(t, logFile)
	require.NotEmpty(t, calls)
	recreate := calls[len(calls)-1]
	assert.Contains(t, recreate, `--label distrobox.jail.devices=["/dev/distrobox test device"]`)
}

func TestHealJailDevicesLeavesRunningJailAlone(t *testing.T) {
	logFile := installLoggingFakePodman(t)

	config := jailInspectResult([]string{missingDevice})
	config.ContainerStatus = containermanager.RunningStatus

	output := &bytes.Buffer{}
	podman, printer := healCommand(t, output)

	healed, err := podman.healJailDevices(t.Context(), "jail", config, printer, false)
	require.NoError(t, err)
	assert.False(t, healed)
	assert.Empty(t, fakeEngineCalls(t, logFile))
}

func TestHealJailDevicesWithoutCreateCommandWarns(t *testing.T) {
	logFile := installLoggingFakePodman(t)

	config := jailInspectResult([]string{missingDevice})
	config.CreateCommand = nil

	output := &bytes.Buffer{}
	podman, printer := healCommand(t, output)

	healed, err := podman.healJailDevices(t.Context(), "jail", config, printer, false)
	require.NoError(t, err)
	assert.False(t, healed)
	assert.Contains(t, output.String(), "create command was not recorded")
	assert.Empty(t, fakeEngineCalls(t, logFile))
}

func TestHealJailDevicesUnlabelledJailUsesSpec(t *testing.T) {
	installLoggingFakePodman(t)
	t.Setenv("FAKE_DIFF_STDOUT", "")

	// A jail created before the request was labelled: the spec is the request,
	// so a vanished device is still dropped.
	config := jailInspectResult([]string{missingDevice})
	config.Labels = map[string]string{containermanager.JailLabelKey: "1"}

	output := &bytes.Buffer{}
	podman, printer := healCommand(t, output)

	healed, err := podman.healJailDevices(t.Context(), "jail", config, printer, false)
	require.NoError(t, err)
	require.True(t, healed)

	assert.Contains(t, output.String(), "no longer exists")
}

// jailInspectJSON renders the podman inspect document of a jail, including the
// create command the engine recorded for it.
func jailInspectJSON(requested []string, status string) string {
	quoted := make([]string, 0, len(requested))
	for _, spec := range requested {
		quoted = append(quoted, `"--device", "`+spec+`", `)
	}
	devices := strings.Join(quoted, "")

	return `[{
  "Id": "jail-id",
  "State": {"Status": "` + status + `"},
  "ImageName": "alpine",
  "Args": ["--verbose", "--name", "user", "--user", "1000", "--home", "/home/testuser"],
  "Config": {
    "Image": "alpine",
    "Labels": {
      "manager": "distrobox",
      "distrobox.jail": "1",
      "distrobox.jail.devices": "` + containermanager.JoinJailDevices(requested) + `"
    },
    "Env": ["HOME=/home/testuser", "PATH=/usr/bin:/bin", "SHELL=/bin/sh"],
    "CreateCommand": ["podman", "create", "--name", "jail", ` + devices + `"alpine", "--verbose", "--name", "user", "--user", "1000"]
  },
  "HostConfig": {"NetworkMode": "host", "IpcMode": "host", "PidMode": "host"},
  "Mounts": []
}]`
}

// TestPodmanEnterHealsJailBeforeStart covers the wiring: entering a stopped jail
// whose device is gone recreates the container before any start attempt.
func TestPodmanEnterHealsJailBeforeStart(t *testing.T) {
	logFile := installLoggingFakePodman(t)
	t.Setenv("FAKE_INSPECT_STDOUT", jailInspectJSON([]string{missingDevice}, "exited"))
	t.Setenv("FAKE_DIFF_STDOUT", "A /etc/changed")
	t.Setenv("USER", "testuser")
	t.Setenv("HOME", "/home/testuser")
	t.Setenv("SHELL", "/bin/sh")

	output := &bytes.Buffer{}
	err := NewPodman(false, "sudo", false, false).Enter(
		t.Context(),
		containermanager.EnterOptions{
			ContainerName: "jail",
			NoTTY:         true,
			NoWorkDir:     true,
		},
		ui.NewDevNullProgress(),
		ui.NewPrinter(output, false),
	)

	// The fake engine never reports the container as running, so the start check
	// fails; what matters here is that the heal ran first.
	require.Error(t, err)

	assert.Contains(t, output.String(), missingDevice)

	calls := fakeEngineCalls(t, logFile)
	require.NotEmpty(t, calls)

	assert.Contains(t, calls[0], "container diff jail")
	assert.Contains(t, calls[1], "container commit jail-id ")
	assert.Contains(t, calls[2], "rm --force --volumes jail")
	assert.True(t, strings.HasPrefix(calls[3], "create "), calls[3])
	assert.NotContains(t, calls[3], "--device "+missingDevice)
	assert.Contains(t, calls[3], "--label distrobox.jail.devices="+missingDevice)

	// Only after the heal is the container started.
	startIndex := -1
	for index, call := range calls {
		if strings.HasPrefix(call, "start ") {
			startIndex = index
			break
		}
	}
	require.NotEqual(t, -1, startIndex, strings.Join(calls, "\n"))
	assert.Greater(t, startIndex, 3)
}

// TestHealJailDevicesStaysQuietAfterADrop is the anti-churn invariant: once a
// gone device was dropped from the spec, every later cold enter must leave the
// jail alone, even though the request still lists the device.
func TestHealJailDevicesStaysQuietAfterADrop(t *testing.T) {
	logFile := installLoggingFakePodman(t)

	config := jailInspectResult([]string{presentDevice, missingDevice})
	// What the previous heal left behind: only the available device in the
	// spec, the full request still in the label.
	config.Devices = []string{presentDevice}
	config.CreateCommand = jailCreateCommand(presentDevice)

	output := &bytes.Buffer{}
	podman, printer := healCommand(t, output)

	healed, err := podman.healJailDevices(t.Context(), "jail", config, printer, false)
	require.NoError(t, err)
	assert.False(t, healed)
	assert.Empty(t, fakeEngineCalls(t, logFile))
	assert.Empty(t, output.String())
}
