#!/usr/bin/env bash
# Packages every plugin the way a user receives it and checks the result.
#
#   .github/scripts/ci-build.sh
#
# 1. The marketplace and every plugin pass `claude plugin validate`, and versions agree.
# 2. Every Go module builds, and every prebuilt Go binary under bin/ is executable and
#    still builds from source for the platform it was shipped for.
# 3. In a throwaway HOME, the marketplace is added and every plugin installed; the
#    installed copy must equal the repo. A plugin's own scripts/install-check.sh runs too.
source "$(dirname "$0")/ci-lib.sh"

printf '## Build\n\n| Plugin | Check | Result |\n|---|---|---|\n' >>"$summary"

versions_agree() {
  local name="$1" dir="$2" listed own
  listed="$(jq -r --arg n "$name" '.plugins[] | select(.name==$n) | .version // empty' .claude-plugin/marketplace.json)"
  own="$(manifest_field "$dir" version)" || return 1
  [ -z "$listed" ] || [ "$listed" = "$own" ] || {
    echo "marketplace.json lists $name $listed but plugin.json says $own: bump both together"
    return 1
  }
}

# Rebuilds one shipped Go binary for the GOOS/GOARCH/CGO it was built with, from the
# plugin's go.mod whose module path is the longest prefix of the binary's main package.
rebuild_shipped() {
  local bin="$1" plugin_dir="$2" info pkg goos goarch cgo mod modname moddir="" best=0
  [ -x "$bin" ] || { echo "$bin is not executable: run chmod +x and commit it"; return 1; }
  info="$(go version -m "$bin")"
  pkg="$(awk '$1=="path"{print $2}' <<<"$info")"
  goos="$(awk '$2 ~ /^GOOS=/{sub("GOOS=","",$2); print $2}' <<<"$info")"
  goarch="$(awk '$2 ~ /^GOARCH=/{sub("GOARCH=","",$2); print $2}' <<<"$info")"
  cgo="$(awk '$2 ~ /^CGO_ENABLED=/{sub("CGO_ENABLED=","",$2); print $2}' <<<"$info")"
  while IFS= read -r mod; do
    modname="$(awk '$1=="module"{print $2; exit}' "$mod")"
    case "$pkg" in "$modname" | "$modname"/*)
      [ "${#modname}" -gt "$best" ] && { best="${#modname}"; moddir="$(dirname "$mod")"; } ;;
    esac
  done < <(find_files "$plugin_dir" go.mod)
  [ -n "$moddir" ] || { echo "no go.mod in $plugin_dir provides $pkg, the package $bin was built from"; return 1; }
  (cd "$moddir" && GOOS="$goos" GOARCH="$goarch" CGO_ENABLED="${cgo:-0}" go build -trimpath -o /dev/null "$pkg")
}

run marketplace "claude plugin validate" claude plugin validate .

for dir in "${plugin_dirs[@]}"; do
  name="$(manifest_field "$dir" name)" || exit 1
  run "$name" "claude plugin validate" claude plugin validate "$dir"
  run "$name" "plugin.json and marketplace.json versions agree" versions_agree "$name" "$dir"

  while IFS= read -r mod; do
    d="$(dirname "$mod")"
    run "$name" "go build ${d#"$dir"/}" bash -c 'cd "$1" && go build -o "$(mktemp -d)/" ./...' _ "$d"
  done < <(find_files "$dir" go.mod)

  while IFS= read -r bin; do
    go version -m "$bin" >/dev/null 2>&1 || continue
    run "$name" "rebuild ${bin#"$dir"/} from source" rebuild_shipped "$bin" "$dir"
  done < <(find "$dir" -path '*/bin/*' -type f -not -path '*/node_modules/*' | sort)
done

home="$(mktemp -d)"
trap 'rm -rf "$home"' EXIT
mkt="$(jq -er '.name | strings' .claude-plugin/marketplace.json)" || die ".claude-plugin/marketplace.json has no name"
run marketplace "marketplace add (fresh HOME)" env HOME="$home" CLAUDE_CONFIG_DIR="$home/.claude" claude plugin marketplace add "$repo"

for dir in "${plugin_dirs[@]}"; do
  name="$(manifest_field "$dir" name)" || exit 1
  version="$(manifest_field "$dir" version)" || exit 1
  inst="$home/.claude/plugins/cache/$mkt/$name/$version"
  run "$name" "install $name@$mkt (fresh HOME)" env HOME="$home" CLAUDE_CONFIG_DIR="$home/.claude" claude plugin install "$name@$mkt"
  run "$name" "installed copy equals the repo" diff -rq -x .DS_Store -x __pycache__ -x node_modules "$dir" "$inst"
  if [ -f "$dir/scripts/install-check.sh" ]; then
    run "$name" "scripts/install-check.sh" bash "$dir/scripts/install-check.sh" "$dir"
  fi
done

exit "$failed"
