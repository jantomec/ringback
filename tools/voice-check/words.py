#!/usr/bin/env python3
"""Which words of the takes don't come out as written, by two speech recognisers.

    python words.py OUT

Transcribes every take speak.py made (OUT/*.wav, with its text in the .json beside it) with
Parakeet v2 and Whisper large-v3-turbo, through MLX, and prints each place where both heard
something else than the text: one recogniser's slip rarely is the other's. What's left is for
a person to read: names, spellings, and numbers said another way.
"""
import difflib, glob, json, pathlib, re, sys

import mlx.core as mx
import mlx_whisper
import numpy as np
import parakeet_mlx
import soundfile
import soxr
from parakeet_mlx.audio import get_logmel

ONES = "zero one two three four five six seven eight nine ten eleven twelve thirteen fourteen fifteen sixteen seventeen eighteen nineteen".split()
TENS = "twenty thirty forty fifty sixty seventy eighty ninety".split()
ORDINALS = {"first": "one", "second": "two", "third": "three", "fifth": "five", "eighth": "eight", "ninth": "nine", "twelfth": "twelve", "twentieth": "twenty", "thirtieth": "thirty"}


def number(n):
    if n < 20:
        return ONES[n]
    if n < 100:
        return TENS[n // 10 - 2] + (" " + ONES[n % 10] if n % 10 else "")
    if n < 1000:
        return ONES[n // 100] + " hundred" + (" " + number(n % 100) if n % 100 else "")
    return number(n // 1000) + " thousand" + (" " + number(n % 1000) if n % 1000 else "") if n < 1_000_000 else str(n)


def norm(s):
    s = re.sub(r"(?<=\d),(?=\d{3})", "", s.lower().replace("’", "'"))
    s = re.sub(r"(\d)(st|nd|rd|th)\b", r"\1", s).replace("%", " percent ").replace("&", " and ")
    s = re.sub(r"(\d)\.(\d)", r"\1 point \2", s)
    s = re.sub(r"\d+", lambda m: " " + number(int(m[0])) + " ", s)
    words = [w.strip("'") for w in re.sub(r"[^a-z' ]", " ", s).split()]
    return [ORDINALS.get(w, w) for w in words if w]


parakeet = parakeet_mlx.from_pretrained("mlx-community/parakeet-tdt-0.6b-v2")
files = sorted(glob.glob(f"{sys.argv[1]}/*.wav"))
total = 0
for f in files:
    text = json.loads(pathlib.Path(f[:-4] + ".json").read_text())["text"]
    x, rate = soundfile.read(f, dtype="float32")
    x = soxr.resample(np.concatenate([np.zeros(rate // 4, "float32"), x, np.zeros(rate, "float32")]), rate, 16000)
    heard = {
        "Parakeet": parakeet.generate(get_logmel(mx.array(x), parakeet.preprocessor_config))[0].text,
        "Whisper": mlx_whisper.transcribe(x, path_or_hf_repo="mlx-community/whisper-large-v3-turbo", language="en", condition_on_previous_text=False)["text"],
    }
    want = norm(text)
    total += len(want)
    wrong = {}
    for ear, said in heard.items():
        got = norm(said)
        for op, a, b, c, d in difflib.SequenceMatcher(None, want, got, autojunk=False).get_opcodes():
            if op != "equal" and "".join(want[a:b]) != "".join(got[c:d]):
                for i in range(a, max(b, a + 1)):
                    wrong.setdefault(i, {})[ear] = (" ".join(want[a:b]), " ".join(got[c:d]))
    for a, p, w in dict.fromkeys((x["Parakeet"][0], x["Parakeet"][1], x["Whisper"][1]) for x in wrong.values() if len(x) == 2):
        print(f"{pathlib.Path(f).stem:10} {a!r:32} Parakeet {p!r:28} Whisper {w!r}")
print(f"{len(files)} takes, {total} words")
