#!/usr/bin/env bash
# Regression walk-through for sample1/2/3 with assertions (compare run.sh,
# which only shows the flags). Starts by DELETING all runtime artifacts of
# this tree (.terraform, lock files, tfstate, saved plans) so every run is
# from scratch; only random/null/external resources are involved.
#
# Needs a ./multiform binary (symlink or copy), jq and sh (data "external"),
# and the providers installable (see ../README.md / TF_CLI_CONFIG_FILE).
set -u
cd "$(dirname "$0")"
[ -x ./multiform ] || { echo "missing ./multiform - symlink or copy the built binary here"; exit 2; }

INC=(-includes=sample1 -includes=sample2 -includes=sample3)
STATES=(-use-states=global_and_local -preferred-state=local)
fail=0
OUT=
RC=0

run() { OUT=$("$@" 2>&1); RC=$?; }

# step <description> <condition...> - the condition is evaluated, not run
step() {
  local desc=$1
  shift
  if "$@"; then echo "ok   $desc"; else echo "FAIL $desc"; fail=1; sed 's/^/     | /' <<<"$OUT" | tail -15; fi
}
rc_is()   { [ "$RC" -eq "$1" ]; }
has()     { grep -qF -- "$1" <<<"$OUT"; }
hasnt()   { ! grep -qF -- "$1" <<<"$OUT"; }
file_has()  { grep -qF -- "$2" "$1"; }
file_hasnt() { ! grep -qF -- "$2" "$1"; }

rm -rf .terraform .terraform.lock.hcl *.tfstate* *.plan sample*/.terraform sample*/.terraform.lock.hcl sample*/terraform.tfstate*

# TEST: every sample is independently applicable (sample1 first: 2 and 3 read it)
for d in sample1 sample2 sample3; do
  (cd $d && ../multiform init -no-color >/dev/null 2>&1)
  OUT=$(cd $d && ../multiform apply -auto-approve -no-color 2>&1); RC=$?
  step "standalone apply of $d" rc_is 0
  eval "OUT_$d=\$OUT"
done
OUT=$OUT_sample1; step "sample1: terraform.tfvars.json is read" has 'sample1_prefixed_id = "s1-'
OUT=$OUT_sample2; step "sample2: own tfvars value wins over sample3's" has 'sample2_duplicate_value = "sample2-own-value"'
OUT=$OUT_sample3; step "sample3: local module output and shared data source" has 'sample3_module_message = "hello from the module"'
step "sample3: data source dedup target resolves" has 'sample3_shared_hello = "world"'

# TEST: folding adopts the three standalone states and finds nothing to do
run ./multiform init -no-color "${INC[@]}"
step "folded init" rc_is 0
run ./multiform plan -no-color -detailed-exitcode "${STATES[@]}" "${INC[@]}"
step "folded plan: no changes" rc_is 0
step "folded plan: says so" has "No changes."
step "folded plan: one shared data source, not two" has "data.external.shared_hello: Reading..."
step "folded plan: module instance adopted from sample3's state" has "module.greeter.null_resource.greet: Refreshing state"

# TEST: -var on the namespaced name beats the directory's own tfvars, and only
# touches that directory's variable
run ./multiform plan -no-color -detailed-exitcode "${STATES[@]}" "${INC[@]}" -var=sample2_duplicate=cli-value
step "-var on a namespaced variable: plan has changes" rc_is 2
step "-var on a namespaced variable: new value is used" has 'cli-value'
step "-var on a namespaced variable: sample3's value untouched" hasnt 'sample3_duplicate_value'

# TEST: plan -out / show / apply of a folded plan, then where the state landed
run ./multiform plan -no-color "${STATES[@]}" "${INC[@]}" -var=sample2_duplicate=cli-value -out=check.plan
step "plan -out" rc_is 0
run ./multiform show -no-color "${STATES[@]}" "${INC[@]}" check.plan
step "show of a folded plan" has 'cli-value'
run ./multiform apply -no-color "${STATES[@]}" "${INC[@]}" check.plan
step "apply of a folded plan" rc_is 0
step "state split: sample2's own state got the new value" file_has sample2/terraform.tfstate cli-value
step "state split: sample3's own state did not" file_hasnt sample3/terraform.tfstate cli-value
step "state split: module instance stays in sample3's state" file_has sample3/terraform.tfstate '"module": "module.greeter"'
step "state split: module instance is not in sample1's state" file_hasnt sample1/terraform.tfstate module.greeter
step "global state has both" file_has common_terraform.tfstate cli-value
step "global state has the module instance" file_has common_terraform.tfstate '"module": "module.greeter"'

# TEST: going back to the directory's own value converges again
run ./multiform apply -no-color -auto-approve "${STATES[@]}" "${INC[@]}"
step "apply without -var" rc_is 0
run ./multiform plan -no-color -detailed-exitcode "${STATES[@]}" "${INC[@]}"
step "plan after converging: no changes" rc_is 0

[ $fail -eq 0 ] && echo "all checks passed"
exit $fail
