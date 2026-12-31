package native

import (
	"fmt"
	"image"
	"image/color"

	"geblang/internal/runtime"
)

var pixelLayoutSizes = map[string]int{"rgba": 4, "rgb": 3, "gray": 1, "alpha": 1}

func registerImagePixels(r *Registry) {
	r.Register("imagenative", "pixels", imagePixelsFn)
	r.Register("imagenative", "fromPixels", imageFromPixelsFn)
}

func pixelLayoutArg(v runtime.Value, label string) (string, int, error) {
	layout, ok := v.(runtime.String)
	if !ok {
		return "", 0, fmt.Errorf("%s: layout must be a string", label)
	}
	size, known := pixelLayoutSizes[layout.Value]
	if !known {
		return "", 0, optionError(`%s: layout must be "rgba", "rgb", "gray" or "alpha" (got %q)`, label, layout.Value)
	}
	return layout.Value, size, nil
}

func imagePixelsFn(args []runtime.Value) (runtime.Value, error) {
	const label = "image.pixels"
	if len(args) != 2 {
		return nil, fmt.Errorf("%s expects (handle, layout)", label)
	}
	img, err := imageFromHandle(args[0], label)
	if err != nil {
		return nil, err
	}
	layout, size, err := pixelLayoutArg(args[1], label)
	if err != nil {
		return nil, err
	}
	pix := straightPixels(img)
	if layout == "rgba" {
		return runtime.Bytes{Value: pix}, nil
	}
	out := make([]byte, len(pix)/4*size)
	for from, to := 0, 0; from < len(pix); from, to = from+4, to+size {
		p := pix[from : from+4 : from+4]
		switch layout {
		case "rgb":
			copy(out[to:to+3], p)
		case "gray":
			out[to] = grayLevel(p[0], p[1], p[2])
		case "alpha":
			out[to] = p[3]
		}
	}
	return runtime.Bytes{Value: out}, nil
}

// grayLevel is color.GrayModel for a solid colour; the model itself darkens transparent ones.
func grayLevel(r, g, b uint8) uint8 {
	r32, g32, b32 := uint32(r)*0x101, uint32(g)*0x101, uint32(b)*0x101
	return uint8((19595*r32 + 38470*g32 + 7471*b32 + 1<<15) >> 24)
}

// straightPixels copies an image as RGBA rows whose colours are not multiplied by the alpha, as getPixel gives them.
func straightPixels(img image.Image) []byte {
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	out := make([]byte, 4*w*h)
	switch src := img.(type) {
	case *image.NRGBA:
		for y := 0; y < h; y++ {
			copy(out[4*w*y:4*w*(y+1)], src.Pix[src.PixOffset(b.Min.X, b.Min.Y+y):])
		}
	case *image.Paletted:
		var colours [256]color.NRGBA
		for i, c := range src.Palette {
			colours[i] = color.NRGBAModel.Convert(c).(color.NRGBA)
		}
		forEachPixel(b, out, func(x, y int) color.NRGBA { return colours[src.ColorIndexAt(x, y)] })
	case image.RGBA64Image:
		forEachPixel(b, out, func(x, y int) color.NRGBA { return straightColour(src.RGBA64At(x, y)) })
	default:
		forEachPixel(b, out, func(x, y int) color.NRGBA {
			return color.NRGBAModel.Convert(img.At(x, y)).(color.NRGBA)
		})
	}
	return out
}

func forEachPixel(b image.Rectangle, out []byte, at func(x, y int) color.NRGBA) {
	i := 0
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			c := at(x, y)
			out[i], out[i+1], out[i+2], out[i+3] = c.R, c.G, c.B, c.A
			i += 4
		}
	}
}

func straightColour(c color.RGBA64) color.NRGBA {
	r, g, b, a := uint32(c.R), uint32(c.G), uint32(c.B), uint32(c.A)
	if a == 0 {
		return color.NRGBA{}
	}
	if a != 0xffff {
		r, g, b = r*0xffff/a, g*0xffff/a, b*0xffff/a
	}
	return color.NRGBA{R: uint8(r >> 8), G: uint8(g >> 8), B: uint8(b >> 8), A: uint8(a >> 8)}
}

func imageFromPixelsFn(args []runtime.Value) (runtime.Value, error) {
	const label = "image.fromPixels"
	if len(args) != 4 {
		return nil, fmt.Errorf("%s expects (width, height, layout, data)", label)
	}
	w, ok1 := AsInt64(args[0])
	h, ok2 := AsInt64(args[1])
	if !ok1 || !ok2 || w <= 0 || h <= 0 {
		return nil, optionError("%s: width and height must be positive ints", label)
	}
	if err := checkImagePixels(w, h, DefaultImageMaxPixels, label); err != nil {
		return nil, err
	}
	layout, size, err := pixelLayoutArg(args[2], label)
	if err != nil {
		return nil, err
	}
	data, ok := args[3].(runtime.Bytes)
	if !ok {
		return nil, fmt.Errorf("%s: data must be bytes", label)
	}
	if want := w * h * int64(size); int64(len(data.Value)) != want {
		return nil, optionError("%s: a %dx%d image in %q needs %d bytes (got %d)", label, w, h, layout, want, len(data.Value))
	}
	dst := image.NewNRGBA(image.Rect(0, 0, int(w), int(h)))
	if layout == "rgba" {
		copy(dst.Pix, data.Value)
		return putImage(dst), nil
	}
	for from, to := 0, 0; to < len(dst.Pix); from, to = from+size, to+4 {
		p := dst.Pix[to : to+4 : to+4]
		p[3] = 255
		switch layout {
		case "rgb":
			copy(p[:3], data.Value[from:from+3])
		case "gray":
			p[0], p[1], p[2] = data.Value[from], data.Value[from], data.Value[from]
		case "alpha":
			p[3] = data.Value[from]
		}
	}
	return putImage(dst), nil
}
