package native

import (
	"crypto"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"math/big"
	"os"
	"strings"
	"testing"

	"geblang/internal/runtime"
)

func signatureDict(pairs ...string) runtime.Dict {
	members := map[string]runtime.Value{}
	for i := 0; i < len(pairs); i += 2 {
		members[pairs[i]] = runtime.String{Value: pairs[i+1]}
	}
	return mailDict(members)
}

func callVerify(alg string, key runtime.Value, data, signature []byte, opts ...runtime.Value) (bool, error) {
	args := []runtime.Value{runtime.String{Value: alg}, key, runtime.Bytes{Value: data}, runtime.Bytes{Value: signature}}
	result, err := cryptVerifyFn(append(args, opts...))
	if err != nil {
		return false, err
	}
	return result.(runtime.Bool).Value, nil
}

func isValueError(err error) bool {
	var classified runtime.ClassifiedError
	return errors.As(err, &classified) && classified.Class == "ValueError"
}

func fromHex(t *testing.T, text string) []byte {
	t.Helper()
	out, err := hex.DecodeString(text)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func spkiPEM(t *testing.T, pub crypto.PublicKey) runtime.String {
	t.Helper()
	der, err := x509.MarshalPKIXPublicKey(pub)
	if err != nil {
		t.Fatal(err)
	}
	return runtime.String{Value: string(pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: der}))}
}

func b64url(data []byte) string { return base64.RawURLEncoding.EncodeToString(data) }

func TestCryptVerify_WycheproofVectors(t *testing.T) {
	// Arrange
	raw, err := os.ReadFile("testdata/wycheproof_signatures.json")
	if err != nil {
		t.Fatal(err)
	}
	var file struct {
		Groups []struct {
			File, Alg, EcdsaFormat, PublicKeyPem string
			Tests                                []struct {
				TcID                      int
				Comment, Msg, Sig, Expect string
			}
		}
	}
	if err := json.Unmarshal(raw, &file); err != nil {
		t.Fatal(err)
	}
	if len(file.Groups) == 0 {
		t.Fatal("no vectors")
	}
	for _, group := range file.Groups {
		var opts []runtime.Value
		if group.EcdsaFormat != "" {
			opts = append(opts, signatureDict("ecdsaFormat", group.EcdsaFormat))
		}
		for _, vector := range group.Tests {
			// Act
			valid, err := callVerify(group.Alg, runtime.String{Value: group.PublicKeyPem}, fromHex(t, vector.Msg), fromHex(t, vector.Sig), opts...)

			// Assert
			got := "invalid"
			if valid {
				got = "valid"
			}
			if isValueError(err) {
				got = "badKey"
			} else if err != nil {
				t.Fatalf("%s #%d: %v", group.File, vector.TcID, err)
			}
			if got != vector.Expect {
				t.Errorf("%s #%d (%s): got %s, want %s", group.File, vector.TcID, vector.Comment, got, vector.Expect)
			}
		}
	}
}

func TestCryptSignature_RFC8032Vectors(t *testing.T) {
	// RFC 8032 section 7.1, tests 1 to 3.
	for _, vector := range []struct{ name, secret, public, message, signature string }{
		{"1", "9d61b19deffd5a60ba844af492ec2cc44449c5697b326919703bac031cae7f60", "d75a980182b10ab7d54bfed3c964073a0ee172f3daa62325af021a68f707511a", "",
			"e5564300c360ac729086e2cc806e828a84877f1eb8e5d974d873e065224901555fb8821590a33bacc61e39701cf9b46bd25bf5f0595bbe24655141438e7a100b"},
		{"2", "4ccd089b28ff96da9db6c346ec114e0f5b8a319f35aba624da8cf6ed4fb8a6fb", "3d4017c3e843895a92b70aa74d1b7ebc9c982ccf2ec4968cc0cd55f12af4660c", "72",
			"92a009a9f0d4cab8720e820b5f642540a2b27b5416503f8fb3762223ebdb69da085ac1e43e15996e458f3613d0f11d8c387b2eaeb4302aeeb00d291612bb0c00"},
		{"3", "c5aa8df43f9f837bedb7442f31dcb7b166d38535076f094b85ce3a2e0b4458f7", "fc51cd8e6218a1a38da47ed00230f0580816ed13ba3303ac5deb911548908025", "af82",
			"6291d657deec24024827e69c3abe01a30ce548a284743a445e3680d7db5ac3ac18ff9b538d16f290ae67f760984dc6594a7c15e9716ed28dc027beceea1ec40a"},
	} {
		t.Run(vector.name, func(t *testing.T) {
			// Arrange
			private := ed25519.NewKeyFromSeed(fromHex(t, vector.secret))
			der, err := x509.MarshalPKCS8PrivateKey(private)
			if err != nil {
				t.Fatal(err)
			}
			privatePEM := runtime.String{Value: string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der}))}
			message := runtime.Bytes{Value: fromHex(t, vector.message)}
			jwk := signatureDict("kty", "OKP", "crv", "Ed25519", "x", b64url(fromHex(t, vector.public)))

			// Act
			signed, signErr := cryptSignFn([]runtime.Value{runtime.String{Value: "EdDSA"}, privatePEM, message})
			valid, verifyErr := callVerify("EdDSA", jwk, message.Value, fromHex(t, vector.signature))

			// Assert
			if signErr != nil || verifyErr != nil {
				t.Fatalf("sign: %v, verify: %v", signErr, verifyErr)
			}
			if got := hex.EncodeToString(signed.(runtime.Bytes).Value); got != vector.signature {
				t.Fatalf("signature %s, want %s", got, vector.signature)
			}
			if !valid {
				t.Fatal("the published signature did not verify")
			}
		})
	}
}

func TestCryptVerify_UnsafeKeys_RaiseValueErrorWithoutKeyMaterial(t *testing.T) {
	// Arrange
	odd := func(bits int) []byte {
		n := new(big.Int).Lsh(big.NewInt(1), uint(bits-1))
		return n.SetBit(n, 0, 1).Bytes()
	}
	even := new(big.Int).Lsh(big.NewInt(1), 2047).Bytes()
	good := []byte{1, 0, 1}
	rsaJWK := func(n, e []byte) runtime.Dict {
		return signatureDict("kty", "RSA", "n", b64url(n), "e", b64url(e))
	}
	p256 := elliptic.P256().Params()
	gx, gy := p256.Gx.FillBytes(make([]byte, 32)), p256.Gy.FillBytes(make([]byte, 32))
	ecJWK := func(x, y []byte) runtime.Dict {
		return signatureDict("kty", "EC", "crv", "P-256", "x", b64url(x), "y", b64url(y))
	}
	offCurve := append([]byte(nil), gy...)
	offCurve[31] ^= 1
	edJWK := func(x []byte) runtime.Dict {
		return signatureDict("kty", "OKP", "crv", "Ed25519", "x", b64url(x))
	}
	edBase := ed25519.NewKeyFromSeed(make([]byte, 32)).Public().(ed25519.PublicKey)
	offEdwards := make([]byte, 32)
	offEdwards[0] = 2
	nonCanonical := append([]byte{0xf0}, append([]byte(strings.Repeat("\xff", 30)), 0x7f)...)
	p224, err := ecdsa.GenerateKey(elliptic.P224(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	longExponent := []byte{1, 0, 0, 0, 0, 0, 1, 0, 1}

	for _, tc := range []struct {
		name, alg string
		key       runtime.Value
		want      string
	}{
		{"modulus of 1024 bits", "RS256", rsaJWK(odd(1024), good), "2048 to 8192 bits, got 1024"},
		{"modulus of 2047 bits", "RS256", rsaJWK(odd(2047), good), "got 2047"},
		{"modulus of 8193 bits", "PS256", rsaJWK(odd(8193), good), "got 8193"},
		{"even modulus", "RS256", rsaJWK(even, good), "modulus must be odd"},
		{"exponent of one", "RS256", rsaJWK(odd(2048), []byte{1}), "exponent"},
		{"even exponent", "RS256", rsaJWK(odd(2048), []byte{4}), "exponent"},
		{"exponent of 2^31+1", "RS256", rsaJWK(odd(2048), []byte{0x80, 0, 0, 1}), "exponent"},
		{"exponent over 64 bits", "RS256", rsaJWK(odd(2048), longExponent), "exponent"},
		{"PEM with exponent of 2^31+1", "RS256", spkiPEM(t, &rsa.PublicKey{N: new(big.Int).SetBytes(odd(2048)), E: 1<<31 + 1}), "exponent"},
		{"PEM with 1024-bit modulus", "RS256", spkiPEM(t, &rsa.PublicKey{N: new(big.Int).SetBytes(odd(1024)), E: 65537}), "got 1024"},
		{"point off the curve", "ES256", ecJWK(gx, offCurve), "not on curve P-256"},
		{"all-zero point", "ES256", ecJWK(make([]byte, 32), make([]byte, 32)), "not on curve P-256"},
		{"short coordinate", "ES256", ecJWK(gx[1:], gy), "32 bytes"},
		{"coordinate not reduced", "ES256", ecJWK([]byte(strings.Repeat("\xff", 32)), gy), "not on curve"},
		{"P-224 PEM", "ES256", spkiPEM(t, &p224.PublicKey), "got EC P-224"},
		{"short Ed25519 key", "EdDSA", edJWK(edBase[:31]), "32 bytes"},
		{"Ed25519 key off the curve", "EdDSA", edJWK(offEdwards), "usable curve point"},
		{"non-canonical Ed25519 key", "EdDSA", edJWK(nonCanonical), "usable curve point"},
		{"padded base64url", "EdDSA", signatureDict("kty", "OKP", "crv", "Ed25519", "x", b64url(edBase)+"="), "unpadded base64url"},
		{"line break in base64url", "EdDSA", signatureDict("kty", "OKP", "crv", "Ed25519", "x", b64url(edBase)+"\n"), "unpadded base64url"},
		{"raw key bytes", "EdDSA", runtime.Bytes{Value: edBase}, "not a valid public key"},
		{"unknown curve", "ES256", signatureDict("kty", "EC", "crv", "secp256k1", "x", b64url(gx), "y", b64url(gy)), `crv "secp256k1"`},
		{"key text where alg belongs", b64url(odd(2048)), runtime.String{Value: "x"}, "too long to show"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			// Act
			_, err := callVerify(tc.alg, tc.key, []byte("data"), make([]byte, 64))

			// Assert
			if !isValueError(err) || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("got %v, want a ValueError containing %q", err, tc.want)
			}
			if len(err.Error()) > 220 {
				t.Fatalf("the error repeats its input: %s", err)
			}
		})
	}
}

func TestCryptVerify_PSSWithUnexpectedSaltLength_IsFalse(t *testing.T) {
	// Arrange
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	digest := sha256.Sum256([]byte("data"))
	pub := spkiPEM(t, &key.PublicKey)
	for salt, want := range map[int]bool{32: true, 20: false, 64: false} {
		signature, err := rsa.SignPSS(rand.Reader, key, crypto.SHA256, digest[:], &rsa.PSSOptions{SaltLength: salt})
		if err != nil {
			t.Fatal(err)
		}

		// Act
		valid, err := callVerify("PS256", pub, []byte("data"), signature)

		// Assert
		if err != nil || valid != want {
			t.Fatalf("salt %d: got %v, %v, want %v", salt, valid, err, want)
		}
	}
}
