package frames

import "testing"

// What the model says it made, against what it makes, as read on the GPU: 500 frames made and
// 501 read for 4000, 664 and 665 for 5308. The others are the lengths of the calls that died.
func TestCounted(t *testing.T) {
	for _, c := range []struct{ frames, made, counted int }{
		{1000, 125, 125}, {1001, 126, 126}, {1015, 127, 127}, {4003, 501, 501},
		{4000, 500, 501}, {5308, 664, 665}, {5118, 640, 641}, {5518, 690, 691}, {5646, 706, 707},
	} {
		if m, n := made(c.frames), counted(c.frames); m != c.made || n != c.counted {
			t.Errorf("%d frames: made %d and counted %d, want %d and %d", c.frames, m, n, c.made, c.counted)
		}
	}
}

func TestPad(t *testing.T) {
	longest := 0
	for samples := 1; samples <= 200*Rate; samples += 37 {
		pad := Pad(samples)
		if frames := framesOf(samples + pad); counted(frames) > made(frames) {
			t.Fatalf("%d samples and %d of silence: %d frames counted, %d made", samples, pad, counted(frames), made(frames))
		}
		if pad < 0 || samples <= 20*Rate && pad != 0 {
			t.Fatalf("%d samples get %d of silence", samples, pad)
		}
		longest = max(longest, pad)
	}
	if longest > Rate/5 {
		t.Errorf("up to %d samples of silence, more than 0.2 s", longest)
	}
	t.Logf("at most %.3f s of silence", float64(longest)/Rate)
}
