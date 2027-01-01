// SPDX-License-Identifier: GPL-3.0-only
//
// This file is part of the distrobox project:
//    https://github.com/89luca89/distrobox
//
// Copyright (C) 2021 distrobox contributors

package providers

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/89luca89/distrobox/internal/userenv"
)

func noHostIntegrationUserEnv() *userenv.UserEnvironment {
	return &userenv.UserEnvironment{
		User:    "user",
		UserID:  "1000",
		GroupID: "1000",
		Home:    "/home/user",
		Shell:   "/bin/sh",
	}
}

func assertNoHostIntegrationCommand(t *testing.T, cmdStr string) {
	t.Helper()

	assert.Contains(t, cmdStr, "--cap-add ALL")
	assert.Contains(t, cmdStr, "--security-opt seccomp=unconfined")
	assert.NotContains(t, cmdStr, "--privileged")
	assert.Contains(t, cmdStr, "--volume /dev/null:/run/.distrobox.no-host-integration:ro")
	assert.NotContains(t, cmdStr, "/tmp:/tmp")
	assert.NotContains(t, cmdStr, "--volume /:/run/host")
	assert.NotContains(t, cmdStr, "--volume /home/user:/home/user")
	assert.NotContains(t, cmdStr, "--volume /run/user/1000:/run/user/1000")
	assert.NotContains(t, cmdStr, "--volume /run/secrets")
	assert.Contains(t, cmdStr, "--volume /work:/work")
}

func TestPodman_makeCreateCommandNoHostIntegration(t *testing.T) {
	podman := NewPodman(false, "sudo", false, false)

	cmd := podman.makeCreateCommand(
		t.Context(),
		"jail", "alpine",
		[]string{"--memory", "1g"},
		"jail.host", []string{}, []string{"/work:/work"},
		"", "",
		false, false, "", "",
		false,
		true, false, true, true, true,
		true,
		nil, nil, nil,
		false,
		noHostIntegrationUserEnv(),
		"/path/to/distrobox-init", "/path/to/distrobox-export", "/path/to/distrobox-hostexec",
	)

	assertNoHostIntegrationCommand(t, strings.Join(cmd, " "))
}

func TestDocker_makeCreateCommandNoHostIntegration(t *testing.T) {
	docker := NewDocker(false, "sudo", false)

	cmd := docker.makeCreateCommand(
		"jail", "alpine",
		[]string{"--memory", "1g"},
		"jail.host", []string{}, []string{"/work:/work"},
		"", "",
		false, false, "", "",
		false,
		true, false, true, true, true,
		true,
		nil, nil, nil,
		noHostIntegrationUserEnv(),
		"/path/to/distrobox-init", "/path/to/distrobox-export", "/path/to/distrobox-hostexec",
	)

	assertNoHostIntegrationCommand(t, strings.Join(cmd, " "))
}

func TestPodman_makeCreateCommandNoHostIntegrationCustomHome(t *testing.T) {
	podman := NewPodman(false, "sudo", false, false)

	cmd := podman.makeCreateCommand(
		t.Context(),
		"jail", "alpine",
		[]string{}, "jail.host", []string{}, []string{},
		"/home/user/custom", "",
		false, false, "", "",
		false,
		true, false, false, false, false,
		true,
		nil, nil, nil,
		false,
		noHostIntegrationUserEnv(),
		"/path/to/distrobox-init", "/path/to/distrobox-export", "/path/to/distrobox-hostexec",
	)
	cmdStr := strings.Join(cmd, " ")

	assert.Contains(t, cmdStr, "--env HOME=/home/user/custom")
	assert.Contains(t, cmdStr, "--volume /home/user/custom:/home/user/custom:rslave")
	assert.NotContains(t, cmdStr, "--volume /home/user:/home/user")
}

func TestDocker_makeCreateCommandNoHostIntegrationCustomHome(t *testing.T) {
	docker := NewDocker(false, "sudo", false)

	cmd := docker.makeCreateCommand(
		"jail", "alpine",
		[]string{}, "jail.host", []string{}, []string{},
		"/home/user/custom", "",
		false, false, "", "",
		false,
		true, false, false, false, false,
		true,
		nil, nil, nil,
		noHostIntegrationUserEnv(),
		"/path/to/distrobox-init", "/path/to/distrobox-export", "/path/to/distrobox-hostexec",
	)
	cmdStr := strings.Join(cmd, " ")

	assert.Contains(t, cmdStr, "--env HOME=/home/user/custom")
	assert.Contains(t, cmdStr, "--volume /home/user/custom:/home/user/custom:rslave")
	assert.NotContains(t, cmdStr, "--volume /home/user:/home/user")
}
