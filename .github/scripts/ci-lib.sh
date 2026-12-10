# Shared by ci-test.sh and ci-build.sh. Source it; do not run it.
set -uo pipefail
repo="$(git rev-parse --show-toplevel)"
cd "$repo"
summary="${GITHUB_STEP_SUMMARY:-/dev/null}"
failed=0

die() { echo "::error::$*"; exit 1; }

# run <plugin> <label> <command...>: runs one check, records pass/FAIL in the job summary.
run() {
  local plugin="$1" label="$2" result=pass
  shift 2
  echo "::group::$plugin: $label"
  if ! "$@"; then result=FAIL; failed=1; fi
  echo "::endgroup::"
  [ "$result" = pass ] || echo "::error title=$plugin::$label failed. Run it locally to see why: $*"
  printf '| %s | %s | %s |\n' "$plugin" "$label" "$result" >>"$summary"
}

# Plugin directories listed in the marketplace, relative to the repo. Only local
# "./..." sources are tested here; any other source kind fails the run.
# (No mapfile: macOS ships bash 3.2.)
sources="$(jq -er '.plugins[].source' .claude-plugin/marketplace.json)" ||
  die ".claude-plugin/marketplace.json is not valid JSON or has no plugins[].source"
plugin_dirs=()
while IFS= read -r line; do plugin_dirs+=("$line"); done <<<"$sources"
[ "${#plugin_dirs[@]}" -gt 0 ] || die ".claude-plugin/marketplace.json lists no plugins"
for i in "${!plugin_dirs[@]}"; do
  src="${plugin_dirs[$i]}"
  case "$src" in ./*) plugin_dirs[$i]="${src#./}" ;; *) die "plugin source '$src' is not a local ./ path; CI only knows how to test local plugins" ;; esac
  [ -f "${plugin_dirs[$i]}/.claude-plugin/plugin.json" ] || die "${plugin_dirs[$i]}/.claude-plugin/plugin.json is missing"
done

# manifest_field <plugin dir> <field>: a required string from the plugin's plugin.json.
manifest_field() {
  jq -er --arg f "$2" '.[$f] | strings' "$1/.claude-plugin/plugin.json" ||
    die "$1/.claude-plugin/plugin.json has no string \"$2\""
}

# find_files <dir> <name>: matching files outside node_modules, sorted.
find_files() { find "$1" -name "$2" -not -path '*/node_modules/*' | sort; }
