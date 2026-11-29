"""Path of this repository's main Claude Code project folder."""
import os
BASE = os.path.expanduser("~/.claude/projects")
PROJ = os.path.join(BASE, [x for x in os.listdir(BASE) if x.endswith("-wraithbox-wraithbox")][0])
