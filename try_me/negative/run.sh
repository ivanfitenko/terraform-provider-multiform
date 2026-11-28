#!/usr/bin/env bash
# Error-path checks: every case in this directory is a small tree that
# multiform must REJECT with a specific diagnostic. Exits non-zero if a case
# is accepted or fails with a different message.
#
# Needs the same setup as the rest of try_me: a ../multiform binary (symlink or
# copy) and, for the one case that gets as far as planning, the providers
# installable (see ../README.md / TF_CLI_CONFIG_FILE).
set -u
cd "$(dirname "$0")"
MF=$(cd .. && pwd)/multiform
[ -x "$MF" ] || { echo "missing ../multiform - symlink or copy the built binary there"; exit 2; }

fail=0

# expect <case> <needle> <subcommand> [args...]
# runs the subcommand in <case>; it must fail and print <needle>
expect() {
  local dir=$1 needle=$2 out rc
  shift 2
  out=$(cd "$dir" && "$MF" "$@" -no-color 2>&1)
  rc=$?
  if [ $rc -ne 0 ] && grep -qF -- "$needle" <<<"$out"; then
    echo "ok   $dir: $needle"
  else
    echo "FAIL $dir: wanted a failure containing '$needle' (rc=$rc)"
    sed 's/^/     | /' <<<"$out" | head -15
    fail=1
  fi
}

# TEST: literal provider settings that differ are caught while loading
expect provider_conflict "Conflicting provider configuration" init -includes=a -includes=b

# TEST: same text, values only differ per directory's tfvars: init can't tell
# (known limitation), plan evaluates both and must reject
(cd provider_conflict_var && "$MF" init -no-color -includes=a -includes=b >/dev/null 2>&1)
expect provider_conflict_var "Conflicting provider configuration" plan -includes=a -includes=b

# TEST: outputs of the same name with different values
expect output_conflict "Conflicting output definition" init -includes=a -includes=b

# TEST: required_providers must match exactly, constraints are not merged
expect required_providers_conflict "Conflicting required providers configuration" init -includes=a -includes=b

# TEST: resources are never deduplicated
expect duplicate_resource 'Duplicate resource "null_resource" configuration' init -includes=a -includes=b

# TEST: an included directory that does not exist
expect state_flags "Failed to read included directory" init -includes=nope

# TEST: reading folded states while never writing them (and the reverse)
expect state_flags "preferred_state and use_states are inconsistent" init -includes=a -use-states=global -preferred-state=local
expect state_flags "preferred_state and use_states are inconsistent" init -includes=a -use-states=local -preferred-state=global

[ $fail -eq 0 ] && echo "all negative cases rejected as expected"
exit $fail
