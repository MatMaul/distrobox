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
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// normalizeCreateVolumes applies the bare-path shorthand to regular create: a
// volume without a ':' is treated as a host path and mounted at the same
// absolute path. SOURCE:DEST forms are returned unchanged so named volumes and
// the container manager's own syntax keep working.
func normalizeCreateVolumes(volumes []string) ([]string, error) {
	normalized := make([]string, 0, len(volumes))
	for _, volume := range volumes {
		if strings.TrimSpace(volume) == "" {
			continue
		}

		spec, err := normalizeBareHostVolume(volume)
		if err != nil {
			return nil, err
		}
		normalized = append(normalized, spec)
	}

	return normalized, nil
}

// normalizeBareHostVolume turns a volume with no ':' into a read-write bind
// mount of the same host path. Volumes that already contain a ':' are returned
// unchanged.
func normalizeBareHostVolume(volume string) (string, error) {
	if strings.Contains(volume, ":") {
		return volume, nil
	}

	source, err := ExpandHostPath(volume)
	if err != nil {
		return "", err
	}
	if source == "" {
		return "", fmt.Errorf("invalid empty volume %q", volume)
	}
	if source == "/" {
		return "", errors.New("refusing to mount the host root as a volume; mount the directories you need instead")
	}
	if err := ensureHostPath(source); err != nil {
		return "", err
	}

	return source + ":" + source, nil
}

// ExpandHostPath expands a leading ~ and makes the path absolute, without
// resolving symlinks (so the mount matches what the user typed). The command
// layer uses it for volume sources; create-jail uses it for its workspace
// argument, so both accept the same path forms.
func ExpandHostPath(path string) (string, error) {
	path = strings.TrimSpace(path)
	if path == "" {
		return "", nil
	}

	if path == "~" || strings.HasPrefix(path, "~/") {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", fmt.Errorf("cannot resolve home directory for %q: %w", path, err)
		}
		path = filepath.Join(home, strings.TrimPrefix(path, "~"))
	}

	if !filepath.IsAbs(path) {
		abs, err := filepath.Abs(path)
		if err != nil {
			return "", fmt.Errorf("cannot make %q absolute: %w", path, err)
		}
		path = abs
	}

	return filepath.Clean(path), nil
}

func ensureHostPath(path string) error {
	if _, err := os.Stat(path); err != nil {
		return fmt.Errorf("volume source %q: %w", path, err)
	}
	if isResolvedHostRoot(path) {
		return errors.New("refusing to mount the host root as a volume; mount the directories you need instead")
	}

	return nil
}

// isResolvedHostRoot reports whether path is / after following symlinks.
func isResolvedHostRoot(path string) bool {
	resolved, err := filepath.EvalSymlinks(path)
	return err == nil && resolved == "/"
}
