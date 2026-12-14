package main

// Pictures of what a session shows, off macOS, where there's no sips or Quick Look: PNG, JPEG
// and GIF scaled here, a PDF's first page with pdftoppm (poppler-utils) and a clip's first
// frame with ffmpeg, when they're installed.

import (
	"context"
	"fmt"
	"image"
	"image/color"
	_ "image/gif"
	"image/jpeg"
	_ "image/png"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
)

// smallCopy writes from as a JPEG at most longest pixels on its longer side: with sips on
// macOS, which reads every kind of picture it has; elsewhere here, PNG, JPEG and GIF only.
func smallCopy(ctx context.Context, from, to string, longest int) error {
	if runtime.GOOS == "darwin" {
		out, err := exec.CommandContext(ctx, "sips", "-Z", strconv.Itoa(longest), "-s", "format", "jpeg", from, "--out", to).CombinedOutput()
		if err != nil {
			return fmt.Errorf("%s", strings.TrimSpace(string(out)))
		}
		return nil
	}
	return scaledJPEG(from, to, longest)
}

// scaledJPEG writes a PNG, JPEG or GIF picture as a JPEG at most longest pixels on its longer
// side, each pixel the average of those it covers, over white where it's transparent.
func scaledJPEG(from, to string, longest int) error {
	f, err := os.Open(from)
	if err != nil {
		return err
	}
	defer f.Close()
	img, _, err := image.Decode(f)
	if err != nil {
		return fmt.Errorf("this computer reads only PNG, JPEG and GIF pictures (%v)", err)
	}
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	nw, nh := w, h
	if w > longest || h > longest {
		if w >= h {
			nw, nh = longest, max(1, h*longest/w)
		} else {
			nw, nh = max(1, w*longest/h), longest
		}
	}
	out := image.NewRGBA(image.Rect(0, 0, nw, nh))
	for y := 0; y < nh; y++ {
		y0, y1 := b.Min.Y+y*h/nh, b.Min.Y+(y+1)*h/nh
		y1 = max(y1, y0+1)
		for x := 0; x < nw; x++ {
			x0, x1 := b.Min.X+x*w/nw, b.Min.X+(x+1)*w/nw
			x1 = max(x1, x0+1)
			var r, g, bl, n uint64
			for sy := y0; sy < y1; sy++ {
				for sx := x0; sx < x1; sx++ {
					cr, cg, cb, ca := img.At(sx, sy).RGBA()
					// Premultiplied, so white shows through by what's transparent.
					r, g, bl, n = r+uint64(cr+0xffff-ca), g+uint64(cg+0xffff-ca), bl+uint64(cb+0xffff-ca), n+1
				}
			}
			out.Set(x, y, color.RGBA64{uint16(r / n), uint16(g / n), uint16(bl / n), 0xffff})
		}
	}
	file, err := os.Create(to)
	if err != nil {
		return err
	}
	if err := jpeg.Encode(file, out, &jpeg.Options{Quality: 85}); err != nil {
		file.Close()
		return err
	}
	return file.Close()
}

// posterElsewhere is a picture of a PDF's first page or a clip's first frame, off macOS: a PNG
// at most 1200 px on its longer side, as Quick Look makes on macOS.
func posterElsewhere(ctx context.Context, path, kind, dir string) (string, error) {
	poster := filepath.Join(dir, "poster.png")
	tool, args := "pdftoppm", []string{"-png", "-singlefile", "-f", "1", "-l", "1", "-scale-to", "1200", path, strings.TrimSuffix(poster, ".png")}
	if kind == "video" {
		tool, args = "ffmpeg", []string{"-v", "error", "-y", "-i", path, "-frames:v", "1",
			"-vf", "scale=w='min(1200,iw)':h='min(1200,ih)':force_original_aspect_ratio=decrease", poster}
	}
	if _, err := exec.LookPath(tool); err != nil {
		need := map[string]string{"pdftoppm": "pdftoppm (poppler-utils)", "ffmpeg": "ffmpeg"}[tool]
		return "", fmt.Errorf("can't make a picture of %s: this computer needs %s for that", filepath.Base(path), need)
	}
	out, err := exec.CommandContext(ctx, tool, args...).CombinedOutput()
	if _, statErr := os.Stat(poster); err != nil || statErr != nil {
		return "", fmt.Errorf("can't make a picture of %s: %s", filepath.Base(path), or(lastLine(string(out)), fmt.Sprint(err)))
	}
	return poster, nil
}
