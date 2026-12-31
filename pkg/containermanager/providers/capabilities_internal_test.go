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
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// installFakeProviderCommand puts an executable named command in PATH that
// checks the info --format invocation and returns configurable output and exit
// status from environment variables.
func installFakeProviderCommand(t *testing.T, command, format string) {
	t.Helper()

	dir := t.TempDir()
	script := fmt.Sprintf(`#!/bin/sh
if [ "$1" != "info" ] || [ "$2" != "--format" ] || [ "$3" != "%s" ]; then
  printf 'unexpected args: %%s\n' "$*" >&2
  exit 64
fi
if [ -n "${FAKE_PROVIDER_STDOUT:-}" ]; then
  printf '%%s' "$FAKE_PROVIDER_STDOUT"
fi
if [ -n "${FAKE_PROVIDER_STDERR:-}" ]; then
  printf '%%s' "$FAKE_PROVIDER_STDERR" >&2
fi
exit "${FAKE_PROVIDER_EXIT:-0}"
`, format)

	path := filepath.Join(dir, command)
	require.NoError(t, os.WriteFile(path, []byte(script), 0o755))
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
}

func TestDocker_IsRootless(t *testing.T) {
	installFakeProviderCommand(t, "docker", "{{json .SecurityOptions}}")

	tests := []struct {
		name         string
		stdout       string
		stderr       string
		exitCode     int
		wantRootless bool
		wantErr      string
	}{
		{
			name:         "rootless security option",
			stdout:       `["name=seccomp,profile=builtin","name=rootless","name=cgroupns"]`,
			wantRootless: true,
		},
		{
			name:         "userns security option",
			stdout:       `["name=seccomp","name=userns"]`,
			wantRootless: true,
		},
		{
			name:         "rootful security options",
			stdout:       `["name=seccomp,profile=builtin","name=cgroupns"]`,
			wantRootless: false,
		},
		{
			name:         "empty security options",
			stdout:       `[]`,
			wantRootless: false,
		},
		{
			name:    "invalid json",
			stdout:  `name=rootless`,
			wantErr: "failed to parse docker security options",
		},
		{
			name:     "command failure",
			stderr:   "daemon unavailable",
			exitCode: 1,
			wantErr:  "failed to query docker security options",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("FAKE_PROVIDER_STDOUT", tt.stdout)
			t.Setenv("FAKE_PROVIDER_STDERR", tt.stderr)
			t.Setenv("FAKE_PROVIDER_EXIT", fmt.Sprintf("%d", tt.exitCode))

			got, err := NewDocker(false, "sudo", false).IsRootless(t.Context())
			if tt.wantErr != "" {
				require.Error(t, err)
				assert.Contains(t, err.Error(), tt.wantErr)
				assert.False(t, got)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tt.wantRootless, got)
		})
	}
}

func TestPodman_IsRootless(t *testing.T) {
	installFakeProviderCommand(t, "podman", "{{.Host.Security.Rootless}}")

	tests := []struct {
		name         string
		stdout       string
		stderr       string
		exitCode     int
		wantRootless bool
		wantErr      string
	}{
		{
			name:         "rootless",
			stdout:       "true\n",
			wantRootless: true,
		},
		{
			name:         "rootless without newline",
			stdout:       "true",
			wantRootless: true,
		},
		{
			name:         "surrounding whitespace",
			stdout:       "  true \n",
			wantRootless: true,
		},
		{
			name:         "rootful",
			stdout:       "false\n",
			wantRootless: false,
		},
		{
			name:         "unexpected value",
			stdout:       "yes\n",
			wantRootless: false,
		},
		{
			name:    "empty output",
			stdout:  "",
			wantErr: "",
		},
		{
			name:     "command failure",
			stderr:   "podman unavailable",
			exitCode: 1,
			wantErr:  "failed to query podman rootless mode",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("FAKE_PROVIDER_STDOUT", tt.stdout)
			t.Setenv("FAKE_PROVIDER_STDERR", tt.stderr)
			t.Setenv("FAKE_PROVIDER_EXIT", fmt.Sprintf("%d", tt.exitCode))

			got, err := NewPodman(false, "sudo", false, false).IsRootless(t.Context())
			if tt.wantErr != "" {
				require.Error(t, err)
				assert.Contains(t, err.Error(), tt.wantErr)
				assert.False(t, got)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tt.wantRootless, got)
		})
	}
}

func TestPodmanLauncher_IsRootless(t *testing.T) {
	installFakeProviderCommand(t, "podman-launcher", "{{.Host.Security.Rootless}}")
	t.Setenv("FAKE_PROVIDER_STDOUT", "true\n")

	got, err := NewPodmanLauncher(false, "sudo", false, false).IsRootless(t.Context())
	require.NoError(t, err)
	assert.True(t, got)
}

func TestSupportsDeviceSharing(t *testing.T) {
	tests := []struct {
		name string
		cm   interface{ SupportsDeviceSharing() bool }
	}{
		{
			name: "docker rootless",
			cm:   NewDocker(false, "sudo", false),
		},
		{
			name: "docker rootful",
			cm:   NewDocker(true, "sudo", false),
		},
		{
			name: "podman",
			cm:   NewPodman(false, "sudo", false, false),
		},
		{
			name: "podman-launcher",
			cm:   NewPodmanLauncher(false, "sudo", false, false),
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.True(t, tt.cm.SupportsDeviceSharing())
		})
	}
}
