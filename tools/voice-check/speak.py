#!/usr/bin/env python3
"""Speaks texts again with the speech node's voice, as calls do, and keeps the audio.

    python3 speak.py TEXTS.json OUT [--takes N] [--node ~/ringback-speech]

Runs on the speech node, with nothing but Python's standard library. TEXTS.json is a list of
{"id": ..., "text": ...}. It starts audio.cpp's server of its own with the settings the node
uses (speech/cmd/ringback-speech/node.go, speech/internal/audiocpp), and for each text writes
OUT/ID.N.wav and OUT/ID.N.json: where each streamed chunk begins and when it came.

Calls come first: it only runs while no call is on, and the moment the node starts a worker it
kills its server, waits until the worker is gone, and goes on. What's made already is skipped,
so it can be stopped and run again.
"""
import argparse, base64, json, os, pathlib, signal, socket, subprocess, sys, tempfile, threading, time, urllib.request, wave

a = argparse.ArgumentParser()
a.add_argument("texts"), a.add_argument("out")
a.add_argument("--takes", type=int, default=1)
a.add_argument("--node", default="~/ringback-speech")
args = a.parse_args()
node = pathlib.Path(args.node).expanduser()
out = pathlib.Path(args.out)
out.mkdir(parents=True, exist_ok=True)
clip = node / "voices/hadley.wav"
words = clip.with_suffix(".txt").read_text().strip()
server = None


def call_on():
    return subprocess.run(["pgrep", "-f", "[r]ingback-speech work"], stdout=subprocess.DEVNULL).returncode == 0


def stop():
    global server
    if server:
        server.kill(), server.wait()
    server = None


def start():
    global server, base
    with socket.socket() as s:
        s.bind(("127.0.0.1", 0))
        port = s.getsockname()[1]
    conf = pathlib.Path(tempfile.gettempdir()) / f"ringback-voice-check-{os.getpid()}.json"
    conf.write_text(json.dumps({"host": "127.0.0.1", "port": port, "backend": "cuda", "device": 0, "threads": 4, "lazy_load": False,
        "models": [{"id": "m", "family": "qwen3_tts", "path": str(node / "models/qwen3-tts-12hz-1.7b-base-q8_0.gguf"), "task": "tts", "mode": "streaming"}]}))
    server = subprocess.Popen([str(node / "audiocpp/audiocpp_server"), "--config", str(conf)], cwd=node / "audiocpp",
        env={**os.environ, "LD_LIBRARY_PATH": str(node / "audiocpp/lib")}, stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
    base = f"http://127.0.0.1:{port}"
    for _ in range(900):
        try:
            if urllib.request.urlopen(base + "/health", timeout=2).status == 200:
                return
        except OSError:
            time.sleep(0.1)
    sys.exit("audio.cpp's server didn't start")


def watch():
    """Kills the server as soon as a call starts; the take it was making fails and is made again."""
    while True:
        if server and call_on():
            server.kill()
        time.sleep(0.5)


def speak(text):
    body = {"model": "m", "input": " ".join(text.split()), "stream": True, "stream_format": "sse", "response_format": "pcm",
            "options": {"language": "en"}, "voice_ref": str(clip), "reference_text": words}
    r = urllib.request.Request(base + "/v1/audio/speech", json.dumps(body).encode(),
                               {"Content-Type": "application/json", "Accept": "text/event-stream"})
    t, pcm, chunks, done = time.time(), b"", [], False
    with urllib.request.urlopen(r, timeout=30) as resp:
        for line in resp:
            if not line.startswith(b"data:") or line[5:].strip() == b"[DONE]":
                continue
            e = json.loads(line[5:])
            if e.get("type") == "speech.audio.delta":
                chunks.append([len(pcm) // 2, round(time.time() - t, 3)])
                pcm += base64.b64decode(e["audio"])
            elif e.get("type") == "speech.audio.done":
                done = True
    if not done:
        raise OSError("cut short")
    return pcm, chunks


signal.signal(signal.SIGTERM, lambda *_: sys.exit(0))
threading.Thread(target=watch, daemon=True).start()
jobs = [(x, n) for n in range(args.takes) for x in json.load(open(args.texts))]
made, secs, began = 0, 0.0, time.time()
try:
    for x, n in jobs:
        name = out / f"{x['id']}.{n}"
        while not name.with_suffix(name.suffix + ".json").exists():
            try:
                if not server or server.poll() is not None:
                    stop()
                    while call_on():
                        time.sleep(3)
                    start()
                pcm, chunks = speak(x["text"])
            except OSError as e:
                print(f"{name.name}: {e}; again", flush=True)
                stop()
                time.sleep(2)
                continue
            with wave.open(f"{name}.wav", "wb") as w:
                w.setnchannels(1), w.setsampwidth(2), w.setframerate(24000), w.writeframes(pcm)
            pathlib.Path(f"{name}.json").write_text(json.dumps({"text": x["text"], "chunks": chunks}))
            made, secs = made + 1, secs + len(pcm) / 48000
            if made % 25 == 0:
                print(f"{made} takes, {secs / 60:.1f} min of audio in {(time.time() - began) / 60:.1f} min", flush=True)
finally:
    stop()
print(f"done: {made} takes, {secs / 60:.1f} min of audio in {(time.time() - began) / 60:.1f} min", flush=True)
