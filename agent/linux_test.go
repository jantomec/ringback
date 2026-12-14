package main

import (
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Off macOS, pictures are scaled here: a wide PNG, half of it transparent, comes out as a JPEG
// 480 px wide, its transparent half white and the other half its own colour.
func TestScaledJPEG(t *testing.T) {
	dir := t.TempDir()
	src := image.NewNRGBA(image.Rect(0, 0, 1000, 500))
	for y := 0; y < 500; y++ {
		for x := 0; x < 1000; x++ {
			if x < 500 {
				src.Set(x, y, color.NRGBA{200, 40, 40, 255})
			} // the right half stays transparent
		}
	}
	from, to := filepath.Join(dir, "wide.png"), filepath.Join(dir, "small.jpg")
	f, _ := os.Create(from)
	png.Encode(f, src)
	f.Close()
	if err := scaledJPEG(from, to, 480); err != nil {
		t.Fatal(err)
	}
	f, _ = os.Open(to)
	defer f.Close()
	out, err := jpeg.Decode(f)
	if err != nil {
		t.Fatal(err)
	}
	if b := out.Bounds(); b.Dx() != 480 || b.Dy() != 240 {
		t.Fatalf("its size: %v, want 480×240", b)
	}
	near := func(c color.Color, r, g, b uint8) bool {
		cr, cg, cb, _ := c.RGBA()
		d := func(a uint32, w uint8) bool { return int(a>>8)-int(w) < 12 && int(w)-int(a>>8) < 12 }
		return d(cr, r) && d(cg, g) && d(cb, b)
	}
	if c := out.At(100, 120); !near(c, 200, 40, 40) {
		t.Errorf("the opaque half: %v", c)
	}
	if c := out.At(380, 120); !near(c, 255, 255, 255) {
		t.Errorf("the transparent half: %v, want white", c)
	}
	if err := scaledJPEG(filepath.Join(dir, "missing.webp"), to, 480); err == nil {
		t.Error("a file that isn't there")
	}
	os.WriteFile(filepath.Join(dir, "x.webp"), []byte("RIFF....WEBPVP8 "), 0o644)
	if err := scaledJPEG(filepath.Join(dir, "x.webp"), to, 480); err == nil || !strings.Contains(err.Error(), "only PNG, JPEG and GIF") {
		t.Errorf("a WebP: %v", err)
	}
}

// The Linux service: the agent's path and claude's folder, quoted as systemd reads them.
func TestSystemdUnit(t *testing.T) {
	unit := systemdUnit("/home/ana/.local/bin/ringback-agent", "/home/ana/my 100%/bin")
	for _, want := range []string{
		`ExecStart="/home/ana/.local/bin/ringback-agent" serve`,
		`Environment="PATH=/home/ana/my 100%%/bin:/usr/local/bin:/usr/bin:/bin"`,
		"Restart=always", "WantedBy=default.target",
	} {
		if !strings.Contains(unit, want) {
			t.Errorf("the unit lacks %q:\n%s", want, unit)
		}
	}
}

// Off macOS, starting a session from the phone says why it can't.
func TestStartNeedsMac(t *testing.T) {
	if status, why := launchRefusal(errStartNeedsMac); status != 409 || !strings.Contains(why, "only on a Mac") {
		t.Errorf("%d %q", status, why)
	}
}
