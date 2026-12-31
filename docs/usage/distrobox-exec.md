<!-- markdownlint-disable MD010 MD036 -->
# NAME

	distrobox exec

# DESCRIPTION

`distrobox exec` runs a one-shot command inside an existing distrobox.

Unlike `distrobox enter`, it never creates a distrobox and never falls back to
a login shell: the container must already exist and a command is required.
If the container is stopped, `exec` starts it and waits for setup to complete
unless `--no-start` is given. Container startup output and progress go to
stderr, so stdout carries only the command's output.

The command runs without a TTY by default; pass `--tty` when the command needs
a pseudo-terminal. Once the container is ready, `exec` replaces itself with the
container manager's `exec` process, so stdio, signals and the command's exit
status pass through unchanged.

`exec` uses the same container environment as `enter`: the filtered host
environment, `PATH` handling, XDG variables, `CONTAINER_ID`, `DISTROBOX_PATH`
and working directory mapping from the host current directory.

# SYNOPSIS

**distrobox exec**

	--name/-n:		name for the distrobox
	--tty/-t:		allocate a tty for the command
	--no-start:		fail if the distrobox is not running instead of starting it
	--workdir/-w:		working directory inside the container
	--no-workdir:		always run the command from container's home directory
	--clean-path/-c:	reset PATH inside the container to FHS standard
	--additional-flags/-a:	additional flags to pass to the container manager command
	--dry-run/-d:		only print the container manager command generated
	--root/-r:		launch podman/docker/lilipod with root privileges. Note that if you need root this is the preferred
				way over "sudo distrobox" (note: if using a program other than 'sudo' for root privileges is necessary,
				specify it through the DBX_SUDO_PROGRAM env variable, or 'distrobox_sudo_program' config variable)
	--verbose/-v:		show more verbosity
	--version/-V:		show version

# EXAMPLES

Run a command in an existing distrobox

	distrobox exec my-distrobox -- echo hello

Run a command using `--name` and without a TTY

	distrobox exec --name my-distrobox -- sh -c 'uname -a'

Run an interactive command with a TTY

	distrobox exec my-distrobox --tty -- bash

Fail instead of starting a stopped distrobox

	distrobox exec my-distrobox --no-start -- true

Run a command in a specific working directory

	distrobox exec my-distrobox --workdir /work -- ls -la

Use additional podman/docker/lilipod flags

	distrobox exec --additional-flags "--env MY_VAR=value" --name test -- printenv MY_VAR

# ENVIRONMENT VARIABLES

	DBX_CONTAINER_NAME
	DBX_CONTAINER_MANAGER
	DBX_SKIP_WORKDIR
	DBX_SUDO_PROGRAM

# SEE ALSO

	man distrobox-enter
