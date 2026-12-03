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

package cli

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/urfave/cli/v3"

	"github.com/89luca89/distrobox/pkg/commands"
	"github.com/89luca89/distrobox/pkg/config"
)

// runJailOptions parses create-jail arguments and returns the resulting command
// options without touching a container manager.
func runJailOptions(t *testing.T, args ...string) commands.CreateOptions {
	t.Helper()

	cfg := &config.Values{}
	cmd := newCreateJailCommand(cfg)

	var got commands.CreateOptions
	cmd.Action = func(_ context.Context, c *cli.Command) error {
		got = buildCreateOptions(c, cfg, true)
		return nil
	}

	require.NoError(t, cmd.Run(t.Context(), append([]string{"create-jail"}, args...)))

	return got
}

func TestBuildCreateOptionsJailDefaults(t *testing.T) {
	opts := runJailOptions(t, "--image", "alpine", "--name", "jail")

	assert.True(t, opts.Jail)
	assert.True(t, opts.UnshareDevsys)
	assert.True(t, opts.UnshareIpc)
	assert.True(t, opts.UnshareProcess)
	assert.False(t, opts.UnshareNetNs)
	assert.Empty(t, opts.ContainerUserCustomHome)
}

func TestBuildCreateOptionsJailShareNamespaces(t *testing.T) {
	opts := runJailOptions(t,
		"--image", "alpine", "--name", "jail",
		"--share-host-dev-sys", "--share-host-ipc", "--share-host-pid",
	)

	assert.False(t, opts.UnshareDevsys)
	assert.False(t, opts.UnshareIpc)
	assert.False(t, opts.UnshareProcess)
}

func TestBuildCreateOptionsJailInitKeepsPIDIsolated(t *testing.T) {
	opts := runJailOptions(t,
		"--image", "alpine", "--name", "jail",
		"--init", "--share-host-pid",
	)

	assert.True(t, opts.UnshareProcess)
}

func TestBuildCreateOptionsJailExplicitHome(t *testing.T) {
	opts := runJailOptions(t,
		"--image", "alpine", "--name", "jail",
		"--home", "/tmp/jail-home",
	)

	// The command layer expands the path before using it.
	assert.Equal(t, "/tmp/jail-home", opts.ContainerUserCustomHome)
}

func TestBuildCreateOptionsJailIgnoresConfiguredHome(t *testing.T) {
	cfg := &config.Values{
		ContainerCustomHome: "/configured/home",
		ContainerHomePrefix: "/configured/prefix",
	}
	cmd := newCreateJailCommand(cfg)

	var got commands.CreateOptions
	cmd.Action = func(_ context.Context, c *cli.Command) error {
		got = buildCreateOptions(c, cfg, true)
		return nil
	}
	require.NoError(t, cmd.Run(t.Context(), []string{"create-jail", "--image", "alpine", "--name", "jail"}))

	assert.Empty(t, got.ContainerUserCustomHome)
	assert.Empty(t, got.ContainerHomePrefix)
}
