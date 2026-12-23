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
	"context"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"

	"github.com/89luca89/distrobox/pkg/config"
	"github.com/89luca89/distrobox/pkg/containermanager"
	"github.com/89luca89/distrobox/pkg/ui"
)

const (
	maxHostnameLength = 64
)

var ErrHostnameTooLong = fmt.Errorf("hostname too long, must be less than %d characters", maxHostnameLength)
var ErrImagePullAbortedByUser = errors.New("image pull operation aborted by user")

// ErrJailRequiresRootless is returned when a jail is requested on a container
// manager that runs containers with real host privileges. A rootful jail is not
// a security boundary, and the container user would be able to use sudo to
// reach host root.
var ErrJailRequiresRootless = errors.New(
	"create-jail requires a rootless container manager (rootless podman, or rootless/userns-remapped Docker); " +
		"rootful jails are not a security boundary. Use 'distrobox create --root' if you really need root",
)

// ErrJailDevicesUnsupported is returned when devices are requested for a jail on
// a container manager that cannot expose them (ContainerManager
// .SupportsDeviceSharing reports false).
var ErrJailDevicesUnsupported = errors.New(
	"device sharing is not supported by Docker: rootless Docker cannot expose host devices at all, " +
		"and a userns-remapped daemon only accepts single device nodes while the jail aliases are directories. " +
		"Use '--share-host-dev-sys' to bind-mount the host /dev and /sys, or create the jail with rootless podman",
)

type ContainerAlreadyExistsError struct {
	ContainerName string
}

func (e *ContainerAlreadyExistsError) Error() string {
	return fmt.Sprintf("container named '%s' already exists", e.ContainerName)
}

type CreateCommand struct {
	cfg              *config.Values
	containerManager containermanager.ContainerManager
	generateEntryCmd *GenerateEntryCommand
	progress         *ui.Progress
	prompter         *ui.Prompter
	printer          *ui.Printer
}

type CreateOptions struct {
	// ContainerClone name of the distrobox container to use as base for a new container
	ContainerClone string
	// ContainerImage image to use for the container
	ContainerImage string
	// ContainerName name of the distrobox
	ContainerName string
	// ContainerHostname hostname to set inside the container
	ContainerHostname string
	// ContainerPlatform platform to use for the container (e.g., linux/amd64, linux/arm64)
	ContainerPlatform string
	Nopasswd          bool

	// UnshareNetNs if true, do not share host network namespace
	UnshareNetNs bool
	// UnshareDevsys if true, do not share host devices and sysfs dirs from host
	UnshareDevsys bool
	// UnshareGroups if true, do not forward user's additional groups into the container
	UnshareGroups bool
	// UnshareIpc if true, do not share host IPC namespace
	UnshareIpc bool
	// UnshareProcess if true, do not share host process namespace
	UnshareProcess bool

	AdditionalFlags      []string
	AdditionalVolumes    []string
	AdditionalPackages   []string
	ContainerPreInitHook string
	ContainerInitHook    string

	ContainerUserCustomHome string
	ContainerHomePrefix     string
	Init                    bool

	Nvidia bool
	DryRun bool

	GenerateEntry bool
	Rootful       bool

	ContainerAlwaysPull bool
	NonInteractive      bool

	// Jail restricts the container to explicitly requested mounts and devices
	// (see `distrobox create-jail`). When set, the host home, host root, /dev,
	// /sys and /tmp are not mounted unless the corresponding option asks for
	// them.
	Jail bool
	// Devices is the list of devices to expose to the container. It uses the
	// same syntax as the container manager's --device flag; short aliases such
	// as "dri" or "kvm" are resolved by the create-jail command.
	Devices []string
	// Publish is the list of port mappings to expose on the host, forwarded
	// verbatim to the container manager's --publish flag
	// ("[ip:][hostPort:]containerPort[/proto]"). A jail has its own network
	// namespace, so publishing is how its ports become reachable from the host.
	Publish []string
}

type CreateResult struct {
	ContainerName     string
	ContainerImage    string
	ContainerHostname string
}

func NewCreateCommand(cfg *config.Values, cm containermanager.ContainerManager, progress *ui.Progress, prompter *ui.Prompter, printer *ui.Printer) *CreateCommand {
	return &CreateCommand{
		cfg:              cfg,
		containerManager: cm,
		generateEntryCmd: NewGenerateEntryCommand(cfg, NewListCommand(cfg, cm)),
		progress:         progress,
		prompter:         prompter,
		printer:          printer,
	}
}

func (c *CreateCommand) Execute(ctx context.Context, opts CreateOptions) (*CreateResult, error) {
	if !opts.Jail && len(opts.Devices) > 0 {
		return nil, errors.New("devices are only supported for jail containers: set jail=true in the manifest or use 'distrobox create-jail'")
	}

	if opts.Jail {
		if err := c.ensureJailSupported(ctx, opts); err != nil {
			return nil, err
		}
	}

	containerImage := c.makeContainerImage(&opts)
	containerName := c.makeContainerName(&opts, containerImage)
	containerHostname, err := c.makeContainerHostname(&opts, containerName)
	if err != nil {
		return nil, err
	}

	containerUserCustomHome := c.makeContainerUserCustomHome(&opts, containerName)

	if !opts.DryRun && c.containerManager.Exists(ctx, containerName) {
		return nil, &ContainerAlreadyExistsError{ContainerName: containerName}
	}

	if opts.Jail {
		// A jail must not inherit the host home prefix from configuration: that
		// would silently expose a host directory. Only an explicit home is
		// mounted, and it is expanded relative to the invoking user.
		containerUserCustomHome = ""
		if strings.TrimSpace(opts.ContainerUserCustomHome) != "" {
			expanded, err := ExpandHostPath(opts.ContainerUserCustomHome)
			if err != nil {
				return nil, fmt.Errorf("invalid jail home %q: %w", opts.ContainerUserCustomHome, err)
			}
			if expanded == "/" || isResolvedHostRoot(expanded) {
				return nil, errors.New("refusing to use the host root as the jail HOME")
			}
			containerUserCustomHome = expanded
		}
	}

	additionalVolumes := splitFields(opts.AdditionalVolumes)
	additionalFlags := splitFields(opts.AdditionalFlags)
	devices := opts.Devices
	if opts.Jail {
		if err := validateJailAdditionalFlags(additionalFlags); err != nil {
			return nil, err
		}
		additionalVolumes, err = normalizeJailVolumes(additionalVolumes)
		if err != nil {
			return nil, err
		}
		warnJailSensitiveVolumes(c.printer, additionalVolumes)
		devices, err = normalizeJailDevices(devices)
		if err != nil {
			return nil, err
		}
	} else {
		additionalVolumes, err = normalizeCreateVolumes(additionalVolumes)
		if err != nil {
			return nil, err
		}
	}

	if opts.ContainerClone != "" && !opts.DryRun {
		cloneImage, err := c.clone(ctx, opts.ContainerClone)
		if err != nil {
			return nil, fmt.Errorf("failed to clone container %s: %w", opts.ContainerClone, err)
		}
		containerImage = cloneImage
	}

	if err := c.askPullImage(ctx, containerImage, opts); err != nil {
		return nil, err
	}

	c.progress.Next("Creating '%s' using image %s", containerName, containerImage)

	err = c.containerManager.Create(
		ctx,
		containermanager.CreateOptions{
			ContainerName:           containerName,
			ContainerImage:          containerImage,
			ContainerClone:          opts.ContainerClone,
			ContainerUserCustomHome: containerUserCustomHome,
			ContainerHostname:       containerHostname,
			ContainerPlatform:       opts.ContainerPlatform,
			Nopasswd:                opts.Nopasswd,
			UnshareDevsys:           opts.UnshareDevsys,
			UnshareGroups:           opts.UnshareGroups,
			UnshareIPC:              opts.UnshareIpc,
			UnshareNetNS:            opts.UnshareNetNs,
			UnshareProcess:          opts.UnshareProcess,
			AdditionalFlags:         additionalFlags,
			AdditionalVolumes:       additionalVolumes,
			AdditionalPackages:      opts.AdditionalPackages,
			ContainerPreInitHook:    opts.ContainerPreInitHook,
			ContainerInitHook:       opts.ContainerInitHook,
			Init:                    opts.Init,
			Nvidia:                  opts.Nvidia,
			Jail:                    opts.Jail,
			Devices:                 devices,
			Publish:                 opts.Publish,
			DryRun:                  opts.DryRun,
			ScriptsDir:              c.cfg.ScriptsDir,
		},
	)

	if err != nil {
		c.progress.Fail()
		return nil, fmt.Errorf("failed to create container: %w", err)
	}

	c.progress.Done()

	if opts.GenerateEntry && !opts.DryRun && !opts.Rootful {
		err := c.generateEntryCmd.Execute(
			ctx,
			&GenerateEntryOptions{
				ContainerName: containerName,
				// "auto" triggers distro icon detection; without it the entry
				// would get an empty Icon=.
				Icon: "auto",
			},
		)
		if err != nil {
			return nil, fmt.Errorf("failed to generate entry for container %s: %w", containerName, err)
		}
	}

	return &CreateResult{
		ContainerName:     containerName,
		ContainerImage:    containerImage,
		ContainerHostname: containerHostname,
	}, nil
}

// ensureJailSupported rejects a jail the container manager cannot honor: a
// rootful manager, and explicit devices on a manager without device
// passthrough. The check is in the command layer so direct callers such as
// assemble and migrate cannot bypass it.
func (c *CreateCommand) ensureJailSupported(ctx context.Context, opts CreateOptions) error {
	return ensureJailSupported(ctx, c.containerManager, opts.Rootful, opts.DryRun, opts.Devices)
}

func ensureJailSupported(
	ctx context.Context,
	cm containermanager.ContainerManager,
	rootful bool,
	dryRun bool,
	devices []string,
) error {
	if err := ensureRootlessJail(ctx, cm, rootful, dryRun); err != nil {
		return err
	}

	return ensureDeviceSharingSupported(cm, devices)
}

// ensureRootlessJail rejects rootful jails. A root login shell and a rootful
// Docker daemon are rejected too, not only --root.
func ensureRootlessJail(
	ctx context.Context,
	cm containermanager.ContainerManager,
	rootful bool,
	dryRun bool,
) error {
	if rootful || os.Getuid() == 0 {
		return ErrJailRequiresRootless
	}

	rootless, err := cm.IsRootless(ctx)
	if err != nil {
		// A dry run can still print the command when the manager is not
		// available; a real creation must be able to prove isolation.
		if dryRun {
			return nil
		}
		return fmt.Errorf("cannot verify that the container manager is rootless: %w", err)
	}
	if !rootless {
		return ErrJailRequiresRootless
	}

	return nil
}

// ensureDeviceSharingSupported rejects explicit devices on a container manager
// that cannot expose them, so the failure is a decision instead of a daemon
// error at creation time. The check is in the command layer so direct callers
// such as assemble and migrate cannot bypass it.
func ensureDeviceSharingSupported(cm containermanager.ContainerManager, devices []string) error {
	if len(devices) == 0 {
		return nil
	}
	if cm.SupportsDeviceSharing() {
		return nil
	}

	return ErrJailDevicesUnsupported
}

// Determine right containerImage to use
//
// If no clone option and no container image, let's choose a default image to use.
//
// If no name is specified and we're using the default container_image, then let's
// set a default name for the container, that is distinguishable from the default
// toolbx one. This will avoid problems when using both toolbx and distrobox on
// the same system.
func (c *CreateCommand) makeContainerImage(opts *CreateOptions) string {
	containerImage := opts.ContainerImage
	if opts.ContainerClone == "" && containerImage == "" {
		containerImage = c.cfg.DefaultContainerImage
	}
	if opts.DryRun && opts.ContainerClone != "" {
		containerImage = opts.ContainerClone
	}

	return containerImage
}

// Determine right containerName to use
//
// If no name is specified and no image is specified, then let's
// set a default name for the container, that is distinguishable from the default
// toolbx one. This will avoid problems when using both toolbx and distrobox on
// the same system.
//
// If no container_name is declared, we build our container name starting from the
// container image specified.
//
// Examples:
//
//	alpine -> alpine
//	ubuntu:20.04 -> ubuntu-20.04
//	registry.fedoraproject.org/fedora-toolbox:39 -> fedora-toolbox-39
//	ghcr.io/void-linux/void-linux:latest-full-x86_64 -> void-linux-latest-full-x86_64
func (c *CreateCommand) makeContainerName(opts *CreateOptions, containerImage string) string {
	containerName := opts.ContainerName
	// Mirror the shell: when no name is given and the effective image is the
	// default image, use the default name (distinguishable from toolbx).
	if containerName == "" && opts.ContainerClone == "" && containerImage == c.cfg.DefaultContainerImage {
		containerName = c.cfg.DefaultContainerName
	}
	if containerName == "" {
		base := path.Base(containerImage)
		base = strings.ReplaceAll(base, ":", "-")
		base = strings.ReplaceAll(base, ".", "-")
		containerName = base
	}

	return containerName
}

func (c *CreateCommand) makeContainerHostname(opts *CreateOptions, containerName string) (string, error) {
	containerHostname := opts.ContainerHostname
	if containerHostname == "" {
		hostname, err := os.Hostname()
		if err != nil {
			return "", fmt.Errorf("unable to get hostname: %w", err)
		}
		containerHostname = hostname
		if opts.UnshareNetNs {
			containerHostname = fmt.Sprintf("%s.%s", containerName, hostname)
		}
	}

	if len(containerHostname) > maxHostnameLength {
		return "", ErrHostnameTooLong
	}

	return containerHostname, nil
}

// Determine right containerUserCustomHome to use
//
// We check if the user has a custom home prefix to use for the container home.
// If we have a home prefix to use, and no custom home set, then we set
// the custom home to be PREFIX/CONTAINER_NAME
func (c *CreateCommand) makeContainerUserCustomHome(
	opts *CreateOptions,
	containerName string,
) string {
	containerUserCustomHome := strings.TrimRight(opts.ContainerUserCustomHome, "/")
	if opts.ContainerHomePrefix != "" && containerUserCustomHome == "" {
		containerUserCustomHome = filepath.Join(opts.ContainerHomePrefix, containerName)
	}
	return containerUserCustomHome
}

func (c *CreateCommand) clone(ctx context.Context, containerName string) (string, error) {
	i, err := c.containerManager.InspectContainer(ctx, containerName)
	if err != nil {
		return "", fmt.Errorf("failed to inspect container status: %w", err)
	}

	if i.ContainerStatus == "running" {
		return "", errors.New("cannot clone running container, name: " + containerName)
	}

	commitTag := fmt.Sprintf("%s:%s", strings.ToLower(containerName), time.Now().Format("2006-01-02"))

	err = c.containerManager.Commit(ctx, i.ContainerID, commitTag)
	if err != nil {
		return "", fmt.Errorf("failed to commit container '%s:%s': %w", i.ContainerID, commitTag, err)
	}

	return commitTag, nil
}

// splitFields word-splits each entry of in on whitespace. A single CLI
// invocation like --additional-flags "--label=a=1 --label=b=2" arrives here as
// one slice element with embedded spaces; podman would parse that as a single
// flag value. Splitting matches the manifest parser's behavior.
func splitFields(in []string) []string {
	out := make([]string, 0, len(in))
	for _, v := range in {
		out = append(out, strings.Fields(v)...)
	}
	return out
}

func (c *CreateCommand) askPullImage(ctx context.Context, containerImage string, opts CreateOptions) error {
	if opts.ContainerAlwaysPull || !c.containerManager.ImageExists(ctx, containerImage) {
		skipConfirm := opts.NonInteractive || opts.ContainerAlwaysPull || opts.DryRun
		if !skipConfirm {
			msg := fmt.Sprintf("Image '%s' not found.\n. Do you want to pull the image now?", containerImage)
			answer := c.prompter.Prompt(msg, true)
			if !answer {
				return ErrImagePullAbortedByUser
			}
		}

		err := c.containerManager.PullImage(ctx, containerImage, opts.ContainerPlatform, opts.DryRun)
		if err != nil {
			return fmt.Errorf("failed to pull image '%s': %w", containerImage, err)
		}
	}

	return nil
}
