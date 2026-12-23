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
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type execCapture struct {
	path string
	argv []string
	env  []string
}

// stubExecve intercepts the process replacement so tests can assert on the
// engine command without replacing the test binary.
func stubExecve(t *testing.T) *execCapture {
	t.Helper()

	original := execve
	t.Cleanup(func() { execve = original })

	capture := &execCapture{}
	execve = func(path string, argv, env []string) error {
		capture.path = path
		capture.argv = append([]string(nil), argv...)
		capture.env = append([]string(nil), env...)
		return nil
	}

	return capture
}

func TestReplaceWithEngineUsesResolvedPath(t *testing.T) {
	dir := t.TempDir()
	enginePath := filepath.Join(dir, "fake-engine")
	require.NoError(t, os.WriteFile(enginePath, []byte("#!/bin/sh\n"), 0o755))
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))

	capture := stubExecve(t)
	require.NoError(t, replaceWithEngine(false, "sudo", "fake-engine", []string{"exec", "box", "agent"}))

	assert.Equal(t, enginePath, capture.path)
	assert.Equal(t, []string{"fake-engine", "exec", "box", "agent"}, capture.argv)
	assert.NotEmpty(t, capture.env)
}

func TestReplaceWithEngineUsesSudoWhenRoot(t *testing.T) {
	dir := t.TempDir()
	sudoPath := filepath.Join(dir, "sudo")
	require.NoError(t, os.WriteFile(sudoPath, []byte("#!/bin/sh\n"), 0o755))
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))

	capture := stubExecve(t)
	require.NoError(t, replaceWithEngine(true, "sudo", "podman", []string{"exec", "box"}))

	assert.Equal(t, sudoPath, capture.path)
	assert.Equal(t, []string{"sudo", "podman", "exec", "box"}, capture.argv)
}

func TestReplaceWithEngineLookupError(t *testing.T) {
	err := replaceWithEngine(false, "sudo", "this-engine-does-not-exist", nil)
	require.Error(t, err)
	assert.ErrorContains(t, err, "failed to locate container manager")
}

func TestReplaceWithEngineExecError(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "fake-engine"), []byte("#!/bin/sh\n"), 0o755))
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))

	original := execve
	t.Cleanup(func() { execve = original })
	execve = func(string, []string, []string) error { return errors.New("boom") }

	err := replaceWithEngine(false, "sudo", "fake-engine", []string{"exec"})
	require.Error(t, err)
	assert.ErrorContains(t, err, "failed to execute container manager")
	assert.ErrorContains(t, err, "boom")
}
