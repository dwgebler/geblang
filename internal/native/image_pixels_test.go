package native

import (
	"bytes"
	"image"
	"image/color"
	"image/draw"
	"math/rand"
	"strings"
	"sync"
	"testing"

	"geblang/internal/runtime"
)

func callNative(t *testing.T, module, name string, args ...runtime.Value) runtime.Value {
	t.Helper()
	out, err := testRegistry().Call(module, name, args)
	if err != nil {
		t.Fatalf("%s.%s: %v", module, name, err)
	}
	return out
}

var testRegistry = sync.OnceValue(NewBuiltinRegistry)

func noisePicture(random *rand.Rand, w, h int) *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	random.Read(img.Pix)
	return img
}

func TestImagePixels_EveryPictureKind_AgreesWithGetPixel(t *testing.T) {
	random := rand.New(rand.NewSource(1))
	rect := image.Rect(0, 0, 13, 9)
	noise := noisePicture(random, 13, 9)
	pictures := map[string]image.Image{
		"nrgba":        noise,
		"cropped":      noise.SubImage(image.Rect(3, 2, 11, 8)),
		"ycbcr":        image.NewYCbCr(rect, image.YCbCrSubsampleRatio420),
		"ycbcr alpha":  image.NewNYCbCrA(rect, image.YCbCrSubsampleRatio420),
		"cropped jpeg": image.NewYCbCr(rect, image.YCbCrSubsampleRatio420).SubImage(image.Rect(3, 2, 11, 8)),
	}
	for _, img := range pictures {
		switch p := img.(type) {
		case *image.YCbCr:
			random.Read(p.Y)
			random.Read(p.Cb)
			random.Read(p.Cr)
		case *image.NYCbCrA:
			random.Read(p.Y)
			random.Read(p.Cb)
			random.Read(p.Cr)
			random.Read(p.A)
		}
	}
	palette := color.Palette{color.NRGBA{200, 100, 7, 3}, color.NRGBA{}, color.RGBA{9, 8, 7, 255}, color.NRGBA{255, 1, 2, 200}}
	paletted := image.NewPaletted(rect, palette)
	for i := range paletted.Pix {
		paletted.Pix[i] = uint8(i % len(palette))
	}
	pictures["paletted"] = paletted
	for name, dst := range map[string]draw.Image{
		"rgba": image.NewRGBA(rect), "nrgba64": image.NewNRGBA64(rect), "rgba64": image.NewRGBA64(rect),
		"gray": image.NewGray(rect), "gray16": image.NewGray16(rect), "cmyk": image.NewCMYK(rect),
	} {
		draw.Draw(dst, rect, noise, image.Point{}, draw.Src)
		pictures[name] = dst
	}

	for name, img := range pictures {
		handle := putImage(img)
		data := callNative(t, "imagenative", "pixels", handle, runtime.String{Value: "rgba"}).(runtime.Bytes).Value
		w, h := img.Bounds().Dx(), img.Bounds().Dy()
		if len(data) != 4*w*h {
			t.Fatalf("%s: %d bytes for %dx%d", name, len(data), w, h)
		}
		for i := 0; i < w*h; i++ {
			want := callNative(t, "imagenative", "getPixel", handle, runtime.NewInt64(int64(i%w)), runtime.NewInt64(int64(i/w))).(runtime.String).Value
			got := formatImageColor(color.NRGBA{data[4*i], data[4*i+1], data[4*i+2], data[4*i+3]})
			if got != want {
				t.Fatalf("%s: pixel %d is %s, getPixel gives %s", name, i, got, want)
			}
		}
	}
}

func TestImagePixels_Gray_MatchesGoForSolidColours(t *testing.T) {
	for r := 0; r < 256; r += 5 {
		for g := 0; g < 256; g += 5 {
			for b := 0; b < 256; b += 5 {
				want := color.GrayModel.Convert(color.NRGBA{uint8(r), uint8(g), uint8(b), 255}).(color.Gray).Y
				if got := grayLevel(uint8(r), uint8(g), uint8(b)); got != want {
					t.Fatalf("gray of %d,%d,%d is %d, want %d", r, g, b, got, want)
				}
			}
		}
	}
}

func BenchmarkImagePixels12MegapixelJpeg(b *testing.B) {
	img := image.NewYCbCr(image.Rect(0, 0, 4000, 3000), image.YCbCrSubsampleRatio420)
	for b.Loop() {
		straightPixels(img)
	}
}

func TestInflate_HugeExpansion_StopsAtTheDefaultLimit(t *testing.T) {
	packed := callNative(t, "compress", "deflate", runtime.Bytes{Value: make([]byte, defaultMaxDecompressedBytes+1)})
	for _, name := range []string{"inflate", "inflatePartial"} {
		_, err := testRegistry().Call("compress", name, []runtime.Value{packed})
		if err == nil || !strings.Contains(err.Error(), "exceeds 268435456 bytes") {
			t.Fatalf("%s: got %v", name, err)
		}
	}
}

func FuzzInflatePartial(f *testing.F) {
	f.Add([]byte("x\x9cKO\xcaI\xccK\x07\x00\x0b6\x02\xd1"), true)
	f.Add([]byte{0, 1, 0, 255}, false)
	f.Fuzz(func(t *testing.T, data []byte, wrapped bool) {
		format := deflateFormatRaw
		if wrapped {
			format = deflateFormatZlib
		}
		key := runtime.String{Value: "format"}
		opts := runtime.NewDictHint(1)
		opts.PutEntry(DictKey(key), runtime.DictEntry{Key: key, Value: runtime.String{Value: format}})
		before := bytes.Clone(data)
		result, err := inflateArgs([]runtime.Value{runtime.Bytes{Value: data}, opts}, "test")
		if err != nil {
			return
		}
		if result.consumed < 0 || result.consumed > len(data) || !bytes.Equal(before, data) {
			t.Fatalf("consumed %d of %d", result.consumed, len(data))
		}
		if result.problem == nil {
			again, err := inflateArgs([]runtime.Value{runtime.Bytes{Value: data[:result.consumed]}, opts}, "test")
			if err != nil || again.problem != nil || !bytes.Equal(again.data, result.data) {
				t.Fatalf("the consumed part alone gives %v %v", err, again.problem)
			}
		}
	})
}
