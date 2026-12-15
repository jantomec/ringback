// Package frames keeps Parakeet from saying it made more frames than it did.
//
// The encoder turns every 8 frames of 10 ms into one, and says how many came of it. The half
// precision (fp16) model works that count out in half precision too, on the GPU, where numbers
// above 2048 have gaps: past 20 s of audio it can say one frame more than it made, for a quarter
// of lengths up to 41 s and three quarters from there to 82 s. sherpa-onnx believes it and reads
// a frame past the end of its memory. Mostly that's harmless; when the memory ends there, the
// process dies, and the call with it (four calls on 2026-12-15, after 51 to 57 s of one turn).
// So audio is made a little longer, with silence, until the count is right (Pad).
package frames

import "math"

const (
	Rate         = 16000      // of the audio
	frameSamples = Rate / 100 // 10 ms
)

// Pad is how many samples of silence to add after audio of this many, so that the model counts
// no more frames than it makes: 0 where it's right as it is, and at most 0.2 s.
func Pad(samples int) int {
	if frames := framesOf(samples); counted(frames) <= made(frames) {
		return 0
	}
	for frames := framesOf(samples) + 1; ; frames++ {
		if counted(frames) <= made(frames) {
			return frames*frameSamples - samples
		}
	}
}

// framesOf is how many 10 ms frames sherpa-onnx makes of the audio: to the nearest.
func framesOf(samples int) int { return (samples + frameSamples/2) / frameSamples }

// made is how many frames the encoder makes: three strides of 2, each rounding up.
func made(frames int) int { return (frames + 7) / 8 }

// counted is how many it says it made, each step in half precision, as the model has them.
func counted(frames int) int {
	n := half(float64(frames))
	for range 3 {
		n = math.Floor(half(half(half(n-1)/2) + 1))
	}
	return int(n)
}

// half rounds to what half precision holds: 11 significant bits, ties to even.
func half(x float64) float64 {
	if x < 1 {
		return x // what's counted here is whole or a half
	}
	_, exp := math.Frexp(x)
	step := math.Ldexp(1, exp-11)
	return math.RoundToEven(x/step) * step
}
