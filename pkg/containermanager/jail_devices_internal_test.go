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

func TestDeviceHostPath(t *testing.T) {
	tests := []struct {
		name string
		spec string
		path string
		ok   bool
	}{
		{name: "bare path", spec: "/dev/kvm", path: "/dev/kvm", ok: true},
		{name: "device directory", spec: "/dev/dri", path: "/dev/dri", ok: true},
		{name: "triplet", spec: "/dev/kvm:/dev/kvm:rwm", path: "/dev/kvm", ok: true},
		{name: "two fields", spec: "/dev/dri:/dev/dri", path: "/dev/dri", ok: true},
		{name: "CDI name", spec: "nvidia.com/gpu=all", ok: false},
		{name: "CDI list", spec: "nvidia.com/gpu=0,1", ok: false},
		{name: "bare name", spec: "mydev", ok: false},
		{name: "empty", spec: "", ok: false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			path, ok := DeviceHostPath(tt.spec)
			assert.Equal(t, tt.ok, ok)
			assert.Equal(t, tt.path, path)
		})
	}
}

func TestSplitJoinJailDevices(t *testing.T) {
	devices := []string{"/dev/kvm", "nvidia.com/gpu=0,1", "/dev/dri"}
	label := JoinJailDevices(devices)

	// The CDI spec keeps its comma, so the round trip has to survive it.
	assert.Equal(t, "/dev/kvm nvidia.com/gpu=0,1 /dev/dri", label)
	assert.Equal(t, devices, SplitJailDevices(label))
	assert.Empty(t, SplitJailDevices(""))
}

func TestSplitJoinJailDevicesWithWhitespace(t *testing.T) {
	devices := []string{"/dev/kvm", "/dev/my device", "nvidia.com/gpu=0,1", "/dev/tab\tpath"}
	label := JoinJailDevices(devices)

	assert.Equal(t, devices, SplitJailDevices(label))
}

func TestSplitJailDevicesLegacyLabel(t *testing.T) {
	assert.Equal(t, []string{"/dev/kvm", "/dev/dri"}, SplitJailDevices("/dev/kvm /dev/dri"))
}

func TestJailEffectiveDevices(t *testing.T) {
	exists := func(path string) bool {
		return path == "/dev/kvm" || path == "/dev/dri"
	}

	tests := []struct {
		name      string
		requested []string
		effective []string
		missing   []string
	}{
		{
			name:      "everything available",
			requested: []string{"/dev/kvm"},
			effective: []string{"/dev/kvm"},
			missing:   []string{},
		},
		{
			name:      "gone device is reported",
			requested: []string{"/dev/kvm", "/dev/snd"},
			effective: []string{"/dev/kvm"},
			missing:   []string{"/dev/snd"},
		},
		{
			name:      "unverifiable spec is kept",
			requested: []string{"nvidia.com/gpu=all"},
			effective: []string{"nvidia.com/gpu=all"},
			missing:   []string{},
		},
		{
			name:      "duplicates are collapsed",
			requested: []string{"/dev/kvm", "/dev/kvm", ""},
			effective: []string{"/dev/kvm"},
			missing:   []string{},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			effective, missing := JailEffectiveDevices(tt.requested, exists)
			assert.Equal(t, tt.effective, effective)
			assert.Equal(t, tt.missing, missing)
		})
	}
}

func TestJailDeviceMismatch(t *testing.T) {
	tests := []struct {
		name       string
		configured []string
		effective  []string
		add        []string
		drop       []string
	}{
		{
			name:       "spec already matches",
			configured: []string{"/dev/kvm"},
			effective:  []string{"/dev/kvm"},
			add:        []string{},
			drop:       []string{},
		},
		{
			name:       "device gone",
			configured: []string{"/dev/kvm", "/dev/dri"},
			effective:  []string{"/dev/kvm"},
			add:        []string{},
			drop:       []string{"/dev/dri"},
		},
		{
			name:       "device back",
			configured: []string{"/dev/kvm"},
			effective:  []string{"/dev/kvm", "/dev/dri"},
			add:        []string{"/dev/dri"},
			drop:       []string{},
		},
		{
			name:       "order does not matter",
			configured: []string{"/dev/dri", "/dev/kvm"},
			effective:  []string{"/dev/kvm", "/dev/dri"},
			add:        []string{},
			drop:       []string{},
		},
		{
			name:       "inspect host path matches full spec",
			configured: []string{"/dev/kvm"},
			effective:  []string{"/dev/kvm:/dev/kvm:rwm"},
			add:        []string{},
			drop:       []string{},
		},
		{
			name:       "inspect host path still detects a dropped device",
			configured: []string{"/dev/kvm", "/dev/dri"},
			effective:  []string{"/dev/kvm:/dev/kvm:rwm"},
			add:        []string{},
			drop:       []string{"/dev/dri"},
		},
		{
			name:       "CDI names compare verbatim",
			configured: []string{"nvidia.com/gpu=all"},
			effective:  []string{"nvidia.com/gpu=0,1"},
			add:        []string{"nvidia.com/gpu=0,1"},
			drop:       []string{"nvidia.com/gpu=all"},
		},
		{
			name:       "both directions at once",
			configured: []string{"/dev/kvm", "/dev/snd"},
			effective:  []string{"/dev/kvm", "/dev/dri"},
			add:        []string{"/dev/dri"},
			drop:       []string{"/dev/snd"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			add, drop := JailDeviceMismatch(tt.configured, tt.effective)
			assert.Equal(t, tt.add, add)
			assert.Equal(t, tt.drop, drop)
		})
	}
}
