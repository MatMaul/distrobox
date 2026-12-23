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
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/urfave/cli/v3"

	"github.com/89luca89/distrobox/pkg/config"
	"github.com/89luca89/distrobox/pkg/containermanager"
)

type acpJailSpy struct {
	spyContainerManager
	inspect    *containermanager.InspectResult
	inspectErr error
	rootless   *bool
}

func (s *acpJailSpy) Exists(_ context.Context, _ string) bool { return s.existsResult }

func (s *acpJailSpy) IsRootless(_ context.Context) (bool, error) {
	if s.rootless != nil {
		return *s.rootless, nil
	}
	return true, nil
}

func (s *acpJailSpy) InspectContainer(_ context.Context, _ string) (*containermanager.InspectResult, error) {
	if s.inspectErr != nil {
		return nil, s.inspectErr
	}
	return s.inspect, nil
}

func runAcpJail(t *testing.T, spy *acpJailSpy, argv ...string) error {
	t.Helper()

	cmd := newAcpJailCommand(config.DefaultValues())
	cmd.Before = func(ctx context.Context, _ *cli.Command) (context.Context, error) {
		return context.WithValue(ctx, containerManagerKey, spy), nil
	}

	root := &cli.Command{
		Name:      "distrobox",
		Commands:  []*cli.Command{cmd},
		Writer:    io.Discard,
		ErrWriter: io.Discard,
	}
	full := PrepareArgs(root, append([]string{"distrobox"}, argv...))

	return root.Run(context.Background(), full)
}

func TestAcpJailUsesNameFlag(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)

	spy := &acpJailSpy{
		spyContainerManager: spyContainerManager{existsResult: true},
		inspect: &containermanager.InspectResult{
			Jail:   true,
			Mounts: []containermanager.MountInfo{{Source: dir, Destination: dir}},
		},
	}

	err := runAcpJail(t, spy, "acp-jail", "--name", "myacpjail", "vibe-acp", "--flag")
	require.NoError(t, err)
	require.Len(t, spy.calls, 1)
	assert.Equal(t, "myacpjail", spy.calls[0].ContainerName)
	assert.Equal(t, []string{"vibe-acp", "--flag"}, spy.calls[0].CustomCommand)
	assert.True(t, spy.calls[0].Stream)
}

func TestAcpJailMatchesCurrentDirectoryName(t *testing.T) {
	parent := t.TempDir()
	dir := filepath.Join(parent, "myacpjail")
	require.NoError(t, os.Mkdir(dir, 0o755))
	t.Chdir(dir)

	spy := &acpJailSpy{
		spyContainerManager: spyContainerManager{existsResult: true},
		inspect: &containermanager.InspectResult{
			Jail: true,
			Mounts: []containermanager.MountInfo{
				{Source: parent, Destination: parent},
			},
		},
	}

	err := runAcpJail(t, spy, "acp-jail", "vibe-acp")
	require.NoError(t, err)
	require.Len(t, spy.calls, 1)
	assert.Equal(t, "myacpjail", spy.calls[0].ContainerName)
	assert.Equal(t, []string{"vibe-acp"}, spy.calls[0].CustomCommand)
	assert.True(t, spy.calls[0].Stream)
}

func TestAcpJailRequiresCommand(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)

	spy := &acpJailSpy{spyContainerManager: spyContainerManager{existsResult: true}}
	err := runAcpJail(t, spy, "acp-jail", "--name", "myacpjail")
	require.Error(t, err)
	assert.ErrorContains(t, err, "missing ACP agent command")
	assert.Empty(t, spy.calls)
}

func TestAcpJailRejectsMissingContainer(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)

	spy := &acpJailSpy{spyContainerManager: spyContainerManager{existsResult: false}}
	err := runAcpJail(t, spy, "acp-jail", "--name", "myacpjail", "vibe-acp")
	require.Error(t, err)
	assert.ErrorContains(t, err, `no container named "myacpjail"`)
	assert.ErrorContains(t, err, "create-jail")
	assert.Empty(t, spy.calls)
}

func TestAcpJailRejectsNonJail(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)

	spy := &acpJailSpy{
		spyContainerManager: spyContainerManager{existsResult: true},
		inspect:             &containermanager.InspectResult{Jail: false},
	}

	err := runAcpJail(t, spy, "acp-jail", "--name", "myacpjail", "vibe-acp")
	require.Error(t, err)
	assert.ErrorContains(t, err, "is not a jail")
	assert.Empty(t, spy.calls)
}

func TestAcpJailRejectsRootfulManager(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)

	rootless := false
	spy := &acpJailSpy{
		spyContainerManager: spyContainerManager{existsResult: true},
		rootless:            &rootless,
		inspect: &containermanager.InspectResult{
			Jail:   true,
			Mounts: []containermanager.MountInfo{{Source: dir, Destination: dir}},
		},
	}

	err := runAcpJail(t, spy, "acp-jail", "--name", "myacpjail", "vibe-acp")
	require.Error(t, err)
	assert.ErrorContains(t, err, "rootless")
	assert.Empty(t, spy.calls)
}

func TestAcpJailRejectsForgedLabelOnRegularContainer(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)

	spy := &acpJailSpy{
		spyContainerManager: spyContainerManager{existsResult: true},
		inspect: &containermanager.InspectResult{
			Jail: true,
			Mounts: []containermanager.MountInfo{
				{Source: dir, Destination: dir},
				{Source: "/", Destination: "/run/host"},
			},
		},
	}

	err := runAcpJail(t, spy, "acp-jail", "--name", "myacpjail", "vibe-acp")
	require.Error(t, err)
	assert.ErrorContains(t, err, "host root")
	assert.Empty(t, spy.calls)
}

func TestAcpJailRejectsHostHomeMount(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	home := t.TempDir()
	t.Setenv("HOME", home)

	spy := &acpJailSpy{
		spyContainerManager: spyContainerManager{existsResult: true},
		inspect: &containermanager.InspectResult{
			Jail: true,
			Mounts: []containermanager.MountInfo{
				{Source: dir, Destination: dir},
				{Source: home, Destination: home},
			},
		},
	}

	err := runAcpJail(t, spy, "acp-jail", "--name", "myacpjail", "vibe-acp")
	require.Error(t, err)
	assert.ErrorContains(t, err, "host home")
	assert.Empty(t, spy.calls)
}

func TestAcpJailRejectsHostNamespace(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)

	spy := &acpJailSpy{
		spyContainerManager: spyContainerManager{existsResult: true},
		inspect: &containermanager.InspectResult{
			Jail:        true,
			NetworkMode: "host",
			Mounts:      []containermanager.MountInfo{{Source: dir, Destination: dir}},
		},
	}

	err := runAcpJail(t, spy, "acp-jail", "--name", "myacpjail", "vibe-acp")
	require.Error(t, err)
	assert.ErrorContains(t, err, "host network namespace")
	assert.Empty(t, spy.calls)
}

func TestAcpJailRequiresCurrentDirectoryAccess(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)

	spy := &acpJailSpy{
		spyContainerManager: spyContainerManager{existsResult: true},
		inspect: &containermanager.InspectResult{
			Jail:   true,
			Mounts: []containermanager.MountInfo{{Source: "/somewhere/else", Destination: "/work"}},
		},
	}

	err := runAcpJail(t, spy, "acp-jail", "--name", "myacpjail", "vibe-acp")
	require.Error(t, err)
	assert.ErrorContains(t, err, "does not have access to the current directory")
	assert.Empty(t, spy.calls)
}

func TestAcpJailRequiresCurrentDirectoryAtSamePath(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)

	spy := &acpJailSpy{
		spyContainerManager: spyContainerManager{existsResult: true},
		inspect: &containermanager.InspectResult{
			Jail:   true,
			Mounts: []containermanager.MountInfo{{Source: dir, Destination: "/work"}},
		},
	}

	err := runAcpJail(t, spy, "acp-jail", "--name", "myacpjail", "vibe-acp")
	require.Error(t, err)
	assert.ErrorContains(t, err, "exposes the current directory at \"/work\" instead of")
	assert.Empty(t, spy.calls)
}
