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
	"context"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"

	"golang.org/x/term"

	"github.com/89luca89/distrobox/pkg/ui"
)

// darwinGOOS is the runtime.GOOS value reported on macOS.
const darwinGOOS = "darwin"

// bindGOOS is the OS used to decide bind-mount propagation. It is a package
// variable so tests can exercise the macOS branch without running on darwin.
//
//nolint:gochecknoglobals // deliberate test seam for the macOS bind-propagation branch
var bindGOOS = runtime.GOOS

// BindPropagation returns the propagation suffix for shared bind mounts.
//
// macOS (Docker Desktop / Colima) runs containers inside a Linux VM that mounts
// host paths as private, so rslave/rshared propagation is unsupported and must
// be dropped there — mirroring the reference shell (distrobox-create:677-685).
func BindPropagation() string {
	if bindGOOS == darwinGOOS {
		return ""
	}
	return ":rslave"
}

// ReadOnlyBindPropagation is BindPropagation for read-only mounts.
func ReadOnlyBindPropagation() string {
	if bindGOOS == darwinGOOS {
		return ":ro"
	}
	return ":ro,rslave"
}

const (
	RunningStatus = "running"

	// SchemaVersion is the distrobox container schema version that the
	// currently running binary is compatible with. Containers tagged with
	// a strictly older version (or no version at all) need to be migrated.
	SchemaVersion = 2

	// VersionLabelKey is the container label used to record the distrobox
	// schema version a container was created with.
	VersionLabelKey = "distrobox.version"
)

type Container struct {
	ID     string
	Image  string
	Name   string
	Status string
	Labels map[string]string
}

type InspectResult struct {
	ContainerID     string
	ContainerStatus string
	ContainerHome   string
	ContainerPath   string
	UnshareGroups   bool

	// ContainerImage is the image name used to create the container
	ContainerImage string
	// Mounts are the bind mounts applied to the container
	Mounts []MountInfo
	// Devices are the host devices exposed to the container (e.g. "/dev/kvm").
	Devices []string
	// Publish are the published port specs (e.g. "8080:80") recovered from the
	// container's inspect data.
	Publish []string
	// NetworkMode is the container's network mode (e.g., "host")
	NetworkMode string
	// IpcMode is the container's IPC mode (e.g., "host")
	IpcMode string
	// PidMode is the container's PID mode (e.g., "host")
	PidMode string
	// Cmd is the command (and args) the entrypoint was called with,
	// i.e., the distrobox-init arguments for the container.
	Cmd []string
	// Env is the full list of environment variables set on the container
	// (e.g., "HOME=/home/user", "HOSTNAME=...").
	Env []string
	// Labels is the full set of container labels, as key/value pairs.
	Labels map[string]string
	// CreateCommand is the container manager's own record of the command that
	// created the container, including the engine binary. Podman keeps it;
	// Docker does not expose it, so it is empty there.
	CreateCommand []string
}

// MountInfo represents a single bind mount of a container.
// Source is the host path, Destination is the in-container path,
// Options is a comma-separated list of mount options.
type MountInfo struct {
	Source      string
	Destination string
	Options     string
	// Type is the container manager's mount type (for example "bind",
	// "volume" or "tmpfs"), when the inspect data provides it.
	Type string
}

type CreateOptions struct {
	ContainerName           string
	ContainerImage          string
	ContainerClone          string
	ContainerUserCustomHome string
	ContainerHostname       string
	ContainerPlatform       string
	ContainerUserHome       string
	Nopasswd                bool
	UnshareDevsys           bool
	UnshareGroups           bool
	UnshareIPC              bool
	UnshareNetNS            bool
	UnshareProcess          bool
	AdditionalFlags         []string
	AdditionalVolumes       []string
	AdditionalPackages      []string
	ContainerPreInitHook    string
	ContainerInitHook       string
	Init                    bool
	Nvidia                  bool
	DryRun                  bool
	// NoHostIntegration creates a container without implicit host integration:
	// the host home, /run/host, /tmp, XDG runtime, RHEL subscription files and
	// ostree /var/home mounts are skipped, and the container runs with all
	// capabilities plus an unconfined seccomp profile instead of --privileged
	// so devices remain opt-in. A few baseline paths are still mounted:
	// /dev and /sys are governed by UnshareDevsys; host network files (and
	// /etc/hostname when the hostname matches) are mounted when the host
	// network namespace is shared; /sys/fs/selinux is mounted when present;
	// /etc/localtime and the host locale file (/etc/locale.conf or
	// /etc/default/locale) are mounted read-only under /run/host; and
	// ContainerUserCustomHome (from --home or ContainerHomePrefix) is mounted
	// at the same host path.
	NoHostIntegration bool
	// Devices is the list of devices to expose through the container manager
	// (for example "/dev/kvm" or a CDI device spec).
	Devices []string
	// Publish is the list of port mappings to forward to the container
	// manager's --publish flag using its own syntax
	// ("[ip:][hostPort:]containerPort[/proto]").
	Publish []string
	// ScriptsDir is the directory where helper scripts (distrobox-init,
	// distrobox-export, distrobox-host-exec) are stored. It is resolved
	// by config.Values.ScriptsDir and passed through so the provider can
	// mount them into the container.
	ScriptsDir string
	// Labels are extra container labels to set at creation time. The
	// provider may add its own labels (e.g. distrobox.version); entries
	// here are merged in and the provider's defaults win on conflict for
	// keys the provider manages.
	Labels map[string]string
}

type EnterOptions struct {
	ContainerName   string
	AdditionalFlags string
	CustomCommand   []string
	DryRun          bool
	NoTTY           bool
	NoWorkDir       bool
	CleanPath       bool
	Verbose         bool
	// Stream keeps stdio clean for a protocol running over stdio: no TTY is
	// allocated, stdio is attached to the command, and container startup
	// output is written to stderr rather than stdout.
	//
	// Callers must supply progress and printer backed by stderr (or otherwise
	// kept off stdout): startup output is written through them, so a
	// stdout-backed writer would corrupt the streamed protocol.
	Stream bool
	// WorkDir overrides the container working directory when non-empty.
	WorkDir string
}

// ExecOptions controls execution of a one-shot command inside an existing
// container. Unlike EnterOptions, exec always runs the provided command,
// never falls back to a login shell, and replaces the current process with
// the container engine so stdio, signals and exit status pass through.
type ExecOptions struct {
	ContainerName   string
	AdditionalFlags string
	CustomCommand   []string
	DryRun          bool
	// TTY requests a pseudo-TTY for the command. Exec defaults to no TTY so
	// stdout stays clean for scripts and stdio protocols.
	TTY bool
	// NoStart fails instead of starting a stopped container.
	NoStart   bool
	NoWorkDir bool
	CleanPath bool
	Verbose   bool
	// WorkDir overrides the container working directory when non-empty.
	WorkDir string
}

type RmOptions struct {
	Force         bool
	RemoveHome    bool
	ContainerHome string
}

// IsDistrobox returns true when the container was created by distrobox.
//
// Two label shapes count as distrobox-owned, mirroring what the create path
// always sets (pkg/containermanager/providers/{docker,podman}.go):
//   - manager=distrobox (the standard case)
//   - any label key prefixed with "distrobox." (e.g. distrobox.unshare_groups)
//
// The key-prefix branch keeps the 24b31ed8 fix working for containers whose
// manager label is overridden via --additional-flags --label=manager=apx,
// while staying out of label *values* — those are arbitrary tool/user
// strings (workdirs, mount paths, project names) and substring-matching
// them produces false positives on unrelated containers.
func (c Container) IsDistrobox() bool {
	if c.Labels["manager"] == "distrobox" {
		return true
	}
	for key := range c.Labels {
		if strings.HasPrefix(key, "distrobox.") {
			return true
		}
	}
	return false
}

func (c Container) IsRunning() bool {
	s := strings.ToLower(c.Status)
	return strings.Contains(s, "up") || strings.Contains(s, "running")
}

// NeedsMigrationFromLabels is the shared rule for whether a container's
// labels indicate it predates the current distrobox schema. A missing or
// unparsable distrobox.version label is treated as version 0, which means
// the container always needs migration. This is the one-time cost of
// rolling out the version-label scheme: pre-existing v2 containers get
// recreated once to be tagged, then permanently skipped.
func NeedsMigrationFromLabels(labels map[string]string) bool {
	raw, ok := labels[VersionLabelKey]
	if !ok {
		return true
	}
	ver, err := strconv.Atoi(raw)
	if err != nil {
		return true
	}
	return ver < SchemaVersion
}

//nolint:revive // ContainerManagerType is intentionally named for clarity despite the stutter
type ContainerManagerType string

type ContainerManager interface {
	Name() string
	// CloneAsRoot returns a copy of the manager configured to run in root
	// mode. The original instance is not modified.
	CloneAsRoot() ContainerManager
	Enter(ctx context.Context, options EnterOptions, progress *ui.Progress, printer *ui.Printer) error
	Exec(ctx context.Context, options ExecOptions, progress *ui.Progress, printer *ui.Printer) error
	ListContainers(ctx context.Context) ([]Container, error)
	Create(ctx context.Context, opts CreateOptions) error
	Remove(ctx context.Context, containerName string, opts RmOptions) error
	Exists(ctx context.Context, containerName string) bool
	ImageExists(ctx context.Context, imageName string) bool
	Stop(ctx context.Context, containerNames []string) error
	InspectContainer(ctx context.Context, containerName string) (*InspectResult, error)
	PullImage(ctx context.Context, imageName string, platform string, dryRun bool) error
	Commit(ctx context.Context, containerID string, imageTag string) error
	// NeedsMigration reports whether the named container was created with a
	// distrobox schema version older than the one this binary supports. A
	// container with no distrobox.version label is treated as schema
	// version 0, so it always needs migration.
	NeedsMigration(ctx context.Context, containerName string) (bool, error)
	// IsRootless reports whether the container manager runs containers in a
	// user namespace.
	IsRootless(ctx context.Context) (bool, error)
	// SupportsDeviceSharing reports whether the manager can expose host
	// devices to a container.
	SupportsDeviceSharing() bool
}

func PathExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

func IsSymlink(path string) bool {
	info, err := os.Lstat(path)
	if err != nil {
		return false
	}
	return info.Mode()&os.ModeSymlink != 0
}

func Btoi(b bool) int {
	if b {
		return 1
	}
	return 0
}

func BuildContainerPath(cleanPath bool, hostPath string, containerPath string) string {
	standardPaths := []string{"/usr/local/sbin", "/usr/local/bin", "/usr/sbin", "/usr/bin", "/sbin", "/bin"}

	// Like the reference shell (distrobox-enter), start from the PATH set in
	// the container's image config, so image-specific directories such as
	// /go/bin or /usr/local/cargo/bin stay reachable.
	var containerSegments []string
	if containerPath != "" {
		containerSegments = strings.Split(containerPath, ":")
	}

	if cleanPath {
		paths := slices.Clone(containerSegments)
		for _, sp := range standardPaths {
			if !slices.Contains(paths, sp) {
				paths = append(paths, sp)
			}
		}
		return strings.Join(paths, ":")
	}

	// If no host PATH, use the container's PATH if available
	if hostPath == "" {
		if containerPath != "" {
			return containerPath
		}
		return strings.Join(standardPaths, ":")
	}

	// Append the container's paths and the standard paths that the host PATH
	// does not already contain.
	hostSegments := strings.Split(hostPath, ":")
	var additionalPaths []string
	for _, p := range append(containerSegments, standardPaths...) {
		if p != "" && !slices.Contains(hostSegments, p) && !slices.Contains(additionalPaths, p) {
			additionalPaths = append(additionalPaths, p)
		}
	}

	merged := hostPath
	if len(additionalPaths) > 0 {
		merged = hostPath + ":" + strings.Join(additionalPaths, ":")
	}

	return reorderFHSPath(merged)
}

// reorderFHSPath ensures /usr/local/bin precedes /usr/bin and /usr/local/sbin
// precedes /usr/sbin, so distrobox wrappers in /usr/local/* win — mirroring the
// reference shell (distrobox-enter:478-512).
func reorderFHSPath(path string) string {
	var reordered []string
	for _, p := range strings.Split(path, ":") {
		switch p {
		case "/usr/local/bin", "/usr/local/sbin":
			// Skip here; re-inserted right before its /usr counterpart.
		case "/usr/bin":
			reordered = append(reordered, "/usr/local/bin", "/usr/bin")
		case "/usr/sbin":
			reordered = append(reordered, "/usr/local/sbin", "/usr/sbin")
		default:
			reordered = append(reordered, p)
		}
	}

	result := strings.Join(reordered, ":")

	// If /usr/bin or /usr/sbin were absent, their local counterparts were
	// skipped above; re-add any that went missing (prepended, like the shell).
	for _, lp := range []string{"/usr/local/bin", "/usr/local/sbin"} {
		if !slices.Contains(strings.Split(result, ":"), lp) {
			result = lp + ":" + result
		}
	}

	return result
}

func BuildXDGPaths(envVar string, standardPaths []string) string {
	containerPaths := os.Getenv(envVar)

	for _, sp := range standardPaths {
		if containerPaths == "" {
			containerPaths = sp
		} else if !slices.Contains(strings.Split(containerPaths, ":"), sp) {
			containerPaths = containerPaths + ":" + sp
		}
	}

	return containerPaths
}

func FilterEnvVars() []string {
	result := []string{}

	// Compile regex for XDG_.*_DIRS pattern
	xdgDirsPattern := regexp.MustCompile(`^XDG_.*_DIRS$`)

	// Excluded prefixes
	excludedPrefixes := []string{
		"CONTAINER_ID",
		"FPATH",
		"HOST",
		"HOSTNAME",
		"HOME",
		"PATH",
		"PROFILEREAD",
		"PWD",            // host PWD is replaced by --env=PWD=<workdir>
		"QT_PLUGIN_PATH", // host Qt plugins do not match the container's Qt
		"SHELL",
		"XDG_SEAT",
		"XDG_VTNR",
		"_", // Variables starting with underscore
	}

	for _, env := range os.Environ() {
		// Must contain '='
		if !strings.Contains(env, "=") {
			continue
		}

		// Exclude if contains ", `, or $
		if strings.ContainsAny(env, "\"`$") {
			continue
		}

		// Split into key and value
		parts := strings.SplitN(env, "=", 2)
		if len(parts) != 2 {
			continue
		}

		key := parts[0]

		// Check excluded prefixes
		excluded := false
		for _, prefix := range excludedPrefixes {
			if strings.HasPrefix(key, prefix) {
				excluded = true
				break
			}
		}

		if excluded || xdgDirsPattern.MatchString(key) {
			continue
		}

		result = append(result, env)
	}

	return result
}

// IsTTY returns true if both stdin and stdout are terminals.
// Mirrors the shell's: if [ ! -t 0 ] || [ ! -t 1 ]; then headless=1; fi
//
// A real isatty check is required: a char-device test would treat
// /dev/null as a terminal, making a headless `distrobox enter ...
// > /dev/null 2>&1` allocate a --tty and fail on engines that refuse
// to attach a non-terminal stdin to a tty (e.g. docker exec).
func IsTTY() bool {
	return term.IsTerminal(int(os.Stdin.Fd())) && term.IsTerminal(int(os.Stdout.Fd()))
}

// MapWorkDir maps a host directory into the container through its bind mounts,
// returning the container path and whether the host directory is covered by a
// mount. Mounts whose source is not a bind mount (for example named volumes)
// are ignored.
func MapWorkDir(hostWorkDir string, mounts []MountInfo) (string, bool) {
	if hostWorkDir == "" {
		return "", false
	}

	candidates := []string{filepath.Clean(hostWorkDir)}
	if resolved, err := filepath.EvalSymlinks(hostWorkDir); err == nil && resolved != candidates[0] {
		candidates = append(candidates, resolved)
	}

	bestLen := 0
	mapped := ""
	for _, mount := range mounts {
		if mount.Source == "" || mount.Destination == "" {
			continue
		}
		if mount.Type != "" && mount.Type != "bind" {
			continue
		}
		if dest, sourceLen, ok := mapWorkDirCandidate(candidates, mount); ok && sourceLen > bestLen {
			bestLen = sourceLen
			mapped = dest
		}
	}
	if mapped != "" {
		return mapped, true
	}
	return "", false
}

func mapWorkDirCandidate(candidates []string, mount MountInfo) (string, int, bool) {
	source := filepath.Clean(mount.Source)
	sources := []string{source}
	if resolved, err := filepath.EvalSymlinks(source); err == nil && resolved != source {
		sources = append(sources, resolved)
	}

	bestLen := 0
	mapped := ""
	for _, candidate := range candidates {
		for _, src := range sources {
			prefix := src
			if !strings.HasSuffix(prefix, string(filepath.Separator)) {
				prefix += string(filepath.Separator)
			}
			if candidate != src && !strings.HasPrefix(candidate, prefix) {
				continue
			}
			rel := strings.TrimPrefix(candidate, src)
			if len(src) > bestLen {
				bestLen = len(src)
				mapped = filepath.Join(mount.Destination, rel)
			}
		}
	}
	return mapped, bestLen, mapped != ""
}

// WorkDir picks the working directory to use inside the container. A host
// directory covered by one of the container's mounts is mapped to its mount
// destination; otherwise (for example in a container created without host
// integration) it falls back to the container home. noWorkDir forces the
// container home, and "/" is used when the container home is unknown.
func WorkDir(hostWorkDir, containerHome string, noWorkDir bool, mounts []MountInfo) string {
	if noWorkDir || hostWorkDir == "" {
		if containerHome != "" {
			return containerHome
		}
		return "/"
	}

	if mapped, ok := MapWorkDir(hostWorkDir, mounts); ok {
		return mapped
	}

	if containerHome != "" {
		return containerHome
	}
	return "/"
}

func BuildCommandArgs(customCommand []string, user string, noTTY bool, unshareGroups bool) []string {
	args := customCommand
	if len(args) == 0 {
		// Default: execute user's shell with login
		args = []string{"/bin/sh", "-c", fmt.Sprintf("$(getent passwd '%s' | cut -f 7 -d :) -l", user)}
	}

	// Handle unshare_groups mode - use su to trigger proper login
	if unshareGroups {
		unshareArgs := []string{"su"}
		if !noTTY {
			unshareArgs = append(unshareArgs, "--pty")
		}
		unshareArgs = append(unshareArgs, "-m", "-s", "/bin/sh", "-c", `"$0" "$@"`, "--", user)
		unshareArgs = append(unshareArgs, args...)
		return unshareArgs
	}

	return args
}

func TimestampNow() string {
	return time.Now().UTC().Format(time.RFC3339Nano)
}
