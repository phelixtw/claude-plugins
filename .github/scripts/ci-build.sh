#!/usr/bin/env bash
# Packages every plugin the way a user receives it and checks the result.
#
#   .github/scripts/ci-build.sh
#
# 1. The marketplace and every plugin pass `claude plugin validate`, and versions agree.
# 2. Every Go module builds, and every prebuilt Go binary under bin/ still builds from
#    source for the platform it was shipped for.
# 3. In a throwaway HOME, the marketplace is added and every plugin installed; the
#    installed copy must equal the repo. A plugin's own scripts/install-check.sh runs too.
set -uo pipefail
repo="$(git rev-parse --show-toplevel)"
cd "$repo"
summary="${GITHUB_STEP_SUMMARY:-/dev/null}"
failed=0

printf '## Build\n\n| Plugin | Check | Result |\n|---|---|---|\n' >>"$summary"

run() {
  local plugin="$1" check="$2" result=pass
  shift 2
  echo "::group::$plugin: $check"
  if ! "$@"; then result=FAIL; failed=1; fi
  echo "::endgroup::"
  [ "$result" = pass ] || echo "::error title=$plugin::$check failed. Run it locally to see why: $*"
  printf '| %s | %s | %s |\n' "$plugin" "$check" "$result" >>"$summary"
}

versions_agree() {
  local name="$1" dir="$2" listed own
  listed="$(jq -r --arg n "$name" '.plugins[] | select(.name==$n) | .version // empty' .claude-plugin/marketplace.json)"
  own="$(jq -r .version "$dir/.claude-plugin/plugin.json")"
  [ -z "$listed" ] || [ "$listed" = "$own" ] || {
    echo "marketplace.json lists $name $listed but plugin.json says $own: bump both together"
    return 1
  }
}

# Rebuilds one shipped Go binary for the GOOS/GOARCH/CGO it was built with.
rebuild_shipped() {
  local bin="$1" info pkg goos goarch cgo moddir modname
  info="$(go version -m "$bin")"
  pkg="$(awk '$1=="path"{print $2}' <<<"$info")"
  goos="$(awk '$2 ~ /^GOOS=/{sub("GOOS=","",$2); print $2}' <<<"$info")"
  goarch="$(awk '$2 ~ /^GOARCH=/{sub("GOARCH=","",$2); print $2}' <<<"$info")"
  cgo="$(awk '$2 ~ /^CGO_ENABLED=/{sub("CGO_ENABLED=","",$2); print $2}' <<<"$info")"
  while IFS= read -r mod; do
    modname="$(awk '$1=="module"{print $2; exit}' "$mod")"
    case "$pkg" in "$modname" | "$modname"/*) moddir="$(dirname "$mod")" ;; esac
  done < <(find "$(dirname "$bin")/.." -name go.mod -not -path '*/node_modules/*')
  [ -n "${moddir:-}" ] || { echo "no go.mod in this plugin provides $pkg, the package $bin was built from"; return 1; }
  (cd "$moddir" && GOOS="$goos" GOARCH="$goarch" CGO_ENABLED="${cgo:-0}" go build -trimpath -o /dev/null "$pkg")
}

run marketplace "claude plugin validate" claude plugin validate .

for src in $(jq -r '.plugins[].source' .claude-plugin/marketplace.json); do
  dir="${src#./}"
  name="$(jq -r .name "$dir/.claude-plugin/plugin.json")"
  run "$name" "claude plugin validate" claude plugin validate "$dir"
  run "$name" "plugin.json and marketplace.json versions agree" versions_agree "$name" "$dir"

  while IFS= read -r mod; do
    d="$(dirname "$mod")"
    run "$name" "go build ${d#"$dir"/}" bash -c "cd '$d' && go build -o \"$(mktemp -d)/\" ./..."
  done < <(find "$dir" -name go.mod -not -path '*/node_modules/*' | sort)

  while IFS= read -r bin; do
    go version -m "$bin" >/dev/null 2>&1 || continue
    run "$name" "rebuild ${bin#"$dir"/} from source" rebuild_shipped "$bin"
  done < <(find "$dir" -path '*/bin/*' -type f -perm -u+x | sort)
done

home="$(mktemp -d)"
trap 'rm -rf "$home"' EXIT
mkt="$(jq -r .name .claude-plugin/marketplace.json)"
run marketplace "marketplace add (fresh HOME)" env HOME="$home" CLAUDE_CONFIG_DIR="$home/.claude" claude plugin marketplace add "$repo"

for src in $(jq -r '.plugins[].source' .claude-plugin/marketplace.json); do
  dir="${src#./}"
  name="$(jq -r .name "$dir/.claude-plugin/plugin.json")"
  version="$(jq -r .version "$dir/.claude-plugin/plugin.json")"
  inst="$home/.claude/plugins/cache/$mkt/$name/$version"
  run "$name" "install $name@$mkt (fresh HOME)" env HOME="$home" CLAUDE_CONFIG_DIR="$home/.claude" claude plugin install "$name@$mkt"
  run "$name" "installed copy equals the repo" diff -rq -x .DS_Store -x __pycache__ -x node_modules "$dir" "$inst"
  if [ -x "$dir/scripts/install-check.sh" ]; then
    run "$name" "scripts/install-check.sh" "$dir/scripts/install-check.sh" "$dir"
  fi
done

exit "$failed"
