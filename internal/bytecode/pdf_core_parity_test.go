package bytecode_test

import "testing"

const pdfCoreProbe = `import compress;
import crypt;
import image;
import io;

func attempt(callable run): void {
    try {
        io.println("${run()}");
    } catch (Error e) {
        io.println("${typeof(e)}: ${e.message}");
    }
}

let packed = compress.deflate(bytes.fromString("hello hello hello"), {"level": 9});
let cut = packed.slice(0, 8);
attempt(func(): any { return compress.inflate(packed).toString(); });
attempt(func(): any { return compress.inflatePartial(packed); });
attempt(func(): any { return compress.inflatePartial(cut); });
attempt(func(): any { return compress.inflate(cut); });
attempt(func(): any { return compress.inflate(packed, opts: {"maxBytes": 3}); });
attempt(func(): any { return compress.deflate(packed, {"level": 11}); });

let key = bytes.fromHex("000102030405060708090a0b0c0d0e0f");
let sealed = crypt.aesCbcEncrypt(key: key, iv: key, data: "secret");
attempt(func(): any { return crypt.aesCbcDecrypt(key, key, sealed).toString(); });
attempt(func(): any { return crypt.aesCbcDecrypt(sealed, key, sealed); });
attempt(func(): any { return crypt.aesCbcDecrypt(key, key, key.slice(0, 3)); });
attempt(func(): any { return crypt.rc4(key, crypt.rc4(key, bytes.fromString("old"))).toString(); });
attempt(func(): any { return crypt.rc4(bytes.fromString(""), key); });

class Tile extends image.Image {
    func Tile(string fill) { parent(image.blank(2, 1, fill)._handle); }
}
let tile = Tile("#ff000080");
attempt(func(): any { return tile.pixels().toHex() + " " + tile.pixels(layout: "alpha").toHex(); });
attempt(func(): any { return tile.pixels("cmyk"); });
attempt(func(): any { return image.fromPixels(1, 1, "rgb", bytes.fromHex("0a0b0c")).getPixel(0, 0); });
attempt(func(): any { return image.fromPixels(1, 1, "rgb", key); });
`

const pdfCoreWant = `hello hello hello
{"data": 68656c6c6f2068656c6c6f2068656c6c6f, "complete": true, "error": null, "consumed": 17}
{"data": 68656c6c6f, "complete": false, "error": "unexpected EOF", "consumed": 8}
IOError: compress.inflate: unexpected EOF
IOError: compress.inflate: decompressed data exceeds 3 bytes
ValueError: compress.deflate options.level must be an int from 0 to 9
secret
RuntimeError: crypt.aesCbcDecrypt: wrong padding
ValueError: crypt.aesCbcDecrypt: the data must be a multiple of 16 bytes long (got 3)
old
ValueError: crypt.rc4 key must have 1 to 256 bytes (got 0)
ff000080ff000080 8080
ValueError: image.pixels: layout must be "rgba", "rgb", "gray" or "alpha" (got "cmyk")
#0a0b0cff
ValueError: image.fromPixels: a 1x1 image in "rgb" needs 3 bytes (got 16)
`

func TestPdfCoreFunctions_BothRuntimes_GiveTheSameResultsAndErrors(t *testing.T) {
	if got := parityImageOutputs(t, pdfCoreProbe); got != pdfCoreWant {
		t.Fatalf("got:\n%s\nwant:\n%s", got, pdfCoreWant)
	}
}
