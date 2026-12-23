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
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestNormalizeCreateVolumesBarePath(t *testing.T) {
	dir := t.TempDir()

	got, err := normalizeCreateVolumes([]string{dir})
	require.NoError(t, err)
	assert.Equal(t, []string{dir + ":" + dir}, got)
}

func TestNormalizeCreateVolumesBareName(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	require.NoError(t, os.Mkdir(filepath.Join(dir, "folder"), 0o755))
	wd, err := os.Getwd()
	require.NoError(t, err)

	got, err := normalizeCreateVolumes([]string{"folder"})
	require.NoError(t, err)
	assert.Equal(t, []string{filepath.Join(wd, "folder") + ":" + filepath.Join(wd, "folder")}, got)
}

// SOURCE:DEST forms must be left untouched so named volumes keep working.
func TestNormalizeCreateVolumesSourceDestUnchanged(t *testing.T) {
	got, err := normalizeCreateVolumes([]string{"myvol:/data", "/host:/data:ro", "sub/dir:/data"})
	require.NoError(t, err)
	assert.Equal(t, []string{"myvol:/data", "/host:/data:ro", "sub/dir:/data"}, got)
}

func TestNormalizeCreateVolumesRootRejected(t *testing.T) {
	_, err := normalizeCreateVolumes([]string{"/"})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "refusing to mount the host root")
}

func TestIsResolvedHostRoot(t *testing.T) {
	assert.True(t, isResolvedHostRoot("/"))

	link := filepath.Join(t.TempDir(), "root-link")
	require.NoError(t, os.Symlink("/", link))
	assert.True(t, isResolvedHostRoot(link))

	assert.False(t, isResolvedHostRoot(t.TempDir()))
}
