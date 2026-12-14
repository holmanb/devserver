#!/bin/sh
# Install Devserver as a systemd user service.
#
# Builds the devserver binary (if not already installed), installs it to
# ~/bin/devserver, copies the user unit to ~/.config/systemd/user/, then
# enables and (re)starts the service. The daemon listens on port 8000.
#
# The daemon runs snapcraft and spread, so both must be on the PATH of the
# shell that runs this script. The script fails if either is missing, and
# writes its PATH into the unit so the service can find them too.
#
# Usage:
#   systemd/install.sh            # build and install from this repo
#   systemd/install.sh --dest-dir <dir>   # copy files into <dir> instead of
#                                         # installing (for packaging)
#
# Environment overrides:
#   DEVSERVER_BIN   existing binary to install instead of building (e.g. a
#                   downloaded release tarball)
#   DEST_DIR        same as --dest-dir
#   BIN_DIR         binary destination (default: ~/bin)
#   UNIT_DIR        unit destination (default: ~/.config/systemd/user)
#   HTTP_ADDR       address for --http (default: :8000)
set -e

SCRIPT_DIR=$(CDPATH='' cd -- "$(dirname -- "$0")" && pwd)
REPO_DIR=$(CDPATH='' cd -- "$SCRIPT_DIR/.." && pwd)

BIN_NAME=devserver
SERVICE_NAME=${BIN_NAME}.service
HTTP_ADDR=${HTTP_ADDR:-:8000}

# Tools the daemon runs by name, one per line as name|install hint. The hint
# is shown in the error message when the tool is missing. The list is read a
# line at a time so that hints may contain spaces.
REQUIRED_TOOLS='snapcraft|snap install snapcraft --classic
spread|go install github.com/canonical/spread/cmd/spread@latest'

die() {
	echo "install: $*" >&2
	exit 1
}

usage() {
	echo "usage: $0 [--dest-dir <dir>]" >&2
	exit 2
}

DEST_DIR=${DEST_DIR:-}
while [ $# -gt 0 ]; do
	case "$1" in
	--dest-dir)
		[ $# -ge 2 ] || usage
		DEST_DIR=$2
		shift 2
		;;
	*)
		usage
		;;
	esac
done

# Check for the tools the daemon runs. This is skipped in staging mode
# (--dest-dir): the build host is not the machine the service will run on.
if [ -z "$DEST_DIR" ]; then
	missing=
	tool_paths=
	while IFS= read -r entry; do
		tool=${entry%%|*}
		hint=${entry#*|}
		if tool_path=$(command -v -- "$tool"); then
			tool_paths="$tool_paths
  $tool: $tool_path"
		else
			missing="$missing
  $tool (install with: $hint)"
		fi
	done <<EOF
$REQUIRED_TOOLS
EOF
	[ -z "$missing" ] || die "required tools not found on PATH:$missing

Install them, then re-run this script from a shell where they are on PATH."
fi

# Locate or build the binary.
if [ -n "$DEVSERVER_BIN" ]; then
	[ -f "$DEVSERVER_BIN" ] || die "DEVSERVER_BIN not found: $DEVSERVER_BIN"
	SRC_BIN=$DEVSERVER_BIN
elif [ -f "$REPO_DIR/cmd/$BIN_NAME/$BIN_NAME" ]; then
	SRC_BIN=$REPO_DIR/cmd/$BIN_NAME/$BIN_NAME
else
	command -v go >/dev/null 2>&1 || die "go not found; build the binary first or set DEVSERVER_BIN"
	echo "Building $BIN_NAME..."
	(cd "$REPO_DIR" && go build -trimpath -o "cmd/$BIN_NAME/$BIN_NAME" "./cmd/$BIN_NAME")
	SRC_BIN=$REPO_DIR/cmd/$BIN_NAME/$BIN_NAME
fi

if [ -n "$DEST_DIR" ]; then
	# Staging mode for packaging: copy files into DEST_DIR and do nothing else.
	BIN_DIR=$DEST_DIR/bin
	UNIT_DIR=$DEST_DIR/.config/systemd/user
else
	[ -n "$HOME" ] || die "HOME is not set"
	BIN_DIR=${BIN_DIR:-$HOME/bin}
	UNIT_DIR=${UNIT_DIR:-$HOME/.config/systemd/user}
fi

mkdir -p "$BIN_DIR" "$UNIT_DIR"

# Install the binary.
install -m 0755 "$SRC_BIN" "$BIN_DIR/$BIN_NAME"

# Install the unit, substituting the HTTP address so the port can be changed
# without editing the unit by hand.
sed "s|--http :8000|--http $HTTP_ADDR|" \
	"$SCRIPT_DIR/user/$SERVICE_NAME" > "$UNIT_DIR/$SERVICE_NAME"

if [ -n "$DEST_DIR" ]; then
	echo "Staged files under $DEST_DIR:"
	ls -l "$BIN_DIR/$BIN_NAME" "$UNIT_DIR/$SERVICE_NAME"
	exit 0
fi

# A user service does not read ~/.profile, so the PATH the tools were found
# on is written into the unit. The value is quoted: an unquoted PATH with a
# space in it does not parse. Inside the quotes systemd treats backslash as
# an escape character, so backslashes and double quotes in the PATH are
# escaped. The new line comes from a file so that sed inserts it verbatim.
unit_path=$UNIT_DIR/$SERVICE_NAME
path_line=$(mktemp)
trap 'rm -f "$path_line"' EXIT
escaped_path=$(printf '%s' "$PATH" | sed -e 's/\\/\\\\/g' -e 's/"/\\"/g')
printf 'Environment="PATH=%s"\n' "$escaped_path" > "$path_line"
sed -i -e "/^Environment=\"PATH=.*\"\$/{
r $path_line
d
}" "$unit_path"
grep -qxF -f "$path_line" "$unit_path" ||
	die "cannot set PATH in $unit_path"

# Enable and (re)start the service. A restart is needed, not just a start:
# an already-running daemon keeps the environment it was started with.
if ! systemctl --user daemon-reload; then
	die "cannot reach the systemd user manager; log in properly (not over plain ssh) and re-run, or start the service manually: systemctl --user enable --now $SERVICE_NAME"
fi
systemctl --user enable "$SERVICE_NAME"
systemctl --user restart "$SERVICE_NAME"

echo "Installed $BIN_NAME to $BIN_DIR and enabled $SERVICE_NAME."
echo "The daemon will run these tools:"
echo "$tool_paths"
echo "The daemon is listening on $HTTP_ADDR (logs: journalctl --user -u $SERVICE_NAME)."
