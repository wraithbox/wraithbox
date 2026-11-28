#!/bin/sh
# One install attempt: x33 installs from <ipsw> into a new bundle
# <bundle>, while /usr/bin/log records the Virtualization and restore
# messages (the full log stays in <log dir>, out of the branch). Then
# tss.sh keeps the signing server's answers in <results dir>.
# Usage: run-case.sh <x33 binary> <case name> <ipsw> <bundle> <results dir> <log dir> [--stop-at <f>]
set -u
here=$(cd "$(dirname "$0")" && pwd)
x33=$1 name=$2 ipsw=$3 bundle=$4 res=$5 logs=$6
shift 6
mkdir -p "$res" "$logs"
/usr/bin/log stream --style ndjson --level info --predicate \
  'subsystem BEGINSWITH "com.apple.Virtualization" OR process BEGINSWITH "com.apple.Virtualization" OR subsystem CONTAINS "restore" OR eventMessage CONTAINS[c] "personaliz" OR eventMessage CONTAINS[c] "tss"' \
  >"$logs/$name.log.ndjson" 2>/dev/null &
lg=$!
sleep 1
"$x33" install "$bundle" "$ipsw" "$@" >"$res/$name.jsonl" 2>"$res/$name.err"
rc=$?
echo "$rc" >"$res/$name.rc"
sleep 2
kill "$lg" 2>/dev/null
wait 2>/dev/null
"$here/tss.sh" "$logs/$name.log.ndjson" >"$res/$name.tss.txt"
echo "$name: exit $rc"
cat "$res/$name.jsonl"
