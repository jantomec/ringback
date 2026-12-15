#!/usr/bin/env python3
"""How often the voice runs dry if it's played as it comes, from the parts speak.py timed.

    python3 starts.py OUT [START]

START is how many ms of a take must be in before it starts (0, as it came).
"""
import glob, json, statistics, sys, wave

start, holes, waits, dry = int(sys.argv[2]) / 1000 if len(sys.argv) > 2 else 0, [], [], 0
files = sorted(glob.glob(f"{sys.argv[1]}/*.json"))
for f in files:
    parts = json.load(open(f))["chunks"]  # [first sample, seconds after asking]
    total = wave.open(f[:-5] + ".wav").getnframes() / 24000
    ends = [s / 24000 for s, _ in parts[1:]] + [total]
    plays = next(t for (_, t), end in zip(parts, ends) if end >= min(start, total))
    late = 0.0
    for s, t in parts:
        hole = t - (plays + late + s / 24000)
        if hole > 0.0005:
            holes.append(hole)
            late += hole
    dry += late > 0
    waits.append(plays)
print(f"{len(files)} takes: {dry} ran dry, for {1000 * statistics.median(holes) if holes else 0:.0f} ms (median); they start {1000 * statistics.median(waits):.0f} ms after asking")
