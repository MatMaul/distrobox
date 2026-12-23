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

package commands_test

import (
	"bufio"
	"bytes"
	"context"
	"io"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/89luca89/distrobox/pkg/commands"
	"github.com/89luca89/distrobox/pkg/config"
	"github.com/89luca89/distrobox/pkg/containermanager"
	"github.com/89luca89/distrobox/pkg/internal/testutil"
	"github.com/89luca89/distrobox/pkg/ui"
)

func newTestCreateCommand(mock *testutil.MockContainerManager) *commands.CreateCommand {
	return newTestCreateCommandWithConfig(mock, &config.Values{})
}

func newTestCreateCommandWithConfig(mock *testutil.MockContainerManager, cfg *config.Values) *commands.CreateCommand {
	progress := ui.NewDevNullProgress()
	prompter := ui.NewPrompter(*bufio.NewReader(strings.NewReader("")), io.Discard)
	printer := ui.NewPrinter(io.Discard, false)
	return commands.NewCreateCommand(cfg, mock, progress, prompter, printer)
}

func TestCreateCommand_Execute_DefaultNameOnDefaultImage(t *testing.T) {
	mock := &testutil.MockContainerManager{}
	cfg := &config.Values{
		DefaultContainerImage: "registry.fedoraproject.org/fedora-toolbox:latest",
		DefaultContainerName:  "my-distrobox",
	}
	cmd := newTestCreateCommandWithConfig(mock, cfg)

	// No name given and the (flag-default) image is the default image: the name
	// must fall back to DefaultContainerName, not basename(image).
	_, err := cmd.Execute(context.Background(), commands.CreateOptions{
		ContainerImage: cfg.DefaultContainerImage,
		DryRun:         true,
	})
	require.NoError(t, err)

	require.Len(t, mock.Spy.Create, 1)
	opts := mock.Spy.Create[0][0].(containermanager.CreateOptions)
	assert.Equal(t, "my-distrobox", opts.ContainerName)
}

func TestCreateCommand_Execute_AdditionalFlagsAreWordSplit(t *testing.T) {
	mock := &testutil.MockContainerManager{}
	cmd := newTestCreateCommand(mock)

	_, err := cmd.Execute(context.Background(), commands.CreateOptions{
		ContainerImage:  "alpine:latest",
		ContainerName:   "test",
		AdditionalFlags: []string{"--label=name=test --label=stack=alpine"},
		DryRun:          true,
	})
	require.NoError(t, err)

	require.Len(t, mock.Spy.Create, 1)
	opts := mock.Spy.Create[0][0].(containermanager.CreateOptions)
	assert.Equal(t, []string{"--label=name=test", "--label=stack=alpine"}, opts.AdditionalFlags)
}

func TestCreateCommand_Execute_JailWarnsOnSensitiveVolume(t *testing.T) {
	rootless := true
	mock := &testutil.MockContainerManager{IsRootlessResult: &rootless}
	var out bytes.Buffer
	progress := ui.NewDevNullProgress()
	prompter := ui.NewPrompter(*bufio.NewReader(strings.NewReader("")), io.Discard)
	cmd := commands.NewCreateCommand(&config.Values{}, mock, progress, prompter, ui.NewPrinter(&out, false))

	_, err := cmd.Execute(context.Background(), commands.CreateOptions{
		ContainerImage:    "alpine:latest",
		ContainerName:     "jail",
		Jail:              true,
		AdditionalVolumes: []string{"/proc:/proc:ro"},
		DryRun:            true,
		NonInteractive:    true,
	})
	require.NoError(t, err)

	assert.Contains(t, out.String(), "/proc")
	assert.Contains(t, out.String(), "full trust boundary")
}

func TestCreateCommand_Execute_JailRejectsRootfulManager(t *testing.T) {
	rootless := false
	mock := &testutil.MockContainerManager{IsRootlessResult: &rootless}
	cmd := newTestCreateCommand(mock)

	_, err := cmd.Execute(context.Background(), commands.CreateOptions{
		ContainerImage: "alpine:latest",
		ContainerName:  "jail",
		Jail:           true,
		NonInteractive: true,
	})

	require.ErrorIs(t, err, commands.ErrJailRequiresRootless)
	assert.Empty(t, mock.Spy.Create, "no container must be created on a rootful manager")
}

func TestCreateCommand_Execute_JailRejectsRootfulOption(t *testing.T) {
	rootless := true
	mock := &testutil.MockContainerManager{IsRootlessResult: &rootless}
	cmd := newTestCreateCommand(mock)

	_, err := cmd.Execute(context.Background(), commands.CreateOptions{
		ContainerImage: "alpine:latest",
		ContainerName:  "jail",
		Jail:           true,
		Rootful:        true,
		NonInteractive: true,
	})

	require.ErrorIs(t, err, commands.ErrJailRequiresRootless)
	assert.Empty(t, mock.Spy.Create)
}

func TestCreateCommand_Execute_JailAcceptsRootlessManager(t *testing.T) {
	rootless := true
	mock := &testutil.MockContainerManager{IsRootlessResult: &rootless}
	cmd := newTestCreateCommand(mock)

	_, err := cmd.Execute(context.Background(), commands.CreateOptions{
		ContainerImage: "alpine:latest",
		ContainerName:  "jail",
		Jail:           true,
		NonInteractive: true,
	})

	require.NoError(t, err)
	assert.Len(t, mock.Spy.IsRootless, 1)
	assert.Len(t, mock.Spy.Create, 1)
}

func TestCreateCommand_Execute_JailRejectsDevicesWithoutDeviceSharing(t *testing.T) {
	rootless := true
	noDeviceSharing := false
	mock := &testutil.MockContainerManager{
		IsRootlessResult:            &rootless,
		SupportsDeviceSharingResult: &noDeviceSharing,
	}
	cmd := newTestCreateCommand(mock)

	_, err := cmd.Execute(context.Background(), commands.CreateOptions{
		ContainerImage: "alpine:latest",
		ContainerName:  "jail",
		Jail:           true,
		Devices:        []string{"/dev/kvm"},
		NonInteractive: true,
	})

	require.ErrorIs(t, err, commands.ErrJailDevicesUnsupported)
	assert.Empty(t, mock.Spy.Create, "a manager without device sharing must not create the jail")
}

func TestCreateCommand_Execute_JailAcceptsDevicesWithDeviceSharing(t *testing.T) {
	rootless := true
	deviceSharing := true
	mock := &testutil.MockContainerManager{
		IsRootlessResult:            &rootless,
		SupportsDeviceSharingResult: &deviceSharing,
	}
	cmd := newTestCreateCommand(mock)

	_, err := cmd.Execute(context.Background(), commands.CreateOptions{
		ContainerImage: "alpine:latest",
		ContainerName:  "jail",
		Jail:           true,
		Devices:        []string{"/dev/kvm"},
		NonInteractive: true,
	})

	require.NoError(t, err)
	require.Len(t, mock.Spy.Create, 1)
	opts := mock.Spy.Create[0][0].(containermanager.CreateOptions)
	assert.Equal(t, []string{"/dev/kvm"}, opts.Devices)
}

func TestCreateCommand_Execute_PublishIsForwarded(t *testing.T) {
	rootless := true
	mock := &testutil.MockContainerManager{IsRootlessResult: &rootless}
	cmd := newTestCreateCommand(mock)

	ports := []string{"8080:80", "127.0.0.1:9090:90/udp"}
	_, err := cmd.Execute(context.Background(), commands.CreateOptions{
		ContainerImage: "alpine:latest",
		ContainerName:  "jail",
		Jail:           true,
		Publish:        ports,
		NonInteractive: true,
	})

	require.NoError(t, err)
	require.Len(t, mock.Spy.Create, 1)
	opts := mock.Spy.Create[0][0].(containermanager.CreateOptions)
	// Values are not parsed or normalized: they go to the manager verbatim.
	assert.Equal(t, ports, opts.Publish)
}

func TestCreateCommand_Execute_DevicesRequireJail(t *testing.T) {
	mock := &testutil.MockContainerManager{}
	cmd := newTestCreateCommand(mock)

	_, err := cmd.Execute(context.Background(), commands.CreateOptions{
		ContainerImage: "alpine:latest",
		ContainerName:  "box",
		Devices:        []string{"/dev/kvm"},
		NonInteractive: true,
	})

	require.Error(t, err)
	assert.Contains(t, err.Error(), "only supported for jail containers")
	assert.Empty(t, mock.Spy.Create, "no container must be created when devices are set without jail")
}

func TestCreateCommand_Execute_BareVolumeNormalizedToBind(t *testing.T) {
	dir := t.TempDir()
	mock := &testutil.MockContainerManager{}
	cmd := newTestCreateCommand(mock)

	_, err := cmd.Execute(context.Background(), commands.CreateOptions{
		ContainerImage:    "alpine:latest",
		ContainerName:     "box",
		AdditionalVolumes: []string{dir},
		NonInteractive:    true,
	})

	require.NoError(t, err)
	require.Len(t, mock.Spy.Create, 1)
	opts := mock.Spy.Create[0][0].(containermanager.CreateOptions)
	assert.Equal(t, []string{dir + ":" + dir}, opts.AdditionalVolumes)
}

func TestCreateCommand_Execute_SourceDestVolumeUnchanged(t *testing.T) {
	mock := &testutil.MockContainerManager{}
	cmd := newTestCreateCommand(mock)

	_, err := cmd.Execute(context.Background(), commands.CreateOptions{
		ContainerImage:    "alpine:latest",
		ContainerName:     "box",
		AdditionalVolumes: []string{"myvol:/data"},
		NonInteractive:    true,
	})

	require.NoError(t, err)
	require.Len(t, mock.Spy.Create, 1)
	opts := mock.Spy.Create[0][0].(containermanager.CreateOptions)
	assert.Equal(t, []string{"myvol:/data"}, opts.AdditionalVolumes)
}

func TestCreateCommand_Execute_JailRejectsIsolationBreakingAdditionalFlags(t *testing.T) {
	cases := []struct {
		name  string
		flags string
		want  string
	}{
		{name: "privileged", flags: "--privileged", want: "--privileged"},
		{name: "volume", flags: "--volume /:/host", want: "--volume"},
		{name: "short volume", flags: "-v /:/host", want: "-v"},
		{name: "mount", flags: "--mount type=bind,source=/,target=/host", want: "--mount"},
		{name: "device", flags: "--device /dev/sda", want: "--device"},
		{name: "gpus", flags: "--gpus all", want: "--gpus"},
		{name: "network", flags: "--network host", want: "--network"},
		{name: "pid", flags: "--pid host", want: "--pid"},
		{name: "ipc", flags: "--ipc host", want: "--ipc"},
		{name: "userns", flags: "--userns=host", want: "--userns"},
		{name: "security-opt", flags: "--security-opt label=disable", want: "--security-opt"},
		{name: "env-host", flags: "--env-host", want: "--env-host"},
		{name: "jail label", flags: "--label distrobox.jail=0", want: "distrobox.jail"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rootless := true
			mock := &testutil.MockContainerManager{IsRootlessResult: &rootless}
			cmd := newTestCreateCommand(mock)

			_, err := cmd.Execute(context.Background(), commands.CreateOptions{
				ContainerImage:  "alpine:latest",
				ContainerName:   "jail",
				Jail:            true,
				AdditionalFlags: []string{tc.flags},
				NonInteractive:  true,
			})
			require.Error(t, err)
			assert.Contains(t, err.Error(), tc.want)
			assert.Empty(t, mock.Spy.Create, "no container must be created with an isolation-breaking flag")
		})
	}
}

func TestCreateCommand_Execute_JailAllowsResourceLimitAdditionalFlags(t *testing.T) {
	rootless := true
	mock := &testutil.MockContainerManager{IsRootlessResult: &rootless}
	cmd := newTestCreateCommand(mock)

	_, err := cmd.Execute(context.Background(), commands.CreateOptions{
		ContainerImage:  "alpine:latest",
		ContainerName:   "jail",
		Jail:            true,
		AdditionalFlags: []string{"--memory 4g --pids-limit 512 --label name=test"},
		NonInteractive:  true,
	})
	require.NoError(t, err)
	require.Len(t, mock.Spy.Create, 1)
	opts := mock.Spy.Create[0][0].(containermanager.CreateOptions)
	assert.Equal(t, []string{"--memory", "4g", "--pids-limit", "512", "--label", "name=test"}, opts.AdditionalFlags)
}

func TestCreateCommand_Execute_AdditionalFlagsAcrossMultipleEntries(t *testing.T) {
	mock := &testutil.MockContainerManager{}
	cmd := newTestCreateCommand(mock)

	_, err := cmd.Execute(context.Background(), commands.CreateOptions{
		ContainerImage:  "alpine:latest",
		ContainerName:   "test",
		AdditionalFlags: []string{"--a --b", "--c=1", "--d --e"},
		DryRun:          true,
	})
	require.NoError(t, err)

	require.Len(t, mock.Spy.Create, 1)
	opts := mock.Spy.Create[0][0].(containermanager.CreateOptions)
	assert.Equal(t, []string{"--a", "--b", "--c=1", "--d", "--e"}, opts.AdditionalFlags)
}
