#!/bin/sh
# The lines of an install's log, from the Virtualization processes, that
# say what the signing server answered and how the install ended.
# Usage: tss.sh <log.ndjson>
python3 -I -c '
import json, re, sys
want = re.compile(r"tss response|STATUS=|MESSAGE=|Declined|eligible|Restore succeeded|Restore failed|failed to restore|ProductBuildVersion|ProductVersion|BuildNumber|error", re.I)
for line in open(sys.argv[1]):
    try:
        e = json.loads(line)
    except ValueError:
        continue
    proc = e.get("processImagePath", "")
    msg = e.get("eventMessage", "")
    if "Virtualization" not in proc or not want.search(msg):
        continue
    print(e.get("timestamp", "")[:23], proc.rsplit("/", 1)[-1], "|", msg.replace("\n", " ")[:300])
' "$1"
