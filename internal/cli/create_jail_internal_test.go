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
	"bytes"
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/urfave/cli/v3"

	"github.com/89luca89/distrobox/pkg/commands"
	"github.com/89luca89/distrobox/pkg/config"
	"github.com/89luca89/distrobox/pkg/ui"
)

// runJailOptions parses create-jail arguments and returns the resulting command
// options without touching a container manager.
func runJailOptions(t *testing.T, args ...string) commands.CreateOptions {
	t.Helper()

	opts, _, err := runOptions(t, &config.Values{}, true, args...)
	require.NoError(t, err)

	return opts
}

// runOptions parses create or create-jail arguments and returns the resulting
// command options, the warnings printed for them, and the error the option layer
// reports.
func runOptions(
	t *testing.T,
	cfg *config.Values,
	jail bool,
	args ...string,
) (commands.CreateOptions, string, error) {
	t.Helper()

	cmd := newCreateCommand(cfg)
	if jail {
		cmd = newCreateJailCommand(cfg)
	}

	var warnings bytes.Buffer
	var got commands.CreateOptions
	cmd.Action = func(_ context.Context, c *cli.Command) error {
		opts, err := buildCreateOptions(c, cfg, jail, ui.NewPrinter(&warnings, false))
		got = opts
		return err
	}

	err := cmd.Run(t.Context(), append([]string{cmd.Name}, args...))

	return got, warnings.String(), err
}

func TestBuildCreateOptionsJailDefaults(t *testing.T) {
	opts := runJailOptions(t, "--image", "alpine", "--name", "jail")

	assert.True(t, opts.Jail)
	assert.True(t, opts.UnshareDevsys)
	assert.True(t, opts.UnshareIpc)
	assert.True(t, opts.UnshareNetNs)
	assert.True(t, opts.UnshareProcess)
	assert.Empty(t, opts.ContainerUserCustomHome)
	assert.Empty(t, opts.Publish)
}

func TestBuildCreateOptionsJailShareNamespaces(t *testing.T) {
	opts := runJailOptions(t,
		"--image", "alpine", "--name", "jail",
		"--share-host-dev-sys", "--share-host-ipc", "--share-host-netns", "--share-host-pid",
	)

	assert.False(t, opts.UnshareDevsys)
	assert.False(t, opts.UnshareIpc)
	assert.False(t, opts.UnshareNetNs)
	assert.False(t, opts.UnshareProcess)
}

func TestBuildCreateOptionsJailPublish(t *testing.T) {
	opts := runJailOptions(t,
		"--image", "alpine", "--name", "jail",
		"-p", "8080:80", "--publish", "127.0.0.1:9090:90/udp",
	)

	// Values are forwarded untouched, in podman's syntax.
	assert.Equal(t, []string{"8080:80", "127.0.0.1:9090:90/udp"}, opts.Publish)
}

func TestBuildCreateOptionsJailShareHostNetnsIgnoresPublish(t *testing.T) {
	opts := runJailOptions(t,
		"--image", "alpine", "--name", "jail",
		"--share-host-netns", "--publish", "8080:80",
	)

	assert.False(t, opts.UnshareNetNs)
	assert.Empty(t, opts.Publish)
}

func TestNewCreateJailCommandRemovesUnshareNetnsFlag(t *testing.T) {
	cmd := newCreateJailCommand(&config.Values{})

	var unshareNetns, shareHostNetns bool
	for _, flag := range cmd.Flags {
		switch flag.Names()[0] {
		case "unshare-netns":
			unshareNetns = true
		case "share-host-netns":
			shareHostNetns = true
		}
	}

	assert.False(t, unshareNetns, "the jail shares or isolates the network namespace itself")
	assert.True(t, shareHostNetns)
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

	opts, _, err := runOptions(t, cfg, true, "--image", "alpine", "--name", "jail")
	require.NoError(t, err)

	assert.Empty(t, opts.ContainerUserCustomHome)
	assert.Empty(t, opts.ContainerHomePrefix)
}

func TestBuildCreateOptionsJailWorkspaceCurrentDir(t *testing.T) {
	workspace := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(workspace, "sub"), 0o755))
	t.Chdir(workspace)

	// A leading "." resolves to the directory the user stands in.
	opts := runJailOptions(t, "--image", "alpine", ".")

	assert.Equal(t, filepath.Base(workspace), opts.ContainerName)
	assert.Equal(t, []string{workspace}, opts.AdditionalVolumes)
}

func TestBuildCreateOptionsJailWorkspaceRelativeDir(t *testing.T) {
	parent := t.TempDir()
	t.Chdir(parent)
	require.NoError(t, os.Mkdir("myworkspace", 0o755))

	// The "./" prefix is what states "this is a path": the jail takes the
	// directory's name and mounts it at the same absolute path.
	opts := runJailOptions(t, "--image", "alpine", "./myworkspace")

	assert.Equal(t, "myworkspace", opts.ContainerName)
	assert.Equal(t, []string{filepath.Join(parent, "myworkspace")}, opts.AdditionalVolumes)
}

func TestBuildCreateOptionsJailWorkspaceHomePath(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	require.NoError(t, os.Mkdir(filepath.Join(home, "project"), 0o755))

	opts := runJailOptions(t, "--image", "alpine", "~/project")

	assert.Equal(t, "project", opts.ContainerName)
	assert.Equal(t, []string{filepath.Join(home, "project")}, opts.AdditionalVolumes)
}

func TestBuildCreateOptionsJailWorkspaceKeepsExplicitName(t *testing.T) {
	workspace := t.TempDir()
	t.Chdir(workspace)

	opts := runJailOptions(t, "--image", "alpine", "--name", "agent", ".")

	// An explicit name wins over the directory name, the mount is kept.
	assert.Equal(t, "agent", opts.ContainerName)
	assert.Equal(t, []string{workspace}, opts.AdditionalVolumes)
}

func TestBuildCreateOptionsJailWorkspaceKeepsConfiguredName(t *testing.T) {
	workspace := t.TempDir()
	t.Chdir(workspace)

	opts, _, err := runOptions(t, &config.Values{ContainerName: "configured"}, true, "--image", "alpine", ".")
	require.NoError(t, err)

	assert.Equal(t, "configured", opts.ContainerName)
	assert.Equal(t, []string{workspace}, opts.AdditionalVolumes)
}

func TestBuildCreateOptionsJailWorkspaceKeepsOtherVolumes(t *testing.T) {
	workspace := t.TempDir()
	t.Chdir(workspace)

	opts := runJailOptions(t, "--image", "alpine", "--volume", "/etc/hostname:ro", ".")

	assert.Equal(t, []string{"/etc/hostname:ro", workspace}, opts.AdditionalVolumes)
}

func TestBuildCreateOptionsJailBareDirectoryNameStaysName(t *testing.T) {
	parent := t.TempDir()
	t.Chdir(parent)
	require.NoError(t, os.Mkdir("myworkspace", 0o755))

	// Without a path prefix the argument is a container name, even when a
	// directory of that name exists: mounting a directory must be explicit.
	opts, warnings, err := runOptions(t, &config.Values{}, true, "--image", "alpine", "myworkspace")
	require.NoError(t, err)

	assert.Equal(t, "myworkspace", opts.ContainerName)
	assert.Empty(t, opts.AdditionalVolumes)
	// The likely mistake gets a warning that says how to mount the directory.
	assert.Contains(t, warnings, "Warning: 'myworkspace' is a container name, not a workspace")
	assert.Contains(t, warnings, "pass ./myworkspace to mount it")
}

func TestBuildCreateOptionsJailBareNameOfMissingEntryStaysName(t *testing.T) {
	t.Chdir(t.TempDir())

	opts, warnings, err := runOptions(t, &config.Values{}, true, "--image", "alpine", "plainbox")
	require.NoError(t, err)

	assert.Equal(t, "plainbox", opts.ContainerName)
	assert.Empty(t, opts.AdditionalVolumes)
	assert.Empty(t, warnings, "nothing to warn about: no directory has that name")
}

func TestBuildCreateOptionsJailWorkspaceDoesNotWarn(t *testing.T) {
	parent := t.TempDir()
	t.Chdir(parent)
	require.NoError(t, os.Mkdir("myworkspace", 0o755))

	_, warnings, err := runOptions(t, &config.Values{}, true, "--image", "alpine", "./myworkspace")
	require.NoError(t, err)

	assert.Empty(t, warnings)
}

func TestBuildCreateOptionsJailNamedWorkspaceDoesNotWarn(t *testing.T) {
	parent := t.TempDir()
	t.Chdir(parent)
	require.NoError(t, os.Mkdir("myworkspace", 0o755))

	_, warnings, err := runOptions(t, &config.Values{}, true, "--image", "alpine", "--name", "agent", ".")
	require.NoError(t, err)

	assert.Empty(t, warnings)
}

func TestBuildCreateOptionsJailWorkspacePathToFileFails(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "notes.txt"), []byte("x"), 0o600))
	t.Chdir(dir)

	_, _, err := runOptions(t, &config.Values{}, true, "--image", "alpine", "./notes.txt")

	require.ErrorContains(t, err, "is not a directory")
}

func TestBuildCreateOptionsJailWorkspaceMissingPathFails(t *testing.T) {
	t.Chdir(t.TempDir())

	// A path argument that does not exist is a mistake, not a container name.
	_, _, err := runOptions(t, &config.Values{}, true, "--image", "alpine", "./missing")

	require.ErrorContains(t, err, "workspace \"./missing\"")
}

func TestBuildCreateOptionsCreateKeepsDirectoryArgAsName(t *testing.T) {
	workspace := t.TempDir()
	t.Chdir(workspace)
	require.NoError(t, os.Mkdir("myworkspace", 0o755))

	opts, warnings, err := runOptions(t, &config.Values{}, false, "--image", "alpine", "myworkspace")
	require.NoError(t, err)

	// Only create-jail reads a positional path as a workspace, and only
	// create-jail warns about a directory sharing the container name.
	assert.Equal(t, "myworkspace", opts.ContainerName)
	assert.Empty(t, opts.AdditionalVolumes)
	assert.Empty(t, warnings)
}

func TestResolveJailWorkspaceRefusesHostRoot(t *testing.T) {
	_, err := resolveJailWorkspace(string(filepath.Separator))

	require.ErrorContains(t, err, "host root")
}

func TestResolveJailWorkspaceRejectsMissingPath(t *testing.T) {
	_, err := resolveJailWorkspace("./missing")

	require.ErrorContains(t, err, "no such file")
}
