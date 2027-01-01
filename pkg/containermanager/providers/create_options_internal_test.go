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
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/89luca89/distrobox/internal/userenv"
)

func TestCustomLabelOptions(t *testing.T) {
	assert.Nil(t, customLabelOptions(nil))
	assert.Nil(t, customLabelOptions(map[string]string{}))

	got := customLabelOptions(map[string]string{
		"manager":                  "other",
		"distrobox.unshare_groups": "1",
		"distrobox.version":        "9",
		"":                         "ignored",
		"distrobox.frontend":       "custom",
		"othernamespace.thelabel":  "1",
		"com.example.z":            "last",
	})
	assert.Equal(t, []string{
		"--label", "com.example.z=last",
		"--label", "distrobox.frontend=custom",
		"--label", "othernamespace.thelabel=1",
	}, got)
}

func testCreateUserEnv() *userenv.UserEnvironment {
	return &userenv.UserEnvironment{
		User:    "user",
		UserID:  "1000",
		GroupID: "1000",
		Home:    "/home/user",
		Shell:   "/bin/sh",
	}
}

func assertExplicitCreateOptions(t *testing.T, cmd []string) {
	t.Helper()

	cmdStr := strings.Join(cmd, " ")
	assert.Contains(t, cmdStr, "--device /dev/kvm")
	assert.Contains(t, cmdStr, "--device /dev/dri/renderD128")
	assert.Contains(t, cmdStr, "--publish 8080:80")
	assert.Contains(t, cmdStr, "--publish 127.0.0.1:8443:443")
	assert.Contains(t, cmdStr, "--label distrobox.frontend=custom")
	assert.Contains(t, cmdStr, "--label othernamespace.thelabel=1")
	assert.NotContains(t, cmdStr, "--label distrobox.version=9")
	assert.NotContains(t, cmdStr, "--label distrobox.unshare_groups=1")
	assert.NotContains(t, cmdStr, "--label manager=other")
	assert.NotContains(t, cmdStr, "--label =ignored")
}

func TestDocker_makeCreateCommandExplicitOptions(t *testing.T) {
	docker := NewDocker(false, "sudo", false)

	cmd := docker.makeCreateCommand(
		"my-container", "my-image",
		[]string{}, "my-hostname", []string{}, []string{},
		"", "",
		false, false, "", "",
		false, false, false, false,
		true, // unshareNetNS: publish flags are only meaningful in a private netns
		false,
		false, // noHostIntegration
		[]string{"/dev/kvm", "/dev/dri/renderD128"},
		[]string{"8080:80", "127.0.0.1:8443:443"},
		map[string]string{
			"manager":                  "other",
			"distrobox.unshare_groups": "1",
			"distrobox.version":        "9",
			"":                         "ignored",
			"distrobox.frontend":       "custom",
			"othernamespace.thelabel":  "1",
		},
		testCreateUserEnv(),
		"/path/to/distrobox-init", "/path/to/distrobox-export", "/path/to/distrobox-hostexec",
	)

	assertExplicitCreateOptions(t, cmd)
}

func TestDocker_makeCreateCommandSkipsPublishWithHostNetwork(t *testing.T) {
	docker := NewDocker(false, "sudo", false)

	cmd := docker.makeCreateCommand(
		"my-container", "my-image",
		[]string{}, "my-hostname", []string{}, []string{},
		"", "",
		false, false, "", "",
		false, false, false, false,
		false, // unshareNetNS
		false,
		false, // noHostIntegration
		nil,
		[]string{"8080:80"},
		nil,
		testCreateUserEnv(),
		"/path/to/distrobox-init", "/path/to/distrobox-export", "/path/to/distrobox-hostexec",
	)

	assert.NotContains(t, strings.Join(cmd, " "), "--publish")
}

func TestPodman_makeCreateCommandExplicitOptions(t *testing.T) {
	podman := NewPodman(false, "sudo", false, false)

	cmd := podman.makeCreateCommand(
		t.Context(),
		"my-container", "my-image",
		[]string{}, "my-hostname", []string{}, []string{},
		"", "",
		false, false, "", "",
		false, false, false, false,
		true, // unshareNetNS: publish flags are only meaningful in a private netns
		false,
		false, // noHostIntegration
		[]string{"/dev/kvm", "/dev/dri/renderD128"},
		[]string{"8080:80", "127.0.0.1:8443:443"},
		map[string]string{
			"manager":                  "other",
			"distrobox.unshare_groups": "1",
			"distrobox.version":        "9",
			"":                         "ignored",
			"distrobox.frontend":       "custom",
			"othernamespace.thelabel":  "1",
		},
		false,
		testCreateUserEnv(),
		"/path/to/distrobox-init", "/path/to/distrobox-export", "/path/to/distrobox-hostexec",
	)

	assertExplicitCreateOptions(t, cmd)
}

func TestPodman_makeCreateCommandSkipsPublishWithHostNetwork(t *testing.T) {
	podman := NewPodman(false, "sudo", false, false)

	cmd := podman.makeCreateCommand(
		t.Context(),
		"my-container", "my-image",
		[]string{}, "my-hostname", []string{}, []string{},
		"", "",
		false, false, "", "",
		false, false, false, false,
		false, // unshareNetNS
		false,
		false, // noHostIntegration
		nil,
		[]string{"8080:80"},
		nil,
		false,
		testCreateUserEnv(),
		"/path/to/distrobox-init", "/path/to/distrobox-export", "/path/to/distrobox-hostexec",
	)

	assert.NotContains(t, strings.Join(cmd, " "), "--publish")
}
