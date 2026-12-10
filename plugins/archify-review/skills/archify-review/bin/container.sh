# Sourced by the archify and review-kit launchers: the report tools run in a container, under
# Podman or Docker. The image is the one a machine deployed itself (localhost/archify-review:current),
# else the public image of this plugin's version, which the first run pulls. An image reference in
# ~/.config/archify-review/image overrides both: a user rolling back writes the previous version's image there.
# ARCHIFY_NO_CONTAINER=1 is the tests' switch: it runs the checkout's tools on the host.
# shellcheck shell=sh disable=SC2154 # $here is the sourcing launcher's bin directory
local_image=localhost/archify-review:current
public_image=ghcr.io/phelixtw/archify-review

container_engine() {
  for name in podman docker; do
    if command -v "$name" >/dev/null 2>&1; then echo "$name"; return 0; fi
    for d in /opt/homebrew/bin /usr/local/bin /Applications/Docker.app/Contents/Resources/bin; do
      if [ -x "$d/$name" ]; then echo "$d/$name"; return 0; fi
    done
  done
  return 1
}

# container_ok is false only for the tests' switch; anything else either runs in a container or stops.
container_ok() {
  [ "${ARCHIFY_NO_CONTAINER:-}" != 1 ] || return 1
  engine=$(container_engine) || {
    echo "archify-review runs its report tools in a container, and neither Podman nor Docker is installed." >&2
    echo "Install one, then retry: Podman (brew install podman; podman machine init; podman machine start)" >&2
    echo "or Docker Desktop (https://www.docker.com/products/docker-desktop/)." >&2
    exit 1
  }
  version=$(sed -n 's/.*"version": *"\([^"]*\)".*/\1/p' "$here/../../../.claude-plugin/plugin.json" 2>/dev/null | head -n 1)
  pin=$(cat "$HOME/.config/archify-review/image" 2>/dev/null | tr -d '[:space:]')
  if [ -n "$pin" ]; then
    image=$pin
  elif have=$("$engine" image inspect --format '{{index .Labels "archify-review.version"}}' "$local_image" 2>/dev/null); then
    image=$local_image
    [ "$have" = "$version" ] || echo "archify-review: using the deployed image $have; this plugin is $version" >&2
  elif "$engine" info >/dev/null 2>&1; then
    image="$public_image:$version"
  else
    echo "archify-review: $engine is installed but not running. Start it, then retry:" >&2
    echo "podman machine start (Podman), or open Docker Desktop (Docker)." >&2
    exit 1
  fi
}

# container_run <archify|review-kit> <args>: the host's paths stay valid inside, since $HOME, TMPDIR
# and a working directory outside $HOME are mounted at their own paths.
container_run() {
  set -- "$image" "$@"
  cwd=$(pwd -P)
  tz=$(readlink /etc/localtime 2>/dev/null | sed 's|.*zoneinfo/||')
  [ -n "${CRG_DATA_DIR:-}" ] && set -- -e CRG_DATA_DIR="$CRG_DATA_DIR" "$@"
  [ -n "${ARCHIFY_REVIEW_HOME:-}" ] && set -- -e ARCHIFY_REVIEW_HOME="$ARCHIFY_REVIEW_HOME" "$@"
  case "$cwd/" in "$HOME/"*) ;; *) set -- -v "$cwd:$cwd" "$@" ;; esac
  [ -n "${TMPDIR:-}" ] && [ -d "$TMPDIR" ] && set -- -v "${TMPDIR%/}:${TMPDIR%/}" -e TMPDIR="$TMPDIR" "$@"
  # On Linux the files a container writes into $HOME must stay the caller's. Rootless Podman maps the
  # caller with keep-id; rootful Docker needs --user; rootless Docker already maps root to the caller.
  # (On macOS the VM's file sharing maps every write to the Mac user.)
  if [ "$(uname -s)" = Linux ]; then
    case "$engine" in
      *podman) set -- --userns=keep-id "$@" ;;
      *) "$engine" info --format '{{.SecurityOptions}}' 2>/dev/null | grep -q rootless ||
        set -- --user "$(id -u):$(id -g)" "$@" ;;
    esac
  fi
  exec "$engine" run --rm -i -v "$HOME:$HOME" -w "$cwd" -e HOME="$HOME" -e TZ="$tz" "$@"
}
