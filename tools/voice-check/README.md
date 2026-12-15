# Voice check

Does the voice on calls come out right: the words, and the sound as the phone plays it? Made
when replies on calls had glitches (2026-12-15).

- `speak.py` speaks texts again on the speech node, with its own audio.cpp server and the
  node's settings, and keeps each take with when each part of it came. It gives way to calls.
- `starts.py` says how often the voice would run dry if it's played as it comes.
- `words.py` has two speech recognisers write the takes down (MLX, on a Mac with Apple
  silicon) and prints where both heard something else than the text.
- `player/` sends takes to headless Chromium as the hub sends them to the phone, with the hub's
  own Opus settings, records what it plays, and compares the two. Chromium and the app play a
  call's audio with the same code, WebRTC's NetEq, though not the same version of it.

The words lost to a network dropout are checked elsewhere: `tools/hub-check` and the hub's
`dropout_test.go`.

## Running it

`texts.json` is a list of `{"id": "r000", "text": "…"}`. The node's log has what calls said
(`voice piece`), which is private: keep the texts and the takes out of the repo.

    scp tools/voice-check/speak.py texts.json NODE:check/
    ssh NODE 'cd check && python3 speak.py texts.json out'
    rsync -a NODE:check/out/ out/
    python3 tools/voice-check/starts.py out          # as it comes
    python3 tools/voice-check/starts.py out 200      # once 0.2 s is in, as the hub does
    python tools/voice-check/words.py out            # needs parakeet-mlx, mlx-whisper, soundfile, soxr

    sh tools/voice-check/player/build.sh play && cp tools/voice-check/player/run.py play/
    cd play                                          # needs playwright, its Chromium, av and numpy
    python run.py 0 live before 8941 ../out/r00*.wav
    python run.py 200 live now 8942 ../out/r00*.wav
    python ../tools/voice-check/player/compare.py before now

## Results (2026-12-15, on an NVIDIA GPU with 6 GB)

On 255 replies of real calls (41 minutes, 8,247 words), spoken again:

- **Words:** none skipped, repeated or made up. "append" comes out as "a pen'd", and "the
  twelfth of November" as "November twelfth" at times.
- **Starts:** played as it comes, every take ran dry after its first 0.08 s, for 40 ms (median).
  Started once 0.2 s is in, none did, and the voice starts 0.12 s later.
- **As played,** 30 takes: timing bent by more than 10 ms in the first second of 16 before, and 1
  after. After the first second the sound was as sent in all of them, both ways.
- **The joins between a take's parts** have a kink of a sample in 14% (0.2% elsewhere), and no
  more than elsewhere once Opus has coded them.

Not checked: how any of it sounds to a person, and the phone itself, whose network is worse.
