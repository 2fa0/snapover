package clip

import (
	"bytes"
	"errors"
	"image"
	"image/png"
	"math"

	"golang.org/x/image/draw"
)

// Preview dimensions support a 560x340 DIP flyout at 2x without retaining
// original pixels. RGBA pixels plus smaller mip levels stay below 4 MiB.
const PreviewWidth, PreviewHeight = 1120, 680

var fastPNGEncoder = png.Encoder{CompressionLevel: png.BestSpeed}

func PreviewPNG(img image.Image) ([]byte, error) {
	b := img.Bounds()
	if b.Dx() < 1 || b.Dy() < 1 {
		return nil, errors.New("空图片")
	}
	scale := min(1.0, float64(PreviewWidth)/float64(b.Dx()), float64(PreviewHeight)/float64(b.Dy()))
	w, h := max(1, int(math.Round(float64(b.Dx())*scale))), max(1, int(math.Round(float64(b.Dy())*scale)))
	dst := ScaleApproxBiLinear(img, w, h)
	var out bytes.Buffer
	if err := fastPNGEncoder.Encode(&out, dst); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

// ThumbnailPNG scales into a bounded destination without copying the original.
func ThumbnailPNG(img image.Image, maxSide int) ([]byte, error) {
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	if w < 1 || h < 1 || maxSide < 1 {
		return nil, errors.New("空图片或无效缩略图尺寸")
	}
	tw, th := w, h
	if w > maxSide || h > maxSide {
		if w >= h {
			tw, th = maxSide, max(1, h*maxSide/w)
		} else {
			tw, th = max(1, w*maxSide/h), maxSide
		}
	}
	dst := scaleNearest(img, tw, th)
	var out bytes.Buffer
	if err := fastPNGEncoder.Encode(&out, dst); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

// ScaleApproxBiLinear scales img into a w×h NRGBA image. For *image.NRGBA
// sources (the common result of png.Decode), it uses a zero-allocation direct
// pixel path instead of x/image/draw's generic At() fallback.
func ScaleApproxBiLinear(img image.Image, w, h int) *image.NRGBA {
	if w <= 0 || h <= 0 {
		return image.NewNRGBA(image.Rectangle{})
	}
	b := img.Bounds()
	dst := image.NewNRGBA(image.Rect(0, 0, w, h))
	if b.Empty() {
		return dst
	}
	src, ok := img.(*image.NRGBA)
	if !ok {
		draw.ApproxBiLinear.Scale(dst, dst.Bounds(), img, b, draw.Src, nil)
		return dst
	}
	sw, sh := b.Dx(), b.Dy()
	if sw == w && sh == h {
		for y := range h {
			si := src.PixOffset(b.Min.X, b.Min.Y+y)
			di := y * dst.Stride
			copy(dst.Pix[di:di+4*w], src.Pix[si:si+4*w])
		}
		return dst
	}
	// Precompute X sample offsets and 8-bit fractional weights once.
	type tap struct {
		i0, i1 int
		w0, w1 uint32
	}
	xtaps := make([]tap, w)
	scaleX := float64(sw) / float64(w)
	for dx := range w {
		fx := (float64(dx)+0.5)*scaleX - 0.5
		if fx < 0 {
			fx = 0
		} else if maxX := float64(sw - 1); fx > maxX {
			fx = maxX
		}
		x0 := int(fx)
		x1 := min(x0+1, sw-1)
		w1 := uint32(math.Round((fx - float64(x0)) * 256))
		xtaps[dx] = tap{i0: x0 * 4, i1: x1 * 4, w0: 256 - w1, w1: w1}
	}
	scaleY := float64(sh) / float64(h)
	baseOff := src.PixOffset(b.Min.X, b.Min.Y)
	for dy := range h {
		fy := (float64(dy)+0.5)*scaleY - 0.5
		if fy < 0 {
			fy = 0
		} else if maxY := float64(sh - 1); fy > maxY {
			fy = maxY
		}
		y0 := int(fy)
		y1 := min(y0+1, sh-1)
		wy1 := uint32(math.Round((fy - float64(y0)) * 256))
		wy0 := 256 - wy1
		row0 := src.Pix[baseOff+y0*src.Stride:]
		row1 := src.Pix[baseOff+y1*src.Stride:]
		drow := dst.Pix[dy*dst.Stride:]
		for dx, xt := range xtaps {
			w00 := xt.w0 * wy0
			w10 := xt.w1 * wy0
			w01 := xt.w0 * wy1
			w11 := xt.w1 * wy1
			p00 := row0[xt.i0 : xt.i0+4 : xt.i0+4]
			p10 := row0[xt.i1 : xt.i1+4 : xt.i1+4]
			p01 := row1[xt.i0 : xt.i0+4 : xt.i0+4]
			p11 := row1[xt.i1 : xt.i1+4 : xt.i1+4]
			a00, a10, a01, a11 := uint32(p00[3]), uint32(p10[3]), uint32(p01[3]), uint32(p11[3])
			di := dx * 4
			if a00&a10&a01&a11 == 255 {
				drow[di] = uint8((uint32(p00[0])*w00 + uint32(p10[0])*w10 + uint32(p01[0])*w01 + uint32(p11[0])*w11 + 1<<15) >> 16)
				drow[di+1] = uint8((uint32(p00[1])*w00 + uint32(p10[1])*w10 + uint32(p01[1])*w01 + uint32(p11[1])*w11 + 1<<15) >> 16)
				drow[di+2] = uint8((uint32(p00[2])*w00 + uint32(p10[2])*w10 + uint32(p01[2])*w01 + uint32(p11[2])*w11 + 1<<15) >> 16)
				drow[di+3] = 255
				continue
			}
			// Weight RGB by alpha so transparent neighbors do not bleed dark fringes.
			aw00, aw10, aw01, aw11 := w00*a00, w10*a10, w01*a01, w11*a11
			sumA := aw00 + aw10 + aw01 + aw11
			if sumA == 0 {
				drow[di], drow[di+1], drow[di+2], drow[di+3] = 0, 0, 0, 0
				continue
			}
			half := sumA / 2
			drow[di] = uint8((uint32(p00[0])*aw00 + uint32(p10[0])*aw10 + uint32(p01[0])*aw01 + uint32(p11[0])*aw11 + half) / sumA)
			drow[di+1] = uint8((uint32(p00[1])*aw00 + uint32(p10[1])*aw10 + uint32(p01[1])*aw01 + uint32(p11[1])*aw11 + half) / sumA)
			drow[di+2] = uint8((uint32(p00[2])*aw00 + uint32(p10[2])*aw10 + uint32(p01[2])*aw01 + uint32(p11[2])*aw11 + half) / sumA)
			drow[di+3] = uint8((sumA + 1<<15) >> 16)
		}
	}
	return dst
}

func scaleNearest(img image.Image, w, h int) *image.NRGBA {
	if w <= 0 || h <= 0 {
		return image.NewNRGBA(image.Rectangle{})
	}
	b := img.Bounds()
	dst := image.NewNRGBA(image.Rect(0, 0, w, h))
	if b.Empty() {
		return dst
	}
	src, ok := img.(*image.NRGBA)
	if !ok {
		draw.NearestNeighbor.Scale(dst, dst.Bounds(), img, b, draw.Src, nil)
		return dst
	}
	sw, sh := b.Dx(), b.Dy()
	xoff := make([]int, w)
	for dx := range w {
		xoff[dx] = (dx * sw / w) * 4
	}
	baseOff := src.PixOffset(b.Min.X, b.Min.Y)
	for dy := range h {
		sy := dy * sh / h
		srow := src.Pix[baseOff+sy*src.Stride:]
		drow := dst.Pix[dy*dst.Stride:]
		for dx, sx := range xoff {
			di := dx * 4
			copy(drow[di:di+4], srow[sx:sx+4])
		}
	}
	return dst
}
