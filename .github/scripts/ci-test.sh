#!/usr/bin/env bash
# Runs every test suite of every plugin listed in .claude-plugin/marketplace.json.
# A plugin with no suite fails the run, so a new plugin cannot ship unguarded.
#
#   .github/scripts/ci-test.sh
#
# Suites found per plugin: each Go module (go vet + go test), each package.json with a
# "test" script (npm ci + npm test), and mod tests in tests/*.test.ts (claude plugin test).
set -uo pipefail
cd "$(git rev-parse --show-toplevel)"
summary="${GITHUB_STEP_SUMMARY:-/dev/null}"
failed=0

printf '## Test\n\n| Plugin | Suite | Result |\n|---|---|---|\n' >>"$summary"

run() {
  local plugin="$1" suite="$2" result=pass
  shift 2
  echo "::group::$plugin: $suite"
  if ! "$@"; then result=FAIL; failed=1; fi
  echo "::endgroup::"
  [ "$result" = pass ] || echo "::error title=$plugin::$suite failed. Run it locally to see why: $*"
  printf '| %s | `%s` | %s |\n' "$plugin" "$suite" "$result" >>"$summary"
}

for src in $(jq -r '.plugins[].source' .claude-plugin/marketplace.json); do
  dir="${src#./}"
  plugin="$(jq -r .name "$dir/.claude-plugin/plugin.json")"
  suites=0

  while IFS= read -r mod; do
    d="$(dirname "$mod")"
    run "$plugin" "go test ${d#"$dir"/}" bash -c "cd '$d' && go vet ./... && go test ./..."
    suites=$((suites + 1))
  done < <(find "$dir" -name go.mod -not -path '*/node_modules/*' | sort)

  while IFS= read -r pkg; do
    jq -e '.scripts.test' "$pkg" >/dev/null || continue
    d="$(dirname "$pkg")"
    run "$plugin" "npm test ${d#"$dir"/}" bash -c "cd '$d' && npm ci --no-audit --no-fund && npm test"
    suites=$((suites + 1))
  done < <(find "$dir" -name package.json -not -path '*/node_modules/*' | sort)

  if compgen -G "$dir/tests/*.test.ts" >/dev/null; then
    run "$plugin" "claude plugin test" claude plugin test "$dir"
    suites=$((suites + 1))
  fi

  if [ "$suites" -eq 0 ]; then
    echo "::error title=$plugin::no automated tests found in $dir. Add Go tests, a package.json \"test\" script, or mod tests in tests/*.test.ts."
    printf '| %s | (none) | FAIL: no tests |\n' "$plugin" >>"$summary"
    failed=1
  fi
done

exit "$failed"
