<!-- markdownlint-disable MD010 MD036 -->
# NAME

	distrobox create-jail

# DESCRIPTION

`distrobox create-jail` creates a distrobox container that is deliberately less
integrated with the host than a regular `distrobox create` container.

Only the host paths passed with `--volume` are mounted. The host home, the host
root filesystem (`/run/host`), `/dev`, `/sys` and `/tmp` are **not** mounted by
default. HOME lives inside the container unless `--home` is used. The jail gets
its own network namespace, so its ports are not reachable from the host unless
they are published with `--publish`. This makes the command suitable for running
untrusted code, coding agents and other workloads that should only see an
explicit set of directories.

A single positional argument written as a path is the workspace to work on:
`distrobox create-jail .`, `distrobox create-jail ./project` or
`distrobox create-jail ~/project` mounts that directory read-write at the same
absolute path and names the jail after it. A bare word in that position is
always the container name, even when a directory of that name exists, so
mounting a directory is always stated explicitly. `--name` (or
`DBX_CONTAINER_NAME`) keeps its own name while the workspace is still mounted.

A jail requires a rootless container manager (rootless podman, or rootless /
userns-remapped Docker). Rootful mode is refused: a rootful jail is not a
security boundary. Use `distrobox create --root` if you really need root.

The rest of the distrobox commands keep working: `enter`, `list`, `stop`,
`upgrade`, `rm`, `generate-entry` and shell completion treat jails like any other
distrobox. The jail is recorded with the `distrobox.jail=1` label.

See the [jail security model](../jail.md) for the threat model and the
security/usability tradeoffs in detail.

# SYNOPSIS

**distrobox create-jail**

	--image/-i:		image to use for the container	default: ${container_image_default}
	--name/-n:		name for the distrobox          default: ${container_name_default}
	--hostname:		hostname for the distrobox      default: <container-name>.$(uname -n)
	--pull:			pull the image even if it exists locally (implies --yes)
				(no -p shorthand here: -p is --publish, as in podman)
	--yes/-Y:		non-interactive, pull images without asking
	--clone/-c:		name of the distrobox container to use as base for a new container
	--home/-H:		mount a host directory as the container's HOME.
				When omitted, HOME is created inside the container.
	--volume:		host path to expose to the jail (repeatable).
				Accepts PATH or SOURCE:DEST[:ro|rw]. A value without ':' is
				always a host path (relative paths are resolved from the
				current directory) and is mounted read-write at the same
				absolute path; it is never a named volume. In SOURCE:DEST, a
				relative host path must start with ./ or ../; any other SOURCE
				is treated as a named volume.
	--device:		host device to expose (repeatable).
				Accepts a /dev path or a runtime device spec.
				Pass multiple devices as repeated flags; entries are not split
				on commas, since commas can be part of a CDI device spec.
				Short names: dri, kvm, snd, input, usb, fuse, tun, vhost-net, vfio.
	--publish/-p:		publish a container port on the host (repeatable).
				The value is passed to the container manager as-is:
				[ip:][hostPort:]containerPort[/proto], for example 8080:80.
	--share-host-dev-sys:	bind-mount the host's /dev and /sys into the jail
	--share-host-ipc:	share the host IPC namespace with the jail
	--share-host-netns:	share the host network namespace with the jail
				(--publish is ignored in that mode)
	--share-host-pid:	share the host PID namespace with the jail
				(ignored with --init, which must own PID 1)
	--unshare-groups:	do not forward the user's additional groups into the container
	--additional-flags/-a:	additional flags to pass to the container manager command
				(flags that alter mounts, devices, namespaces, user namespaces,
				privileges, security options or host environment are rejected in a jail)
	--additional-packages/-ap:	additional packages to install during initial container setup
	--init-hooks:		additional commands to execute at the end of container initialization
	--pre-init-hooks:	additional commands to execute at the start of container initialization
	--init/-I:		use init system (like systemd) inside the container
	--platform:		specify which platform to use, eg: linux/arm64
	--no-entry:		do not generate a container entry in the application list
	--dry-run/-d:		only print the container manager command generated
	--compatibility/-C:	show compatibility information and exit
	--help/-h:		show this message
	--verbose/-v:		show more verbosity
	--version/-V:		show version

# DEFAULTS

A jail differs from a regular distrobox in these defaults:

| Setting | `create` | `create-jail` |
| --- | --- | --- |
| Container manager | any | **rootless only** |
| Host `$HOME` | mounted read-write | **not mounted** |
| Host `/` at `/run/host` | mounted | **not mounted** |
| Host `/dev`, `/sys` | mounted | **not mounted** (opt-in with `--share-host-dev-sys` or `--device`) |
| Host `/tmp` | mounted | **not mounted** |
| Host PID namespace | shared | **isolated** (opt-in with `--share-host-pid`) |
| Host IPC namespace | shared | **isolated** (opt-in with `--share-host-ipc`) |
| Network namespace | shared | **isolated** (opt-in with `--share-host-netns`); ports are published with `--publish` |
| Container HOME | host home | private inside the container |
| Host root integrations | sockets, themes, fonts, nvidia | disabled |

Because the jail has its own network namespace, the container manager provides
`/etc/hosts`, `/etc/resolv.conf` and `/etc/hostname` inside it, so name
resolution keeps working without exposing the host files. With
`--share-host-netns`, the host's `/etc/hosts`, `/etc/resolv.conf` and (when the
hostname is not customized) `/etc/hostname` are mounted read-only instead. In
both cases the container gets read-only copies of `/etc/localtime` and the host
locale configuration, so the clock and locale stay transparent.

Device access requested with `--device` still follows the host's permissions and
groups; a rootless jail cannot grant access to a device the invoking user cannot
open on the host.

The requested devices are recorded on the container (`distrobox.jail.devices`)
and reconciled with the host on every cold `distrobox enter`: a device that was
unplugged is dropped with a warning so the jail still starts, and a device that
is back is exposed again. The jail is recreated for that, keeping its
filesystem, so changes made inside it survive.

# SECURITY MODEL

The isolation boundary is the Linux user namespace used by the rootless
container manager (rootless podman, or rootless / userns-remapped Docker) plus
the reduced set of mounts. In rootless mode, the container's `root` is a
subordinate UID on the host, so the capabilities granted to the container do not
apply to host-wide resources.

Jails are **not** a virtual machine or a hardened sandbox. In particular:

- `--cap-add ALL` and `seccomp=unconfined` are used instead of `--privileged`,
  because distrobox-init needs to mount `devpts` and set up the container user.
  The difference from `--privileged` is that host devices stay hidden unless
  requested with `--device`.
- SELinux confinement is disabled for the container (`label=disable`) and
  AppArmor is unconfined, mirroring regular distrobox. This keeps host bind
  mounts usable without relabeling your files (`:Z`), at the cost of the extra
  LSM layer.
- The network namespace is isolated by default, so the jail can reach the
  network but not the host's local services, and the host can only reach the
  ports published with `--publish`. Use `--share-host-netns` to put the jail on
  the host network instead, which also makes it reachable on every port it
  listens on.
- Rootful container managers are refused. In rootful mode the container user
  could use sudo to reach real host root, so a rootful jail is not isolation.
  This includes a root login shell and a regular (non-userns-remapped) Docker
  daemon.
- A container escape, a kernel bug in the user namespace, or a device granted
  with `--device` can still expose the host. Do not treat a jail as a guarantee.
- The environment is not part of the boundary. Entering a jail forward the
  invoking process's environment into the container, minus the exclude list
  used by regular distrobox.

# EXAMPLES

Create a jail for the directory you are in, named after it:

	cd ~/project
	distrobox create-jail .
	distrobox enter project

A path given as the only positional argument is mounted at the same absolute
path and gives the jail its name:

	distrobox create-jail ~/src/agent
	distrobox create-jail ./agent

A bare word is only a name, so this creates a jail called `agent` with nothing
mounted, and warns that `./agent` would mount the directory:

	distrobox create-jail agent

Run an agent against a single project directory:

	distrobox create-jail --image alpine:latest --name agent --volume ~/project
	distrobox enter agent

Share the current directory at the same absolute path:

	distrobox create-jail --image alpine:latest --name agent --volume .

Mount a source tree read-only and a work directory read-write:

	distrobox create-jail --image ubuntu:24.04 --name sandbox \
		--volume ~/src:/src:ro --volume ~/work

Share a GPU render node and KVM:

	distrobox create-jail --image fedora:latest --name gpu-agent \
		--volume ~/models --device dri --device kvm

Share an NVIDIA GPU through a container-device-interface (CDI) device (podman,
requires CDI configuration on the host):

	distrobox create-jail --image nvidia/cuda:12.4.0-base --name cuda \
		--device nvidia.com/gpu=all

Use a host-backed home that persists across container recreation:

	distrobox create-jail --image debian:stable --name persistent \
		--home ~/jails/persistent --volume ~/work

Publish a container port on the host (the value is passed to the container
manager as-is, so any syntax it accepts works):

	distrobox create-jail --image python:3-alpine --name web --publish 8080:8000
	distrobox create-jail --image python:3-alpine --name web -p 127.0.0.1:8080:8000/udp

Share the host network instead of publishing ports:

	distrobox create-jail --image alpine:latest --name onhostnet --share-host-netns

Print the generated container-manager command without creating anything:

	distrobox create-jail --dry-run --image alpine:latest --name test \
		--volume ~/project --device dri

Use a manifest entry:

	[agent]
	image=alpine:latest
	jail=true
	volume="/home/user/project"
	device="dri kvm"

# CAVEATS

- `distrobox-host-exec`, `xdg-open`/`flatpak` forwarding and `distrobox-export`
  rely on `/run/host`, which a jail does not mount. They will not work unless you
  expose the paths they need explicitly.
- `-p` is `--publish` in `create-jail`, as in podman. `--pull` only has its long
  form there; on a regular `create`, `-p` is still `--pull`.
- `--additional-flags` is restricted for jails: flags that would undo the
  boundary (`--privileged`, `--volume`/`-v`, `--mount`, `--device`, `--gpus`,
  `--network`, `--pid`, `--ipc`, `--userns`, `--security-opt`, `--env-host`,
  `--pod`, and overrides of `distrobox.*` labels) are rejected. Resource limits
  such as `--memory` and `--pids-limit` remain available.
- `--publish` needs the jail's own network namespace. It is ignored when
  `--share-host-netns` is used, where the jail already listens on the host.
- `--nvidia` is not accepted by `create-jail`. Use `--device` (for example a CDI
  device such as `nvidia.com/gpu=all` with podman) or `--additional-flags` for
  the container manager's own GPU flags.
- `DBX_CONTAINER_CUSTOM_HOME` and `DBX_CONTAINER_HOME_PREFIX` are ignored when
  creating a jail, so configuration cannot silently expose a host home. Pass
  `--home` to opt in.
- `--volume` sources must already exist. `~` is expanded. A value without `:`
  is always a host path, so `--volume folder` mounts `./folder`. In
  `SOURCE:DEST` form, a relative host path must start with `./` or `../`; a
  source without a path prefix (for example `myvol:/data`) is a named volume,
  and a source that contains `/` without starting with `.`, `/` or `~` (for
  example `sub/dir:/data`) is rejected as ambiguous. Mounting the host root
  (`--volume /`) is rejected; mount the directories you need instead.
- A positional argument is a workspace only when it is written as a path:
  `.`, `./dir`, `../dir`, `~/dir` or `/dir`. It is then mounted read-write at
  the same absolute path and the jail is named after the directory. A bare word
  is always a container name, even if a directory of that name exists; in that
  case `create-jail` prints a warning, since the jail will not see the
  directory. Pass `--name` to choose another name. A path that does not exist,
  or that is not a directory, is an error; the host root is refused as a
  workspace. Directory names the container manager rejects (spaces, for
  instance) need an explicit `--name`.
- Jails do not apply CPU, memory or PID limits. Add the container manager's
  limits through `--additional-flags` (for example `--additional-flags
  "--memory 4g --pids-limit 512"`) when running untrusted workloads.
- `distrobox enter` starts in the container HOME when the current host directory
  is not visible inside the jail. When the directory is covered by a `--volume`
  mount, it is mapped to the corresponding destination path. Each entry prints
  a warning listing the jail's exposed host paths, devices, published ports and
  shared namespaces, and calls out sensitive host paths separately.
- `distrobox enter <missing-jail>` offers to create a regular distrobox, not a
  jail. Create the jail explicitly first.
- Device sharing is refused on Docker: rootless Docker cannot expose host
  devices at all, and a userns-remapped daemon only accepts single device nodes
  while the jail aliases are directories. `create-jail --device` fails with a
  clear error instead of a daemon error; use `--share-host-dev-sys` to
  bind-mount the host `/dev` and `/sys`, or create the jail with rootless
  podman. A regular rootful Docker daemon is refused entirely.
- Initful jails (`--init`) work best with rootless podman. Rootless Docker may
  need extra `--additional-flags` to give systemd writable cgroups.

# SEE ALSO

	man distrobox-create
	man distrobox-enter
	man distrobox-assemble

# ENVIRONMENT VARIABLES

	DBX_CONTAINER_ALWAYS_PULL
	DBX_CONTAINER_IMAGE
	DBX_CONTAINER_MANAGER
	DBX_CONTAINER_NAME
	DBX_CONTAINER_HOSTNAME
	DBX_NON_INTERACTIVE
	DBX_SUDO_PROGRAM

`DBX_CONTAINER_CUSTOM_HOME` and `DBX_CONTAINER_HOME_PREFIX` are intentionally
ignored by `create-jail`; see the caveats above.
