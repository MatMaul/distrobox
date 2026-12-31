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
	"testing"

	"github.com/89luca89/distrobox/pkg/containermanager"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestDedupeStrings(t *testing.T) {
	assert.Nil(t, dedupeStrings(nil))
	assert.Nil(t, dedupeStrings([]string{"", "   "}))
	assert.Equal(t, []string{"a", "b", "c"}, dedupeStrings([]string{" a ", "b", "a", "", " b", "c"}))
}

func TestPublishFromCreateCommand(t *testing.T) {
	tests := []struct {
		name    string
		command []string
		want    []string
	}{
		{
			name: "all flag forms",
			command: []string{
				"podman", "create",
				"--publish", "8080:80",
				"--publish=8081:81",
				"-p", "127.0.0.1:8082:82",
				"-p=127.0.0.1:8083:83",
				"-p8084:84",
			},
			want: []string{"8080:80", "8081:81", "127.0.0.1:8082:82", "127.0.0.1:8083:83", "8084:84"},
		},
		{
			name: "dedupes trimmed values",
			command: []string{
				"--publish", "8080:80",
				"--publish", " 8080:80 ",
				"-p=8080:80",
			},
			want: []string{"8080:80"},
		},
		{
			name: "stops at separator",
			command: []string{
				"--publish", "8080:80",
				"--",
				"--publish", "9000:90",
				"--publish=9001:91",
				"-p9002:92",
			},
			want: []string{"8080:80"},
		},
		{
			name:    "ignores missing value and no matches",
			command: []string{"podman", "create", "--publish"},
			want:    nil,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, publishFromCreateCommand(tt.command))
		})
	}
}

func TestPublishFromPortBindings(t *testing.T) {
	type binding = struct {
		HostIP   string `json:"HostIp"`
		HostPort string `json:"HostPort"`
	}

	tests := []struct {
		name     string
		bindings map[string][]binding
		want     []string
	}{
		{
			name:     "empty",
			bindings: nil,
			want:     nil,
		},
		{
			name: "reconstructs sorted specs",
			bindings: map[string][]binding{
				"8080/tcp": {{HostIP: "127.0.0.1", HostPort: "8080"}},
				"80/tcp":   {{HostPort: "8080"}, {HostPort: "8081"}},
				"443/tcp":  {{HostIP: "127.0.0.1"}},
				"9000/tcp": {},
				"9001/udp": {{}},
				"7000/tcp": {{HostPort: "7000"}, {HostPort: "7000"}},
			},
			want: []string{
				"127.0.0.1::443/tcp",
				"7000:7000/tcp",
				"8080:80/tcp",
				"8081:80/tcp",
				"127.0.0.1:8080:8080/tcp",
				"9000/tcp",
				"9001/udp",
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, publishFromPortBindings(tt.bindings))
		})
	}
}

func TestDevicesFromCreateCommand(t *testing.T) {
	tests := []struct {
		name    string
		command []string
		want    []string
	}{
		{
			name: "flag forms deduped",
			command: []string{
				"podman", "create",
				"--device", "/dev/kvm",
				"--device=/dev/dri",
				"--device", " /dev/kvm ",
			},
			want: []string{"/dev/kvm", "/dev/dri"},
		},
		{
			name: "stops at separator",
			command: []string{
				"--device", "/dev/kvm",
				"--",
				"--device", "/dev/null",
				"--device=/dev/zero",
			},
			want: []string{"/dev/kvm"},
		},
		{
			name:    "ignores trailing flag",
			command: []string{"podman", "create", "--device"},
			want:    nil,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, devicesFromCreateCommand(tt.command))
		})
	}
}

func TestPodmanInspectContainerDeviceFallback(t *testing.T) {
	installFakePodmanRuntime(t)
	t.Setenv("FAKE_INSPECT_STDOUT", `[{
		"Id": "pod-box",
		"State": {"Status": "running"},
		"Config": {
			"Labels": {"distrobox": "1"},
			"Env": ["HOME=/root", "PATH=/usr/bin"],
			"CreateCommand": [
				"podman", "create", "--device", "/dev/kvm", "--device=/dev/dri",
				"--device", "/dev/kvm", "--publish", "8080:80", "--publish=8081:81",
				"--", "--device", "/dev/null", "--publish", "9000:90"
			]
		},
		"HostConfig": {}
	}]`)

	got, err := NewPodman(false, "sudo", false, false).InspectContainer(t.Context(), "box")
	require.NoError(t, err)
	require.NotNil(t, got)
	assert.Equal(t, []string{"/dev/kvm", "/dev/dri"}, got.Devices)
	assert.Equal(t, []string{"8080:80", "8081:81"}, got.Publish)
	assert.Equal(t, []string{
		"podman", "create", "--device", "/dev/kvm", "--device=/dev/dri",
		"--device", "/dev/kvm", "--publish", "8080:80", "--publish=8081:81",
		"--", "--device", "/dev/null", "--publish", "9000:90",
	}, got.CreateCommand)
}

func TestDockerInspectContainerDeviceAndPublishFallbacks(t *testing.T) {
	installFakeDockerRuntime(t)

	tests := []struct {
		name    string
		inspect string
		want    containermanager.InspectResult
	}{
		{
			name: "host config devices and port bindings",
			inspect: `[{
				"Id": "docker-box",
				"State": {"Status": "running"},
				"Config": {"Labels": {}},
				"HostConfig": {
					"Devices": [
						{"PathOnHost": "/dev/kvm", "PathInContainer": "/dev/kvm"},
						{"PathInContainer": "/dev/dri/renderD128"}
					],
					"PortBindings": {
						"8080/tcp": [{"HostIp": "127.0.0.1", "HostPort": "8080"}],
						"443/tcp": [{"HostPort": "8443"}]
					}
				}
			}]`,
			want: containermanager.InspectResult{
				ContainerID:     "docker-box",
				ContainerStatus: "running",
				Devices:         []string{"/dev/kvm", "/dev/dri/renderD128"},
				Publish:         []string{"8443:443/tcp", "127.0.0.1:8080:8080/tcp"},
				Labels:          map[string]string{},
				Mounts:          []containermanager.MountInfo{},
			},
		},
		{
			name: "create command fallback",
			inspect: `[{
				"Id": "docker-box",
				"State": {"Status": "running"},
				"Config": {
					"Labels": {},
					"CreateCommand": [
						"docker", "create", "--device", "/dev/kvm", "--publish", "8080:80",
						"--", "--device", "/dev/null", "--publish", "9000:90"
					]
				}
			}]`,
			want: containermanager.InspectResult{
				ContainerID:     "docker-box",
				ContainerStatus: "running",
				Devices:         []string{"/dev/kvm"},
				Publish:         []string{"8080:80"},
				Labels:          map[string]string{},
				Mounts:          []containermanager.MountInfo{},
				CreateCommand: []string{
					"docker", "create", "--device", "/dev/kvm", "--publish", "8080:80",
					"--", "--device", "/dev/null", "--publish", "9000:90",
				},
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("FAKE_INSPECT_STDOUT", tt.inspect)
			got, err := NewDocker(false, "sudo", false).InspectContainer(t.Context(), "my-box")
			require.NoError(t, err)
			require.NotNil(t, got)
			assert.Equal(t, tt.want, *got)
		})
	}
}
