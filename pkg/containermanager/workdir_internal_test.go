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

package containermanager

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestJailWorkDirMapsBindMount(t *testing.T) {
	mounts := []MountInfo{
		{Source: "/projects/app", Destination: "/work"},
		{Source: "/projects", Destination: "/projects"},
	}

	assert.Equal(t, "/work/sub", jailWorkDir("/projects/app/sub", "/home/user", false, mounts))
	// The longest source wins for nested mounts.
	assert.Equal(t, "/work", jailWorkDir("/projects/app", "/home/user", false, mounts))
	assert.Equal(t, "/projects/other", jailWorkDir("/projects/other", "/home/user", false, mounts))
}

func TestJailWorkDirUsesContainerHomeWhenUnmounted(t *testing.T) {
	assert.Equal(t, "/home/user",
		jailWorkDir("/etc", "/home/user", false, nil))
}

func TestJailWorkDirFallsBackWithoutHomeMount(t *testing.T) {
	// The container home path and the host home path are often the same string,
	// but a private jail home is not mounted. Entering from the host home must
	// not keep that host path.
	assert.Equal(t, "/home/user",
		jailWorkDir("/home/user/project", "/home/user", false, nil))
}

func TestJailWorkDirKeepsContainerHomeWhenMounted(t *testing.T) {
	mounts := []MountInfo{{Source: "/home/user", Destination: "/home/user"}}
	assert.Equal(t, "/home/user/project",
		jailWorkDir("/home/user/project", "/home/user", false, mounts))
}

func TestJailWorkDirNoWorkDir(t *testing.T) {
	assert.Equal(t, "/home/user",
		jailWorkDir("/home/user/project", "/home/user", true, nil))
}

func TestMapWorkDirToJail(t *testing.T) {
	mounts := []MountInfo{
		{Source: "/projects/app", Destination: "/work"},
		{Source: "/projects", Destination: "/projects"},
	}

	mapped, ok := MapWorkDirToJail("/projects/app/sub", mounts)
	assert.True(t, ok)
	assert.Equal(t, "/work/sub", mapped)

	mapped, ok = MapWorkDirToJail("/projects/app", mounts)
	assert.True(t, ok)
	assert.Equal(t, "/work", mapped)

	_, ok = MapWorkDirToJail("/etc", mounts)
	assert.False(t, ok)

	_, ok = MapWorkDirToJail("", mounts)
	assert.False(t, ok)

	// Root mounts are never treated as covering a directory.
	_, ok = MapWorkDirToJail("/etc", []MountInfo{{Source: "/", Destination: "/work"}})
	assert.False(t, ok)
}
