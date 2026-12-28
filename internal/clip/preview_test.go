package clip

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"testing"
)

func TestPreviewResolutionAndPixelBudget(t *testing.T) {
	for _, tc := range []struct{ w, h, wantW, wantH int }{
		{1791, 438, 1120, 274},
		{1400, 1400, 680, 680},
		{400, 1000, 272, 680},
		{80, 40, 80, 40},
	} {
		data, err := PreviewPNG(image.NewNRGBA(image.Rect(0, 0, tc.w, tc.h)))
		if err != nil {
			t.Fatal(err)
		}
		cfg, err := png.DecodeConfig(bytes.NewReader(data))
		if err != nil {
			t.Fatal(err)
		}
		if cfg.Width != tc.wantW || cfg.Height != tc.wantH || cfg.Width*cfg.Height*4*4/3 > 4<<20 {
			t.Fatalf("preview of %dx%d: %+v", tc.w, tc.h, cfg)
		}
	}
}

func TestPreviewResamplingRetainsThinDetails(t *testing.T) {
	img := image.NewNRGBA(image.Rect(0, 0, 2240, 8))
	for y := range 8 {
		for x := range 2240 {
			v := uint8(0)
			if x%2 == 0 {
				v = 255
			}
			img.SetNRGBA(x, y, color.NRGBA{R: v, G: v, B: v, A: 255})
		}
	}
	data, err := PreviewPNG(img)
	if err != nil {
		t.Fatal(err)
	}
	preview, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	r, _, _, _ := preview.At(10, 1).RGBA()
	if r < 100*257 || r > 155*257 {
		t.Fatalf("thin details were lost instead of averaged: %d", r/257)
	}
}

func TestScaleApproxBiLinearSubImageAndAlpha(t *testing.T) {
	base := image.NewNRGBA(image.Rect(0, 0, 10, 10))
	sub := base.SubImage(image.Rect(2, 3, 6, 7)).(*image.NRGBA)
	for y := 3; y < 7; y++ {
		for x := 2; x < 6; x++ {
			if x < 4 {
				sub.SetNRGBA(x, y, color.NRGBA{R: 200, G: 100, B: 50, A: 255})
			} else {
				sub.SetNRGBA(x, y, color.NRGBA{R: 0, G: 0, B: 0, A: 0})
			}
		}
	}
	scaled := ScaleApproxBiLinear(sub, 2, 2)
	if scaled.Bounds() != image.Rect(0, 0, 2, 2) {
		t.Fatalf("unexpected bounds: %v", scaled.Bounds())
	}
	// Left column is opaque orange, right column is fully transparent.
	if got := scaled.NRGBAAt(0, 0); got != (color.NRGBA{R: 200, G: 100, B: 50, A: 255}) {
		t.Fatalf("opaque half changed: %+v", got)
	}
	if got := scaled.NRGBAAt(1, 0); got.A != 0 {
		t.Fatalf("transparent half leaked alpha: %+v", got)
	}
	// 1x1 edge case and same-size copy.
	one := ScaleApproxBiLinear(sub, 1, 1)
	if one.NRGBAAt(0, 0).R != 200 || one.NRGBAAt(0, 0).A < 120 || one.NRGBAAt(0, 0).A > 136 {
		t.Fatalf("transparent neighbor bled dark fringe into 1x1 average: %+v", one.NRGBAAt(0, 0))
	}
	same := ScaleApproxBiLinear(sub, 4, 4)
	if HashImage(sub) != HashImage(same) {
		t.Fatal("same-size scale modified pixels")
	}
	// Empty source or non-positive destination bounds must not panic.
	if got := ScaleApproxBiLinear(sub, 0, 2); !got.Bounds().Empty() {
		t.Fatalf("non-positive target bounds: %v", got.Bounds())
	}
	empty := image.NewNRGBA(image.Rectangle{})
	if got := ScaleApproxBiLinear(empty, 2, 2); got.Bounds() != image.Rect(0, 0, 2, 2) {
		t.Fatalf("empty source bounds: %v", got.Bounds())
	}
}
