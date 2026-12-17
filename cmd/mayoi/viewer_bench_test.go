package main

import (
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"
)

func writeBenchPNG(b *testing.B, path string, w, h int) {
	b.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y += 32 {
		c := color.RGBA{uint8((y / 32) % 256), 120, 180, 255}
		for dy := 0; dy < 32 && y+dy < h; dy++ {
			row := img.Pix[(y+dy)*img.Stride : (y+dy)*img.Stride+w*4]
			for x := 0; x < w*4; x += 4 {
				row[x], row[x+1], row[x+2], row[x+3] = c.R, c.G, c.B, c.A
			}
		}
	}
	f, err := os.Create(path)
	if err != nil {
		b.Fatal(err)
	}
	enc := png.Encoder{CompressionLevel: png.BestSpeed}
	if err := enc.Encode(f, img); err != nil {
		f.Close()
		b.Fatal(err)
	}
	if err := f.Close(); err != nil {
		b.Fatal(err)
	}
}

func BenchmarkDecodeSmallImage(b *testing.B) {
	path := filepath.Join(b.TempDir(), "small.png")
	writeBenchPNG(b, path, 1920, 1080)

	b.Run("legacy_decodeImage", func(b *testing.B) {
		b.ReportAllocs()
		for range b.N {
			if _, _, _, _, err := decodeImage(path); err != nil {
				b.Fatal(err)
			}
		}
	})
	b.Run("viewer_decodeViewerImage", func(b *testing.B) {
		b.ReportAllocs()
		for range b.N {
			if _, _, _, _, _, err := decodeViewerImage(path); err != nil {
				b.Fatal(err)
			}
		}
	})
}

func BenchmarkDecodeTallImage(b *testing.B) {
	path := filepath.Join(b.TempDir(), "tall.png")
	writeBenchPNG(b, path, 1523, 26182)

	b.Run("legacy_downscale", func(b *testing.B) {
		b.ReportAllocs()
		for range b.N {
			if _, _, _, _, err := decodeImage(path); err != nil {
				b.Fatal(err)
			}
		}
	})
	b.Run("viewer_tiled", func(b *testing.B) {
		b.ReportAllocs()
		for range b.N {
			if _, tiles, _, _, _, err := decodeViewerImage(path); err != nil || len(tiles) != 7 {
				b.Fatalf("tiles=%d err=%v", len(tiles), err)
			}
		}
	})
}

func BenchmarkTallImageFrames(b *testing.B) {
	hs := newHarness(b, true)
	path := hs.path("tall.png")
	writeBenchPNG(b, path, 1523, 26182)
	hs.a.openFile(path, true)
	hs.until("tall picture", func() bool { v := hs.a.activeViewer(); return v != nil && len(v.tiles) == 7 })
	v := hs.a.activeViewer()

	b.Run("fit_first_frame_cold_mips", func(b *testing.B) {
		b.ReportAllocs()
		for range b.N {
			b.StopTimer()
			bm, tiles, w, h, _, err := decodeViewerImage(path)
			if err != nil {
				b.Fatal(err)
			}
			for _, t := range tiles {
				t.bm.Pixelated()
			}
			v.src, v.tiles, v.w, v.h = bm, tiles, float32(w), float32(h)
			v.zoom, v.panX, v.panY = 0, 0, 0
			b.StartTimer()
			step(hs.tt)
		}
	})

	b.Run("fit_idle_frame", func(b *testing.B) {
		v.zoom, v.panX, v.panY = 0, 0, 0
		hs.settle()
		b.ReportAllocs()
		b.ResetTimer()
		for range b.N {
			step(hs.tt)
		}
	})

	b.Run("zoom100_scroll_frame", func(b *testing.B) {
		v.zoom, v.panX, v.panY = 1, 0, 0
		hs.settle()
		b.ReportAllocs()
		b.ResetTimer()
		for i := range b.N {
			// Sweep across the full height (all 7 tiles).
			v.panY = v.h/2 - float32((i%40)*(int(v.h)/40))
			step(hs.tt)
		}
	})
}
