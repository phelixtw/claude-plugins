#!/usr/bin/env bash
# Runs every test suite of every plugin listed in .claude-plugin/marketplace.json.
# A plugin with no suite fails the run, so a new plugin cannot ship unguarded.
#
#   .github/scripts/ci-test.sh
#
# Suites found per plugin: each Go module (go vet + go test), each package.json with a
# "test" script (npm ci + npm test), and mod tests in tests/*.test.ts (claude plugin test).
source "$(dirname "$0")/ci-lib.sh"

printf '## Test\n\n| Plugin | Suite | Result |\n|---|---|---|\n' >>"$summary"

for dir in "${plugin_dirs[@]}"; do
  plugin="$(manifest_field "$dir" name)" || exit 1
  suites=0

  while IFS= read -r mod; do
    d="$(dirname "$mod")"
    run "$plugin" "go test ${d#"$dir"/}" bash -c 'cd "$1" && go vet ./... && go test ./...' _ "$d"
    suites=$((suites + 1))
  done < <(find_files "$dir" go.mod)

  while IFS= read -r pkg; do
    has_test="$(jq -r '.scripts.test // empty | strings' "$pkg")" || {
      run "$plugin" "parse ${pkg#"$dir"/}" false
      continue
    }
    [ -n "$has_test" ] || continue
    d="$(dirname "$pkg")"
    run "$plugin" "npm test ${d#"$dir"/}" bash -c 'cd "$1" && npm ci --no-audit --no-fund && npm test' _ "$d"
    suites=$((suites + 1))
  done < <(find_files "$dir" package.json)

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
