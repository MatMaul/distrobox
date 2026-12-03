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
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/89luca89/distrobox/pkg/containermanager"
)

func TestCanRemoveContainerHome(t *testing.T) {
	assert.True(t, canRemoveContainerHome(&containermanager.InspectResult{
		ContainerHome: "/home/user",
	}))

	// Private jail home: no mount at the home destination.
	assert.False(t, canRemoveContainerHome(&containermanager.InspectResult{
		Jail:          true,
		ContainerHome: "/home/user",
	}))

	// Jail with an explicit --home: the home is a mount destination.
	assert.True(t, canRemoveContainerHome(&containermanager.InspectResult{
		Jail:          true,
		ContainerHome: "/home/user/jail-home",
		Mounts: []containermanager.MountInfo{
			{Source: "/home/user/jail-home", Destination: "/home/user/jail-home"},
		},
	}))

	// A mount elsewhere must not authorize deleting the private home.
	assert.False(t, canRemoveContainerHome(&containermanager.InspectResult{
		Jail:          true,
		ContainerHome: "/home/user",
		Mounts: []containermanager.MountInfo{
			{Source: "/home/user/project", Destination: "/work"},
		},
	}))
}
