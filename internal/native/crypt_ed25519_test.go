package native

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/pem"
	"fmt"
	"strings"
	"testing"

	"geblang/internal/runtime"
)

// smallOrderEd25519Keys are all encodings of the eight points of small order, including the non-canonical ones.
var smallOrderEd25519Keys = map[string]string{
	"order 1":                    "01" + strings.Repeat("00", 31),
	"order 1, sign bit":          "01" + strings.Repeat("00", 30) + "80",
	"order 1, y not reduced":     "ee" + strings.Repeat("ff", 30) + "7f",
	"order 1, both":              "ee" + strings.Repeat("ff", 31),
	"order 2":                    "ec" + strings.Repeat("ff", 30) + "7f",
	"order 2, sign bit":          "ec" + strings.Repeat("ff", 31),
	"order 4":                    strings.Repeat("00", 32),
	"order 4, negative":          strings.Repeat("00", 31) + "80",
	"order 4, y not reduced":     "ed" + strings.Repeat("ff", 30) + "7f",
	"order 4, negative, reduced": "ed" + strings.Repeat("ff", 31),
	"order 8, first":             "26e8958fc2b227b045c3f489f2ef98f0d5dfac05d3c63339b13802886d53fc05",
	"order 8, first negative":    "26e8958fc2b227b045c3f489f2ef98f0d5dfac05d3c63339b13802886d53fc85",
	"order 8, second":            "c7176a703d4dd84fba3c0b760d10670f2a2053fa2c39ccc64ec7fd7792ac037a",
	"order 8, second negative":   "c7176a703d4dd84fba3c0b760d10670f2a2053fa2c39ccc64ec7fd7792ac03fa",
}

func ed25519Key(t *testing.T, encoded string) ed25519.PublicKey {
	t.Helper()
	key, err := hex.DecodeString(encoded)
	if err != nil || len(key) != ed25519.PublicKeySize {
		t.Fatalf("bad test key %s", encoded)
	}
	return key
}

// forgeToken writes a token without a private key: with S = 0 it passes a plain check whenever the hash is a multiple of the key's order.
func forgeToken(t *testing.T, key ed25519.PublicKey) string {
	t.Helper()
	signature := make([]byte, ed25519.SignatureSize)
	signature[0] = 1
	for i := range 1000 {
		signed := tokenPart(`{"alg":"EdDSA"}`) + "." + tokenPart(fmt.Sprintf(`{"sub":"admin","n":%d}`, i))
		if ed25519.Verify(key, []byte(signed), signature) {
			return signed + "." + base64.RawURLEncoding.EncodeToString(signature)
		}
	}
	t.Fatalf("no forgery found for %x", key)
	return ""
}

func tokenPart(text string) string { return base64.RawURLEncoding.EncodeToString([]byte(text)) }

func stringDict(pairs ...string) runtime.Dict {
	entries := map[string]runtime.DictEntry{}
	for i := 0; i < len(pairs); i += 2 {
		key := runtime.String{Value: pairs[i]}
		entries[DictKey(key)] = runtime.DictEntry{Key: key, Value: runtime.String{Value: pairs[i+1]}}
	}
	return runtime.DictFromEntries(entries, nil)
}

// ed25519KeyForms gives every form jwtVerify takes an Ed25519 key in.
func ed25519KeyForms(key ed25519.PublicKey) map[string]runtime.Value {
	jwk := stringDict("kty", "OKP", "crv", "Ed25519", "x", base64.RawURLEncoding.EncodeToString(key))
	set := runtime.String{Value: "keys"}
	der := append([]byte{0x30, 0x2a, 0x30, 0x05, 0x06, 0x03, 0x2b, 0x65, 0x70, 0x03, 0x21, 0x00}, key...)
	text := pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: der})
	return map[string]runtime.Value{
		"JWK": jwk,
		"key set": runtime.DictFromEntries(map[string]runtime.DictEntry{
			DictKey(set): {Key: set, Value: &runtime.List{Elements: []runtime.Value{jwk}}},
		}, nil),
		"PEM":       runtime.String{Value: string(text)},
		"PEM bytes": runtime.Bytes{Value: text},
	}
}

func jwtReason(t *testing.T, token string, key runtime.Value) string {
	t.Helper()
	args := []runtime.Value{runtime.String{Value: token}, key}
	registry := NewRegistry()
	registerCrypt(registry)
	detailed, err := registry.Call("crypt", "jwtVerifyDetailed", args)
	if err != nil {
		t.Fatal(err)
	}
	reason, _ := dictLookup(detailed.(runtime.Dict), "reason")
	payload, err := registry.Call("crypt", "jwtVerify", args)
	if err != nil {
		t.Fatal(err)
	}
	if _, refused := payload.(runtime.Null); refused != (reason.Inspect() != "null") {
		t.Fatalf("jwtVerify gave %s but jwtVerifyDetailed gave reason %s", payload.Inspect(), reason.Inspect())
	}
	return reason.Inspect()
}

func TestJWTVerify_SmallOrderEd25519Key_RejectsForgedToken(t *testing.T) {
	for name, encoded := range smallOrderEd25519Keys {
		key := ed25519Key(t, encoded)
		token := forgeToken(t, key)
		for form, value := range ed25519KeyForms(key) {
			if got := jwtReason(t, token, value); got != "bad_signature" {
				t.Errorf("%s as %s: reason %s, want bad_signature", name, form, got)
			}
		}
	}
}

func TestJWTVerify_InvalidEd25519Key_ReportsBadSignature(t *testing.T) {
	keys := map[string]string{
		"off the curve":            "02" + strings.Repeat("00", 31),
		"y not reduced, on curve":  "f0" + strings.Repeat("ff", 30) + "7f",
		"largest possible y":       strings.Repeat("ff", 31) + "7f",
		"off the curve, sign bit":  "02" + strings.Repeat("00", 30) + "80",
		"largest y, with sign bit": strings.Repeat("ff", 32),
	}
	token := forgeToken(t, ed25519Key(t, smallOrderEd25519Keys["order 1"]))
	for name, encoded := range keys {
		if ed25519UsablePoint(ed25519Key(t, encoded)) {
			t.Errorf("%s: accepted as a usable point", name)
		}
		for form, value := range ed25519KeyForms(ed25519Key(t, encoded)) {
			if got := jwtReason(t, token, value); got != "bad_signature" {
				t.Errorf("%s as %s: reason %s, want bad_signature", name, form, got)
			}
		}
	}
}

func TestJWTVerify_OrdinaryEd25519Key_AcceptsOnlyItsOwnToken(t *testing.T) {
	for i := range 64 {
		seed := bytes.Repeat([]byte{byte(i)}, ed25519.SeedSize)
		private := ed25519.NewKeyFromSeed(seed)
		public := private.Public().(ed25519.PublicKey)
		signed := tokenPart(`{"alg":"EdDSA"}`) + "." + tokenPart(`{"sub":"ada"}`)
		token := signed + "." + base64.RawURLEncoding.EncodeToString(ed25519.Sign(private, []byte(signed)))
		other, _, err := ed25519.GenerateKey(rand.Reader)
		if err != nil {
			t.Fatal(err)
		}
		for form, value := range ed25519KeyForms(public) {
			if got := jwtReason(t, token, value); got != "null" {
				t.Fatalf("seed %d as %s: reason %s, want none", i, form, got)
			}
		}
		for form, value := range ed25519KeyForms(other) {
			if got := jwtReason(t, token, value); got != "bad_signature" {
				t.Fatalf("another key as %s: reason %s, want bad_signature", form, got)
			}
		}
	}
}
