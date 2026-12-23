#!/bin/sh
# Clears what a finished Harness-Bench round leaves behind. Scores, transcripts
# and the files each run produced stay, so scorecard.py still works.
#
#   KEEP="goh/harness-bench:TAG ..." bench/harness_bench/clean.sh RUN_ROOT...
#
# With KEEP set, goh benchmark images not named in it are deleted too.
set -eu
engine=$(command -v docker || command -v container)
for root in "$@"; do
  [ -d "$root/tasks" ] || { echo "not a run root: $root" >&2; exit 2; }
done
for root in "$@"; do
  [ ! -d "$root/suite_snapshot" ] || chmod -R u+w "$root/suite_snapshot" # the benchmark makes it read-only
  rm -rf "$root/suite_snapshot" "$root"/tasks/*/provider-trace "$root"/tasks/*/trace/round-*/events.jsonl
done
[ -n "${KEEP:-}" ] || exit 0
"$engine" image list | awk '$1 == "goh/harness-bench" {print $1 ":" $2}' | while read -r image; do
  case " $KEEP " in *" $image "*) ;; *) "$engine" image rm "$image" ;; esac
done
