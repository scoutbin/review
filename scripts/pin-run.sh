#!/bin/sh
# The typical review run that pin.lock describes: the brief and the diff of
# the last commit of this repository. Needs that commit's parent, so check out
# with a depth of at least 2. Run it wrapped by pin, after scripts/build.sh.
#
#   pin enforce scripts/pin-run.sh
set -eu

bin/review --root . HEAD~1..HEAD
bin/review diff --root . HEAD~1..HEAD
