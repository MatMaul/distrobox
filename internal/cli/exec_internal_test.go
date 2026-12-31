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

	"github.com/89luca89/distrobox/pkg/config"
)

func runExec(t *testing.T, spy *spyContainerManager, cfg *config.Values, argv ...string) error {
	t.Helper()

	cmd := newExecCommand(cfg)
	cmd.Before = func(ctx context.Context, _ *cli.Command) (context.Context, error) {
		return context.WithValue(ctx, containerManagerKey, spy), nil
	}

	root := &cli.Command{Commands: []*cli.Command{cmd}}
	full := PrepareArgs(root, append([]string{"distrobox"}, argv...))
	return root.Run(context.Background(), full)
}

func TestExecCommand_ParsesCommandAndFlags(t *testing.T) {
	tests := []struct {
		name          string
		argv          []string
		wantName      string
		wantCmd       []string
		wantTTY       bool
		wantNoStart   bool
		wantDryRun    bool
		wantWorkDir   string
		wantNoWorkDir bool
		wantCleanPath bool
		wantAddFlags  string
	}{
		{
			name:     "positional name with explicit separator",
			argv:     []string{"exec", "box", "--", "echo", "hi"},
			wantName: "box",
			wantCmd:  []string{"echo", "hi"},
		},
		{
			name:     "explicit --name with implicit command",
			argv:     []string{"exec", "--name", "box", "echo", "hi"},
			wantName: "box",
			wantCmd:  []string{"echo", "hi"},
		},
		{
			name:     "positional name with implicit command",
			argv:     []string{"exec", "box", "echo", "hi"},
			wantName: "box",
			wantCmd:  []string{"echo", "hi"},
		},
		{
			name:     "tty opt-in",
			argv:     []string{"exec", "box", "--tty", "--", "bash"},
			wantName: "box",
			wantCmd:  []string{"bash"},
			wantTTY:  true,
		},
		{
			name:        "no-start",
			argv:        []string{"exec", "box", "--no-start", "--", "true"},
			wantName:    "box",
			wantCmd:     []string{"true"},
			wantNoStart: true,
		},
		{
			name:       "dry-run",
			argv:       []string{"exec", "box", "--dry-run", "--", "true"},
			wantName:   "box",
			wantCmd:    []string{"true"},
			wantDryRun: true,
		},
		{
			name:        "workdir override",
			argv:        []string{"exec", "box", "--workdir", "/work", "--", "pwd"},
			wantName:    "box",
			wantCmd:     []string{"pwd"},
			wantWorkDir: "/work",
		},
		{
			name:          "no-workdir",
			argv:          []string{"exec", "box", "--no-workdir", "--", "pwd"},
			wantName:      "box",
			wantCmd:       []string{"pwd"},
			wantNoWorkDir: true,
		},
		{
			name:          "clean-path",
			argv:          []string{"exec", "box", "--clean-path", "--", "printenv", "PATH"},
			wantName:      "box",
			wantCmd:       []string{"printenv", "PATH"},
			wantCleanPath: true,
		},
		{
			name:         "additional-flags",
			argv:         []string{"exec", "box", "--additional-flags", "--env FOO=bar", "--", "printenv", "FOO"},
			wantName:     "box",
			wantCmd:      []string{"printenv", "FOO"},
			wantAddFlags: "--env FOO=bar",
		},
		{
			name:     "command flags are not parsed by distrobox",
			argv:     []string{"exec", "box", "--", "sh", "-c", "echo hi"},
			wantName: "box",
			wantCmd:  []string{"sh", "-c", "echo hi"},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			spy := &spyContainerManager{existsResult: true}
			err := runExec(t, spy, config.DefaultValues(), tc.argv...)
			require.NoError(t, err)
			require.Len(t, spy.execCalls, 1)

			opts := spy.execCalls[0]
			assert.Equal(t, tc.wantName, opts.ContainerName)
			assert.Equal(t, tc.wantCmd, opts.CustomCommand)
			assert.Equal(t, tc.wantTTY, opts.TTY)
			assert.Equal(t, tc.wantNoStart, opts.NoStart)
			assert.Equal(t, tc.wantDryRun, opts.DryRun)
			assert.Equal(t, tc.wantWorkDir, opts.WorkDir)
			assert.Equal(t, tc.wantNoWorkDir, opts.NoWorkDir)
			assert.Equal(t, tc.wantCleanPath, opts.CleanPath)
			assert.Equal(t, tc.wantAddFlags, opts.AdditionalFlags)
		})
	}
}

func TestExecCommand_RequiresCommand(t *testing.T) {
	spy := &spyContainerManager{existsResult: true}
	err := runExec(t, spy, config.DefaultValues(), "exec", "box")

	require.Error(t, err)
	assert.ErrorContains(t, err, "missing command")
	assert.Empty(t, spy.execCalls)
}

func TestExecCommand_MissingContainerDoesNotCreate(t *testing.T) {
	spy := &spyContainerManager{existsResult: false}
	err := runExec(t, spy, config.DefaultValues(), "exec", "ghost", "--", "true")

	require.Error(t, err)
	assert.ErrorContains(t, err, `no distrobox named "ghost" found`)
	assert.Empty(t, spy.execCalls)
}

func TestExecCommand_DryRunSkipsExistenceCheck(t *testing.T) {
	spy := &spyContainerManager{existsResult: false}
	err := runExec(t, spy, config.DefaultValues(), "exec", "ghost", "--dry-run", "--", "true")

	require.NoError(t, err)
	require.Len(t, spy.execCalls, 1)
	assert.True(t, spy.execCalls[0].DryRun)
}

func TestExecCommand_RejectsConflictingWorkDirFlags(t *testing.T) {
	spy := &spyContainerManager{existsResult: true}
	err := runExec(t, spy, config.DefaultValues(), "exec", "box", "--workdir", "/work", "--no-workdir", "--", "pwd")

	require.Error(t, err)
	assert.ErrorContains(t, err, "cannot be used together")
	assert.Empty(t, spy.execCalls)
}

func TestExecCommand_UsesEnvContainerNameDefault(t *testing.T) {
	cfg := config.DefaultValues()
	cfg.ContainerName = "envbox"
	spy := &spyContainerManager{existsResult: true}

	cmd := newExecCommand(cfg)
	cmd.Before = func(ctx context.Context, _ *cli.Command) (context.Context, error) {
		return context.WithValue(ctx, containerManagerKey, spy), nil
	}
	root := &cli.Command{Commands: []*cli.Command{cmd}}
	full := PrepareArgs(root, []string{"distrobox", "exec", "echo", "hi"})
	require.NoError(t, root.Run(context.Background(), full))

	require.Len(t, spy.execCalls, 1)
	assert.Equal(t, "envbox", spy.execCalls[0].ContainerName)
	assert.Equal(t, []string{"echo", "hi"}, spy.execCalls[0].CustomCommand)
}
