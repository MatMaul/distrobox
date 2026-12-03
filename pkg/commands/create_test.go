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
	return commands.NewCreateCommand(cfg, mock, progress, prompter)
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
