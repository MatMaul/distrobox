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
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/89luca89/distrobox/pkg/containermanager"
	"github.com/89luca89/distrobox/pkg/ui"
)

// healImageRepository is the repository the heal commits to, derived from the
// container name so repeated heals of the same jail reuse one repository.
func healImageRepository(containerName string) string {
	return "localhost/" + strings.ToLower(containerName) + "-heal"
}

// healImageTag is the image a heal commits the container filesystem to.
func healImageTag(containerName string) string {
	return healImageRepository(containerName) + ":" + time.Now().UTC().Format("20060102-150405")
}

// requestedJailDevicesOf returns the devices a jail was asked to expose: the
// recorded request, falling back to the devices currently in the spec for jails
// created before the request was labelled.
func requestedJailDevicesOf(config *containermanager.InspectResult) []string {
	requested := containermanager.SplitJailDevices(config.Labels[containermanager.JailDevicesLabelKey])
	if len(requested) > 0 {
		return requested
	}

	return config.Devices
}

// reconcileJailDevices heals a jail whose device set drifted from the host and
// returns the inspect data to use afterwards, so that entering a jail never
// fails on a device that is gone.
func (p *Podman) reconcileJailDevices(
	ctx context.Context,
	containerName string,
	config *containermanager.InspectResult,
	printer *ui.Printer,
	dryRun bool,
) (*containermanager.InspectResult, error) {
	if !config.Jail {
		return config, nil
	}

	healed, err := p.healJailDevices(ctx, containerName, config, printer, dryRun)
	if err != nil {
		return nil, err
	}
	if !healed {
		return config, nil
	}

	healedConfig, err := p.InspectContainer(ctx, containerName)
	if err != nil {
		return nil, fmt.Errorf("failed to inspect the healed container: %w", err)
	}

	return healedConfig, nil
}

// healJailDevices reconciles the device set of a stopped jail with the host,
// recreating the container when the two differ.
//
// A container manager records devices in the container spec and offers no way
// to change them afterwards, so a jail referencing a device that disappeared
// cannot be started at all, and a device that came back cannot be exposed in
// place. The requested list is kept in the JailDevicesLabelKey label; the spec
// is rebuilt from the container's own filesystem (committed to a local image)
// and its recorded create command, so changes made inside the container
// survive.
//
// It reports whether the container was recreated. A dry run only prints the
// commands it would run.
func (p *Podman) healJailDevices(
	ctx context.Context,
	containerName string,
	config *containermanager.InspectResult,
	printer *ui.Printer,
	dryRun bool,
) (bool, error) {
	if config.ContainerStatus == containermanager.RunningStatus {
		// A running container keeps the devices it started with.
		return false, nil
	}

	requested := requestedJailDevicesOf(config)
	if len(requested) == 0 {
		return false, nil
	}

	if len(config.CreateCommand) == 0 {
		// Without the recorded command the spec cannot be rebuilt faithfully,
		// so the container is left alone and the engine reports the failure.
		printer.PrintWarningln(
			"Warning: cannot reconcile the devices of jail '%s': its create command was not recorded",
			containerName,
		)

		return false, nil
	}

	effective, missing := containermanager.JailEffectiveDevices(requested, containermanager.PathExists)
	added, dropped := containermanager.JailDeviceMismatch(config.Devices, effective)
	if len(added) == 0 && len(dropped) == 0 {
		return false, nil
	}

	printJailDeviceChange(printer, containerName, added, dropped, missing)

	healTag, err := p.recreateJail(
		ctx,
		containerName,
		config.CreateCommand,
		config.ContainerID,
		requested,
		effective,
		dryRun,
	)
	if err != nil {
		return false, err
	}

	if healTag != "" && !dryRun {
		printer.Println("The filesystem from before the heal is kept in the image '%s'.", healTag)
	}

	return true, nil
}

// printJailDeviceChange tells the user which devices were lost or regained, and
// that a lost device stays on the requested list.
func printJailDeviceChange(printer *ui.Printer, containerName string, added, dropped, missing []string) {
	if len(dropped) > 0 {
		printer.PrintWarningln(
			"Warning: '%s' is a jail referencing %s, which no longer exists on this host: recreating it without that device",
			containerName,
			strings.Join(dropped, ", "),
		)
	}

	if len(added) > 0 {
		printer.PrintWarningln(
			"Warning: '%s' is a jail and %s is available again: recreating it to expose that device",
			containerName,
			strings.Join(added, ", "),
		)
	}

	if len(missing) > 0 {
		printer.Println("The device stays on the jail's requested list, so it is exposed again on a later enter once it is back.")
	}
}

// recreateJail rebuilds a jail from its own filesystem and its recorded create
// command, with the device list replaced by the devices available now. It
// returns the image the previous filesystem was kept in, if any.
func (p *Podman) recreateJail(
	ctx context.Context,
	containerName string,
	recorded []string,
	containerID string,
	requested, effective []string,
	dryRun bool,
) (string, error) {
	command, ok := createCommandArgs(recorded)
	if !ok {
		return "", fmt.Errorf("the recorded create command of '%s' has no create subcommand", containerName)
	}

	command = setCreateCommandDevices(command, effective)
	command = setCreateCommandLabel(command, containermanager.JoinJailDevices(requested))

	imageIndex, ok := createCommandImageIndex(command)
	if !ok {
		return "", fmt.Errorf("cannot locate the image in the recorded create command of '%s'", containerName)
	}

	healTag, err := p.commitForHeal(ctx, containerName, containerID, dryRun)
	if err != nil {
		return "", err
	}
	if healTag != "" {
		command[imageIndex] = healTag
	}

	if _, err := p.run(ctx, []string{"rm", "--force", "--volumes", containerName}, runOptions{DryRun: dryRun}); err != nil {
		return healTag, fmt.Errorf("failed to remove the container '%s': %w", containerName, err)
	}

	if _, err := p.run(ctx, command, runOptions{DryRun: dryRun}); err != nil {
		if healTag != "" {
			return healTag, fmt.Errorf(
				"failed to recreate the container '%s'; its filesystem is kept in the image '%s': %w",
				containerName,
				healTag,
				err,
			)
		}

		return healTag, fmt.Errorf("failed to recreate the container '%s': %w", containerName, err)
	}

	if healTag != "" && !dryRun {
		// The recreated container is in place, so the images left by earlier
		// heals are no longer the only copy of anything.
		p.pruneHealImages(ctx, containerName, healTag)
	}

	return healTag, nil
}

// commitForHeal commits the container filesystem to a local image so that the
// recreated container keeps its changes, and drops the images left by previous
// heals. It returns an empty tag when there is nothing to commit, so the
// recreated container can reuse its current image.
func (p *Podman) commitForHeal(ctx context.Context, containerName, containerID string, dryRun bool) (string, error) {
	healTag := healImageTag(containerName)

	if !dryRun {
		diff, err := p.run(ctx, []string{"container", "diff", containerName}, runOptions{})
		if err != nil {
			return "", fmt.Errorf("failed to diff the container '%s': %w", containerName, err)
		}
		if strings.TrimSpace(diff) == "" {
			// Nothing changed since creation: the current image is enough.
			return "", nil
		}
	}

	if _, err := p.run(
		ctx,
		[]string{"container", "commit", containerID, healTag},
		runOptions{DryRun: dryRun},
	); err != nil {
		return "", fmt.Errorf("failed to commit the container '%s': %w", containerName, err)
	}

	return healTag, nil
}

// pruneHealImages drops the images left by previous heals of containerName,
// keeping keepTag so the filesystem from before the latest heal stays
// recoverable.
func (p *Podman) pruneHealImages(ctx context.Context, containerName, keepTag string) {
	listing, err := p.run(
		ctx,
		[]string{
			"images",
			"--format", "{{.Repository}}:{{.Tag}}",
			"--filter", "reference=" + healImageRepository(containerName),
		},
		runOptions{},
	)
	if err != nil {
		return
	}

	for _, tag := range strings.Fields(listing) {
		if tag == keepTag || tag == "<none>:<none>" {
			continue
		}
		// Best effort: a leftover image is noise, never a reason to fail an enter.
		_, _ = p.run(ctx, []string{"rmi", tag}, runOptions{})
	}
}
