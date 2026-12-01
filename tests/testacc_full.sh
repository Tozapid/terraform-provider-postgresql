#!/bin/bash
set -e

log() {
  echo "####################"
  echo "## ->  $1 "
  echo "####################"
}

setup() {
    "$(pwd)"/tests/testacc_setup.sh
}

run() {
  "$(pwd)"/tests/gotest.sh -count=1 ./postgresql -timeout 120m

  # keep the return value for the scripts to fail and clean properly
  return $?
}

cleanup() {
    "$(pwd)"/tests/testacc_cleanup.sh
}

run_suite() {
    suite=${1?}
    log "setup ($1)" && setup
    source "./tests/switch_$suite.sh"
    log "run ($1)" && run || (log "cleanup" && cleanup && exit 1)
    log "cleanup ($1)" && cleanup
}

# TESTACC_SUITES picks the suites ("superuser", "rds"); CI runs each in its
# own job.
for suite in ${TESTACC_SUITES:-superuser rds}; do
  run_suite "$suite"
done
