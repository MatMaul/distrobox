# Jails for agents and untrusted workloads

`distrobox create-jail` is a variant of `distrobox create` for workloads that
should only see an explicit set of host directories. It keeps distrobox's
tight integration where it is useful, but removes the implicit host mounts that
make a regular container unsuitable for running untrusted code such as coding
agents.

The command reference lives in
[usage/distrobox-create-jail.md](usage/distrobox-create-jail.md). This page
explains the model and the tradeoffs behind it.

## What a jail removes

A regular `distrobox create` container is intentionally host-like. It mounts:

- the user's whole `$HOME`,
- the host root at `/run/host`,
- the host `/dev`, `/sys` and `/tmp`,
- the host PID, IPC and network namespaces,
- the host XDG runtime directory, themes, fonts, sockets and (optionally) NVIDIA
  driver files.

A jail removes the first four and the host integrations. Only these are kept:

- the paths passed with `--volume`,
- `/etc/localtime` and the host locale file, read-only, for a correct clock and
  locale,
- a private network namespace, with the container manager's own
  `/etc/hosts`, `/etc/resolv.conf` and `/etc/hostname` inside it, so DNS and name
  resolution work; ports reach the host through `--publish`. With
  `--share-host-netns` the jail uses the host namespace instead and gets those
  three files read-only from the host.

Everything else is opt-in.

## The isolation boundary

With a rootless container manager, the container runs in a user namespace where the container
`root` is an unprivileged subordinate UID on the host. The mount set and the
device controller then decide what the workload can reach. That user namespace is
the main security boundary of a jail.

A jail uses `--cap-add ALL` plus `seccomp=unconfined` instead of `--privileged`.
`--additional-flags` is checked so isolation-affecting flags (mounts, devices,
namespaces, user namespaces, privileges, security options and host environment
import) cannot be smuggled in; resource limits remain allowed.
This is the key tradeoff that makes selective device sharing possible:

- `--privileged` gives the container every host device in addition to every
  capability. It would make `--device` meaningless.
- `--cap-add ALL` gives the same capabilities inside the user namespace (which
  distrobox-init needs for `mount`, `useradd`, `chown`, and so on) but leaves the
  device controller alone. Devices are exposed only through `--device` or
  `--share-host-dev-sys`.
- `seccomp=unconfined` is required because the default seccomp profile blocks the
  `mount` syscalls distrobox-init uses to set up `devpts`.

In rootless mode these capabilities are namespaced and cannot affect host-wide
resources. That is why `create-jail` refuses a rootful container manager: in
rootful mode the same capabilities are real host capabilities, and the container
user could use sudo to reach real host root.

The refusal covers every path to a rootful manager:

- running `create-jail` from a root login shell;
- `assemble` entries with `root=true`;
- a regular Docker daemon (Docker runs containers as host root unless the daemon
  is rootless or configured with `userns-remap`).

Use `distrobox create --root` when you really need root. It still exists, but it
is not pretending to be a jail.

## Environment variables

The isolation boundary is the mount set, not the environment. `distrobox enter`
and `distrobox acp-jail` forward the invoking process's environment into the
container, minus a short exclude list: variables that would replace host
identity and paths inside the container (`HOME`, `PATH`, `SHELL`, `PWD`, ...),
distrobox-internal variables, and values containing shell-special characters
(`"`, `` ` ``, `$`). No allowlist is applied.

That forwarding does not widen a jail by itself: a variable pointing at a host
path that is not mounted is inert inside the jail. It matters when the same
path is mounted too. A `--volume` of `/run`, the user runtime directory or a
socket directory exposes the host sockets that live there (SSH agent, D-Bus,
display), whether or not the matching variable is forwarded, because the
socket can be found at its well-known path. Do not expose host socket
directories to untrusted workloads; the enter warning lists every host path
the jail mounts.

## SELinux, AppArmor and ownership

Distrobox already disables SELinux confinement for its containers
(`--security-opt label=disable`) and sets AppArmor to unconfined. A jail keeps
that behavior.

This is a deliberate usability choice:

- Keeping SELinux enabled would require relabeling every `--volume` with `:Z`,
  which changes the labels of the user's files on the host and can break other
  host tools.
- Disabling it keeps bind mounts transparent and avoids surprising permission
  errors, but it removes the LSM layer as a defense in depth. The user namespace
  and the reduced mount set remain.

Ownership stays transparent through the user namespace mapping. Rootless podman
uses `--userns keep-id`, so the container user has the same numeric UID as the
host user and files created in a mounted directory are owned by the host user.
Rootless Docker instead maps the container user into the daemon's user namespace,
so file ownership inside a mounted directory follows that mapping and may not
match your host UID.

SELinux users who want confinement can add `:Z` to a volume and override the
default label handling through `--additional-flags`. This relabels the host
path, which is why it is not the default.

## Device sharing

Devices are not shared by default. `--device` is passed straight to the container
manager, with short aliases for common groups:

| Alias | Host path |
| --- | --- |
| `dri` | `/dev/dri` |
| `kvm` | `/dev/kvm` |
| `snd`, `alsa` | `/dev/snd` |
| `input` | `/dev/input` |
| `usb` | `/dev/bus/usb` |
| `fuse` | `/dev/fuse` |
| `tun` | `/dev/net/tun` |
| `vhost-net` | `/dev/vhost-net` |
| `vfio` | `/dev/vfio` |

A `/dev/...` path or a runtime spec (for example a CDI name such as
`nvidia.com/gpu=all` with podman) is passed through unchanged. Entries are not
split on commas, so a CDI device list such as `nvidia.com/gpu=0,1` is preserved;
pass multiple devices with repeated `--device` flags.

### Container manager support

Device sharing is a podman feature. Docker cannot provide it:

| | rootless podman | rootless Docker | userns-remapped Docker |
| --- | --- | --- | --- |
| `--device` node | yes | not supported by Docker | yes |
| `--device` directory (`dri`, `snd`, `input`, `usb`, `vfio`) | expanded | not supported | rejected: "not a device node" |
| CDI names (`nvidia.com/gpu=all`) | yes | no such concept | no such concept |
| reconcile devices on enter | yes | no: recreate the jail | no: recreate the jail |
| host ownership in mounts | transparent (`keep-id`) | remapped UID | remapped UID |

`create-jail --device` therefore fails on Docker with an explicit error instead
of a daemon error. `--share-host-dev-sys` still works there: it is a plain bind
mount of the host `/dev` and `/sys`, at the cost of exposing every device.

Device access still follows the host's permissions and groups: a rootless jail
cannot grant access to a device the invoking user cannot open on the host.

`--share-host-dev-sys` is the escape hatch that bind-mounts the whole host `/dev`
and `/sys`. It is convenient for hardware-heavy work but gives up most of the
device isolation.

### Devices that come and go

A container records its devices when it is created, and the container manager
cannot change them afterwards: `podman update` has no device flag. A jail
referencing a device that was unplugged would therefore refuse to start, and a
device that was plugged back in could never be exposed again.

Distrobox keeps the requested list in the `distrobox.jail.devices` label and
reconciles it with the host on every cold `enter`, before starting the
container:

- a device that no longer exists is dropped from the jail, with a warning;
- a device that is back is exposed again, with a warning.

The reconciliation never loses work done inside the jail. When the container
filesystem changed since it was created, it is committed to
`localhost/<name>-heal:<timestamp>` first, and the jail is recreated from that
image and from its own recorded create command, so installed packages, files,
environment, ports and any `--additional-flags` are preserved. The image is kept
so the previous filesystem stays recoverable, and older heal images are pruned.
Nothing is committed and the current image is reused when the container has no
changes.

Only devices written as host paths are checked. Runtime specs with no host path,
such as CDI names (`nvidia.com/gpu=all`), are always kept, so they never trigger
a recreate.

## Namespaces

- Network is isolated by default: the jail gets its own namespace, and ports are
  exposed on the host with `--publish PORT` (the container manager's own port
  syntax, forwarded as-is). Use `--share-host-netns` to share the host network
  instead, which also puts the jail on the host loopback and makes `--publish`
  meaningless.
- PID and IPC are isolated by default. `--share-host-pid` and `--share-host-ipc`
  opt back into host visibility; `--init` always keeps PID isolated so the init
  system can own PID 1.
- Groups are forwarded by default, matching distrobox. `--unshare-groups` opts
  out.
- No CPU, memory or PID limits are applied. Add the container manager's own
  limits through `--additional-flags` for untrusted workloads.

## What still works

Jails are regular distrobox containers with the `distrobox.jail=1` label, so the
following commands work unchanged:

- `distrobox enter`, including starting the container on demand;
- `distrobox list`, `stop`, `upgrade` and `rm`;
- `distrobox generate-entry`;
- shell completion (the jail is listed like any other container);
- `distrobox assemble`, using `jail=true` and `device="..."` in a manifest entry.

`distrobox enter` has jail-aware working-directory handling: if the current host
directory is covered by a `--volume` mount, it is mapped to the destination path
inside the jail; otherwise the session starts in the container HOME instead of
the unmounted `/run/host` path.

`distrobox acp-jail` runs an ACP agent inside an existing jail. The jail must
already have the agent installed and available on its `PATH`; `acp-jail` does
not install packages. It selects the jail from `--name`, or from the name of the
current directory when `--name` is omitted. It refuses containers that are not
jails and refuses to run when the current directory is not exposed to the jail
at the same absolute path (ACP clients send host paths), then replaces itself
with the container manager's TTY-less `exec` process so stdout carries only the
ACP stream and signals and the agent's exit status pass through unchanged. See
[usage/distrobox-acp-jail.md](usage/distrobox-acp-jail.md).

On entry, distrobox prints a warning listing the host resources the jail
exposes: the host paths mounted into it, the devices it can access, any
published ports, and any shared `/dev`, `/sys` or namespaces. Host paths under
sensitive roots such as `/proc`, `/sys`, `/dev`, `/run`, `/etc` or the host home
are called out separately with what they expose, including when a mount source
is a symlink into one of them. This keeps the exceptions to the jail boundary
visible every time you enter.

## What does not work

- Rootful operation. `create-jail` refuses a rootful manager (a root login
  shell, `assemble` with `root=true`, or a regular Docker daemon).
- Device sharing on Docker. `create-jail --device` is refused there: rootless
  Docker cannot expose host devices at all, and a userns-remapped daemon rejects
  the device directories every alias stands for. A Docker jail can still be
  created without devices, and `--share-host-dev-sys` remains available.
- Host command execution (`distrobox-host-exec`, `xdg-open`, `flatpak`
  forwarding) and `distrobox-export` need `/run/host`, which a jail does not
  mount. Expose the required paths explicitly if you need them.
- NVIDIA file-copy integration (`--nvidia`) is disabled. Use `--device` with CDI
  or the container manager's own GPU flags through `--additional-flags`.
- GUI and desktop integration are not set up: the XDG runtime directory, display
  sockets, themes, icons and fonts are not mounted.
- `DBX_CONTAINER_CUSTOM_HOME` and `DBX_CONTAINER_HOME_PREFIX` are ignored so
  configuration cannot accidentally expose a host home. Pass `--home`
  explicitly.
- `distrobox enter <missing-name>` creates a regular distrobox, not a jail.

## Choosing between create and create-jail

Use `create-jail` when the workload is untrusted, generated by an agent, or only
needs a small set of project directories. Use `create` when you want the full
host integration that distrobox is designed for: sharing the home directory,
running graphical applications, exporting binaries and apps, or executing host
commands from inside the container.

## Working on one directory

A path passed as the only positional argument is the workspace: the jail is
named after the directory and it is mounted read-write at the same absolute
path. A bare word stays a container name, so the mount is never accidental;
`create-jail` warns when that name is also a directory, pointing at the `./`
form that would mount it.

	cd ~/project
	distrobox create-jail .
	distrobox acp-jail vibe-acp

That pairing is deliberate. `acp-jail` picks the jail named after the current
directory, and expects the current directory to be mounted at the same path
inside it, which is exactly what `create-jail .` sets up.
