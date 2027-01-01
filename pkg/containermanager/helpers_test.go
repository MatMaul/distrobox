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

package containermanager_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/89luca89/distrobox/pkg/containermanager"
)

// TestPathExistsAndIsSymlink covers the symlink edge cases that drive mount
// decisions in makeCreateCommand (e.g. the /dev/shm symlink branch, selinux,
// /var/home). PathExists uses Stat (follows links); IsSymlink uses Lstat.
func TestPathExistsAndIsSymlink(t *testing.T) {
	assert.False(t, containermanager.PathExists("/does/not/exist"))

	dir := t.TempDir()
	assert.True(t, containermanager.PathExists(dir))
	assert.False(t, containermanager.IsSymlink(dir))

	// Broken symlink: Stat fails (false), Lstat sees the link (true).
	broken := filepath.Join(dir, "broken")
	require.NoError(t, os.Symlink("/nope/nope", broken))
	assert.False(t, containermanager.PathExists(broken))
	assert.True(t, containermanager.IsSymlink(broken))

	// Symlink to an existing target: both true.
	good := filepath.Join(dir, "good")
	require.NoError(t, os.Symlink(dir, good))
	assert.True(t, containermanager.PathExists(good))
	assert.True(t, containermanager.IsSymlink(good))
}

// TestFilterEnvVars pins the enter env allow/deny logic: excluded prefixes, the
// XDG_*_DIRS pattern, and values containing shell-special characters are dropped.
func TestFilterEnvVars(t *testing.T) {
	for _, k := range []string{"HOME", "PATH", "SHELL", "HOSTNAME", "XDG_SEAT", "XDG_CONFIG_DIRS", "_UNDERSCORE"} {
		t.Setenv(k, "x")
	}
	t.Setenv("DBX_TEST_KEEP", "keep")
	t.Setenv("DBX_TEST_BAD", "has$dollar") // '$' -> excluded
	t.Setenv("QT_PLUGIN_PATH", "/usr/lib/qt6/plugins")
	t.Setenv("QT_QPA_PLATFORM", "wayland")

	has := func(prefix string) bool {
		for _, e := range containermanager.FilterEnvVars() {
			if strings.HasPrefix(e, prefix) {
				return true
			}
		}
		return false
	}

	assert.True(t, has("DBX_TEST_KEEP="))
	assert.True(t, has("QT_QPA_PLATFORM=wayland"))
	for _, dropped := range []string{
		"HOME=", "PATH=", "SHELL=", "HOSTNAME=", "XDG_SEAT=", "XDG_CONFIG_DIRS=", "_UNDERSCORE=", "DBX_TEST_BAD=",
		"QT_PLUGIN_PATH=",
	} {
		assert.False(t, has(dropped), dropped)
	}
}

// TestMapWorkDir covers mount-based host workdir mapping: prefix matching
// (not substring matching), longest mount wins, symlinks and non-bind mounts.
func TestMapWorkDir(t *testing.T) {
	root := t.TempDir()
	home := filepath.Join(root, "home", "user")
	project := filepath.Join(home, "project")
	other := filepath.Join(root, "other")
	require.NoError(t, os.MkdirAll(project, 0o755))
	require.NoError(t, os.MkdirAll(other, 0o755))

	homeMount := containermanager.MountInfo{Source: home, Destination: "/home/user", Type: "bind"}
	rootMount := containermanager.MountInfo{Source: "/", Destination: "/run/host", Type: "bind"}

	t.Run("covered by home mount", func(t *testing.T) {
		got, ok := containermanager.MapWorkDir(project, []containermanager.MountInfo{homeMount, rootMount})
		require.True(t, ok)
		assert.Equal(t, "/home/user/project", got)
	})

	t.Run("longest mount wins", func(t *testing.T) {
		mounts := []containermanager.MountInfo{
			rootMount,
			{Source: home, Destination: "/mapped-home", Type: "bind"},
		}
		got, ok := containermanager.MapWorkDir(project, mounts)
		require.True(t, ok)
		assert.Equal(t, "/mapped-home/project", got)
	})

	t.Run("root mount maps to /run/host", func(t *testing.T) {
		got, ok := containermanager.MapWorkDir("/srv/data", []containermanager.MountInfo{rootMount})
		require.True(t, ok)
		assert.Equal(t, "/run/host/srv/data", got)
	})

	t.Run("sibling prefix is not covered", func(t *testing.T) {
		_, ok := containermanager.MapWorkDir("/home/user-other/project", []containermanager.MountInfo{
			{Source: "/home/user", Destination: "/home/user", Type: "bind"},
		})
		assert.False(t, ok)
	})

	t.Run("uncovered directory", func(t *testing.T) {
		_, ok := containermanager.MapWorkDir(other, []containermanager.MountInfo{homeMount})
		assert.False(t, ok)
	})

	t.Run("non-bind mount is ignored", func(t *testing.T) {
		_, ok := containermanager.MapWorkDir(project, []containermanager.MountInfo{
			{Source: home, Destination: "/volume", Type: "volume"},
		})
		assert.False(t, ok)
	})

	t.Run("symlinked workdir maps through mount", func(t *testing.T) {
		link := filepath.Join(root, "link")
		require.NoError(t, os.Symlink(project, link))
		got, ok := containermanager.MapWorkDir(link, []containermanager.MountInfo{homeMount})
		require.True(t, ok)
		assert.Equal(t, "/home/user/project", got)
	})

	t.Run("empty workdir", func(t *testing.T) {
		_, ok := containermanager.MapWorkDir("", []containermanager.MountInfo{rootMount})
		assert.False(t, ok)
	})
}

// TestWorkDir covers the noWorkDir branch, mount mapping, and the fallback to
// the container home for uncovered or unknown host directories (for example in
// containers created without host integration).
func TestWorkDir(t *testing.T) {
	mounts := []containermanager.MountInfo{
		{Source: "/home/tester", Destination: "/home/tester", Type: "bind"},
	}

	assert.Equal(t, "/home/tester", containermanager.WorkDir("/home/tester/project", "/home/tester", true, mounts))
	assert.Equal(t, "/", containermanager.WorkDir("/home/tester/project", "", true, mounts))
	assert.Equal(t, "/home/tester", containermanager.WorkDir("", "/home/tester", false, mounts))
	assert.Equal(t, "/home/tester/project", containermanager.WorkDir("/home/tester/project", "/home/tester", false, mounts))
	assert.Equal(t, "/home/tester", containermanager.WorkDir("/home/tester-other/project", "/home/tester", false, mounts))
	assert.Equal(t, "/home/tester", containermanager.WorkDir("/srv/uncovered", "/home/tester", false, mounts))
	assert.Equal(t, "/", containermanager.WorkDir("/srv/uncovered", "", false, mounts))

	hostRootMounts := append(mounts, containermanager.MountInfo{Source: "/", Destination: "/run/host", Type: "bind"})
	assert.Equal(t, "/run/host/srv/uncovered", containermanager.WorkDir("/srv/uncovered", "/home/tester", false, hostRootMounts))
}

// TestBuildXDGPaths covers dedup + append of standard paths onto the env value.
func TestBuildXDGPaths(t *testing.T) {
	t.Setenv("DBX_TEST_XDG", "/a:/b")
	assert.Equal(t, "/a:/b:/c", containermanager.BuildXDGPaths("DBX_TEST_XDG", []string{"/b", "/c"}))

	assert.Equal(t, "/usr/local/share:/usr/share",
		containermanager.BuildXDGPaths("DBX_TEST_XDG_UNSET_UNIQUE_9421", []string{"/usr/local/share", "/usr/share"}))
}
