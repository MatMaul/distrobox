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

package commands

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/89luca89/distrobox/pkg/ui"
)

func TestNormalizeJailVolumeBarePath(t *testing.T) {
	dir := t.TempDir()

	got, err := normalizeJailVolumes([]string{dir})
	require.NoError(t, err)
	assert.Equal(t, []string{dir + ":" + dir}, got)
}

func TestNormalizeJailVolumeSourceDest(t *testing.T) {
	dir := t.TempDir()

	got, err := normalizeJailVolumes([]string{dir + ":/data:ro"})
	require.NoError(t, err)
	assert.Equal(t, []string{dir + ":/data:ro"}, got)
}

func TestNormalizeJailVolumeRelative(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	require.NoError(t, os.Mkdir(filepath.Join(dir, "project"), 0o755))

	got, err := normalizeJailVolumes([]string{"./project"})
	require.NoError(t, err)
	assert.Equal(t, []string{filepath.Join(dir, "project") + ":" + filepath.Join(dir, "project")}, got)
}

// Without a ':' the value is always a host path, even when it is a bare name
// with no './' prefix.
func TestNormalizeJailVolumeBareNameIsHostPath(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	require.NoError(t, os.Mkdir(filepath.Join(dir, "folder"), 0o755))
	wd, err := os.Getwd()
	require.NoError(t, err)

	got, err := normalizeJailVolumes([]string{"folder"})
	require.NoError(t, err)
	assert.Equal(t, []string{filepath.Join(wd, "folder") + ":" + filepath.Join(wd, "folder")}, got)
}

func TestNormalizeJailVolumeCurrentDir(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	wd, err := os.Getwd()
	require.NoError(t, err)

	got, err := normalizeJailVolumes([]string{"."})
	require.NoError(t, err)
	assert.Equal(t, []string{wd + ":" + wd}, got)
}

func TestNormalizeJailVolumeRelativeSourceDest(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	require.NoError(t, os.Mkdir(filepath.Join(dir, "project"), 0o755))

	got, err := normalizeJailVolumes([]string{"./project:/data:ro"})
	require.NoError(t, err)
	assert.Equal(t, []string{filepath.Join(dir, "project") + ":/data:ro"}, got)
}

// A source without a leading '.' or '/' is a named volume in podman, even if a
// directory with the same name exists in the current directory.
func TestNormalizeJailVolumePlainSourceDestIsNamedVolume(t *testing.T) {
	got, err := normalizeJailVolumes([]string{"project:/data"})
	require.NoError(t, err)
	assert.Equal(t, []string{"project:/data"}, got)
}

// A slash without a leading '.' is almost always a mistyped relative path; it
// would otherwise be forwarded to podman as an invalid named volume.
func TestNormalizeJailVolumeSlashSourceWithoutDotRejected(t *testing.T) {
	_, err := normalizeJailVolumes([]string{"sub/dir:/data"})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "ambiguous jail volume source")
	assert.Contains(t, err.Error(), `"./sub/dir"`)
}

func TestNormalizeJailVolumeMissingSource(t *testing.T) {
	_, err := normalizeJailVolumes([]string{filepath.Join(t.TempDir(), "missing")})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "volume source")
}

func TestNormalizeJailVolumeRejectsHostRoot(t *testing.T) {
	_, err := normalizeJailVolumes([]string{"/"})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "refusing to mount the host root")

	_, err = normalizeJailVolumes([]string{"/:/host"})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "refusing to mount the host root")

	rootLink := filepath.Join(t.TempDir(), "root-link")
	require.NoError(t, os.Symlink("/", rootLink))
	_, err = normalizeJailVolumes([]string{rootLink})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "refusing to mount the host root")
}

func TestNormalizeJailVolumeNamedVolume(t *testing.T) {
	got, err := normalizeJailVolumes([]string{"myvol:/data"})
	require.NoError(t, err)
	assert.Equal(t, []string{"myvol:/data"}, got)
}

func TestWarnJailSensitiveVolumes(t *testing.T) {
	cases := []struct {
		name   string
		volume string
		path   string
	}{
		{name: "proc", volume: "/proc:/proc:ro", path: "/proc"},
		{name: "sys", volume: "/sys", path: "/sys"},
		{name: "dev", volume: "/dev:/dev", path: "/dev"},
		{name: "run subpath", volume: "/run/user/1000:/run/user/1000", path: "/run/user/1000"},
		{name: "etc", volume: "/etc:/etc:ro", path: "/etc"},
		{name: "safe", volume: t.TempDir() + ":/data"},
		{name: "named volume", volume: "proc:/data"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var buf bytes.Buffer
			warnJailSensitiveVolumes(ui.NewPrinter(&buf, false), []string{tc.volume})

			if tc.path == "" {
				assert.Empty(t, buf.String())
				return
			}
			assert.Contains(t, buf.String(), tc.path)
			assert.Contains(t, buf.String(), "full trust boundary")
		})
	}
}

func TestWarnJailSensitiveVolumesFollowsSymlinks(t *testing.T) {
	link := filepath.Join(t.TempDir(), "proclink")
	require.NoError(t, os.Symlink("/proc", link))

	var buf bytes.Buffer
	warnJailSensitiveVolumes(ui.NewPrinter(&buf, false), []string{link + ":/proc"})

	assert.Contains(t, buf.String(), "/proc")
}

func TestNormalizeJailDevices(t *testing.T) {
	got, err := normalizeJailDevices([]string{"dri", "kvm", "/dev/fuse", "nvidia.com/gpu=all"})
	require.NoError(t, err)
	assert.Equal(t, []string{"/dev/dri", "/dev/kvm", "/dev/fuse", "nvidia.com/gpu=all"}, got)
}

// CDI device lists contain commas and must be forwarded as a single value.
func TestNormalizeJailDevicesKeepsCDILists(t *testing.T) {
	got, err := normalizeJailDevices([]string{"nvidia.com/gpu=0,1"})
	require.NoError(t, err)
	assert.Equal(t, []string{"nvidia.com/gpu=0,1"}, got)
}

func TestNormalizeJailDevicesAllRejected(t *testing.T) {
	_, err := normalizeJailDevices([]string{"all"})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "share-host-dev-sys")
}
