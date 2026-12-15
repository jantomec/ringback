#!/usr/bin/env python3
"""What a browser did to the voice: what it played (OUT.f32) against what was sent (OUT.packets).

    python compare.py OUT...

Follows each take through what was played, 10 ms at a time, at 48 kHz: how much of it can't be
found again (damaged), and how far its timing moved in its first second (bent), which is the
player stretching the sound over a hole. Only what came of the sending shows: both sides went
through the same Opus packets.
"""
import json, struct, sys

import av
import numpy as np

R, W, H = 48000, 1440, 480


def sent(path):
    data, i, out = open(path, "rb").read(), 0, []
    decoder = av.CodecContext.create("libopus", "r")
    decoder.sample_rate, decoder.layout = R, "stereo"
    while i < len(data):
        n = struct.unpack("<H", data[i:i + 2])[0]
        for frame in decoder.decode(av.Packet(data[i + 2:i + 2 + n])):
            a = frame.to_ndarray().astype("float32")
            out.append((a[0] if frame.format.is_planar else a.reshape(-1, 2)[:, 0]) / (32768 if frame.format.name.startswith("s16") else 1))
        i += 2 + n
    return np.concatenate(out)


def follow(take, played, off):
    """(seconds in, likeness, how far from off in ms) for each 10 ms that isn't silent, from 2 s in both ways."""
    def walk(starts):
        lag, found = off, []
        for s in starts:
            part = take[s:s + W]
            lo = max(0, lag + s - 2400)
            near = played[lo:lo + W + 4800]
            if len(part) < W or np.sqrt(np.mean(part**2)) < 0.008 or len(near) < W + 10:
                continue
            likeness = np.correlate(near, part, "valid") / (np.sqrt(np.convolve(near**2, np.ones(W), "valid") * np.sum(part**2)) + 1e-6)
            i = int(np.argmax(likeness))
            if likeness[i] > 0.9:
                lag = lo + i - s
            found.append((s / R, float(likeness[i]), (lo + i - s - off) / R * 1000))
        return found

    middle = 2 * R // H * H
    return walk(range(middle, -1, -H))[::-1] + walk(range(middle + H, len(take) - W, H))


for name in sys.argv[1:]:
    played, packets, log = np.fromfile(f"{name}.f32", dtype="float32"), sent(f"{name}.packets"), json.load(open(f"{name}.log.json"))
    first, later, bent = [], [], []
    for take in log:
        sound = packets[take["packet"] * 960:take["end"] * 960]
        part, a = sound[int(1.5 * R):3 * R], int(max(0, take["at"] - 1) * R)
        near = played[a:a + 7 * R]
        n = len(near) + len(part)
        off = a + int(np.argmax(np.fft.irfft(np.fft.rfft(near, n) * np.conj(np.fft.rfft(part, n)), n)[:len(near)])) - int(1.5 * R)
        steps = follow(sound, played, off)
        first.append(10 * sum(x[1] < 0.9 and x[0] < 1 for x in steps))
        later.append(10 * sum(x[1] < 0.9 and x[0] >= 1 for x in steps))
        early = [x[2] for x in steps if x[1] >= 0.9 and x[0] < 1]
        bent.append(max(early) - min(early) if early else 0)
    print(f"{name}: of {len(log)} takes, {sum(t['dry'] > 0 for t in log)} ran dry; timing bent over 10 ms in the first second of {sum(b > 10 for b in bent)}; "
          f"damaged: {sum(x > 0 for x in first)} in the first second, {sum(x > 0 for x in later)} later")
