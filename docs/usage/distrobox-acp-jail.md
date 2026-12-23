<!-- markdownlint-disable MD010 MD036 -->
# NAME

	distrobox acp-jail

# DESCRIPTION

`distrobox acp-jail` runs an [Agent Client Protocol](https://agentclientprotocol.com)
(ACP) agent inside an existing jail created with `distrobox create-jail`.

The jail is selected by matching the name of the current directory to the
container name, or explicitly with `--name`. The jail must exist, must be a
jail, and must expose the current directory at the same absolute path through a
`--volume` mount, because ACP clients send absolute host paths.

Everything after the options is executed inside the jail as the agent command.
The command runs without a TTY and with stdio attached, and container startup
output is written to stderr, so stdout carries only the ACP stream. Once the
container is ready, `acp-jail` replaces itself with the container manager's
`exec` process, so signals and the agent's exit status pass through unchanged.

The jail must already have the ACP agent installed and available on `PATH`.
`acp-jail` does not install packages or provision the agent; install it when
creating the jail (for example with `--additional-packages`) or inside the
container beforehand.

`acp-jail` is a transport between the ACP client and the agent's ACP bridge. It
forwards the environment of the process that invoked it into the jail, minus
the exclude list used by `distrobox enter`. For an ACP client that inherits its
own environment, that means the agent sees the client's variables, including
any secrets. The ACP client owns the agent's environment: configure a sanitized
per-agent environment there if the agent should not receive them.

# SYNOPSIS

**distrobox acp-jail**

	--name/-n:	name of the jail to use		default: name of the current directory
	--help/-h:	show this message
	--verbose/-v:	show more verbosity
	--version/-V:	show version

# EXAMPLES

Launch an ACP agent in the jail named after the current directory:

	distrobox acp-jail vibe-acp

Launch an ACP agent in a specific jail:

	distrobox acp-jail --name myacpjail vibe-acp

Pass flags to the agent after the bare `--` separator:

	distrobox acp-jail --name myacpjail -- vibe-acp --flag

Create a jail that can be used from a project directory, then launch the agent
from inside that directory:

  cd ~/myproject
	distrobox create-jail --image alpine:latest .
	cd ~/myproject
	distrobox acp-jail vibe-acp

# CAVEATS

- The jail must already exist and already have the ACP agent command installed
  and available on its `PATH`. `acp-jail` does not install the agent, never
  creates a container and never falls back to a regular distrobox.
- The jail must have the `distrobox.jail` label. Regular containers are
  rejected.
- The current host directory must be covered by one of the jail's `--volume`
  mounts at the same absolute path inside the jail. A directory that is not
  exposed, or that is exposed at a different path, is rejected instead of
  silently starting in the container HOME or handing the agent unreachable
  host paths.
- The agent inherits the environment of the ACP client that launched
  `acp-jail` (minus the `distrobox enter` exclude list). Sanitize the per-agent
  environment in the ACP client if the agent must not receive the client's
  variables or secrets.
- `acp-jail` is rootless-only, like `create-jail`. A rootful container manager
  is not a security boundary for jails, so `acp-jail` refuses one. It also
  refuses containers whose inspect data exposes the host home or host root,
  bind-mounts the host `/dev` or `/sys`, or shares a host namespace, even if
  they carry the `distrobox.jail` label.

# SEE ALSO

	man distrobox-create-jail
	man distrobox-enter

# ENVIRONMENT VARIABLES

	DBX_CONTAINER_MANAGER
	DBX_SUDO_PROGRAM
