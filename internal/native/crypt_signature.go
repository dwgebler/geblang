package native

import (
	"crypto"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"encoding/base64"
	"encoding/pem"
	"errors"
	"math/big"
	"slices"
	"strconv"
	"strings"

	"geblang/internal/runtime"
)

const (
	signatureMinRSABits    = 2048
	signatureMaxRSABits    = 8192
	signatureMaxShownValue = 32
)

var signatureOptionKeys = []string{"ecdsaFormat"}

type signatureScheme struct {
	hash  crypto.Hash
	curve elliptic.Curve
	pss   bool
	eddsa bool
}

func signatureSchemeFor(alg string) (signatureScheme, bool) {
	switch alg {
	case "ES256":
		return signatureScheme{hash: crypto.SHA256, curve: elliptic.P256()}, true
	case "ES384":
		return signatureScheme{hash: crypto.SHA384, curve: elliptic.P384()}, true
	case "ES512":
		return signatureScheme{hash: crypto.SHA512, curve: elliptic.P521()}, true
	case "RS256":
		return signatureScheme{hash: crypto.SHA256}, true
	case "RS384":
		return signatureScheme{hash: crypto.SHA384}, true
	case "RS512":
		return signatureScheme{hash: crypto.SHA512}, true
	case "PS256":
		return signatureScheme{hash: crypto.SHA256, pss: true}, true
	case "PS384":
		return signatureScheme{hash: crypto.SHA384, pss: true}, true
	case "PS512":
		return signatureScheme{hash: crypto.SHA512, pss: true}, true
	case "EdDSA":
		return signatureScheme{eddsa: true}, true
	}
	return signatureScheme{}, false
}

func (s signatureScheme) keyName() string {
	switch {
	case s.eddsa:
		return "Ed25519"
	case s.curve != nil:
		return "EC " + s.curve.Params().Name
	}
	return "RSA"
}

func (s signatureScheme) digest(data []byte) []byte {
	h := s.hash.New()
	h.Write(data)
	return h.Sum(nil)
}

func registerCryptSignature(r *Registry) {
	r.Register("crypt", "verify", cryptVerifyFn)
	r.Register("crypt", "sign", cryptSignFn)
}

func cryptVerifyFn(args []runtime.Value) (runtime.Value, error) {
	const label = "crypt.verify"
	if len(args) < 4 || len(args) > 5 {
		return nil, OptionValueError("%s expects alg, key, data, signature, and optional opts", label)
	}
	alg, scheme, raw, err := signatureCall(args[0], args[4:], label)
	if err != nil {
		return nil, err
	}
	data, err := signatureData(args[2], label)
	if err != nil {
		return nil, err
	}
	signature, ok := args[3].(runtime.Bytes)
	if !ok {
		return nil, OptionValueError("%s signature must be bytes", label)
	}
	pub, err := signaturePublicKey(args[1], alg, label)
	if err != nil {
		return nil, err
	}
	if err := signatureCheckPublicKey(pub, alg, scheme, label); err != nil {
		return nil, err
	}
	valid, err := scheme.verify(pub, data, signature.Value, raw)
	if err != nil {
		return nil, OptionValueError("%s key cannot be used with %s", label, alg)
	}
	return runtime.Bool{Value: valid}, nil
}

func cryptSignFn(args []runtime.Value) (runtime.Value, error) {
	const label = "crypt.sign"
	if len(args) < 3 || len(args) > 4 {
		return nil, OptionValueError("%s expects alg, privateKey, data, and optional opts", label)
	}
	alg, scheme, raw, err := signatureCall(args[0], args[3:], label)
	if err != nil {
		return nil, err
	}
	data, err := signatureData(args[2], label)
	if err != nil {
		return nil, err
	}
	text, err := jwtKeyPEM(args[1], label)
	if err != nil {
		return nil, optionValueErrorFrom(err)
	}
	priv, err := parsePrivKeyPEM(text, label)
	if err != nil {
		return nil, OptionValueError("%s key is not a valid private key PEM", label)
	}
	signer, ok := priv.(crypto.Signer)
	if !ok {
		return nil, OptionValueError("%s key type is not supported; use RSA, EC or Ed25519", label)
	}
	if err := signatureCheckPublicKey(signer.Public(), alg, scheme, label); err != nil {
		return nil, err
	}
	signature, err := scheme.sign(signer, data, raw)
	if err != nil {
		return nil, OptionValueError("%s cannot sign with this %s key", label, scheme.keyName())
	}
	return runtime.Bytes{Value: signature}, nil
}

func signatureCall(algArg runtime.Value, optsArgs []runtime.Value, label string) (alg string, scheme signatureScheme, raw bool, err error) {
	name, ok := algArg.(runtime.String)
	if !ok {
		return "", scheme, false, OptionValueError("%s alg must be a string", label)
	}
	alg = name.Value
	scheme, ok = signatureSchemeFor(alg)
	if !ok {
		return "", scheme, false, OptionValueError("%s alg %s is not supported; use ES256, ES384, ES512, RS256, RS384, RS512, PS256, PS384, PS512 or EdDSA, spelled exactly", label, signatureShown(alg))
	}
	if len(optsArgs) == 0 {
		return alg, scheme, false, nil
	}
	opts, ok := optsArgs[0].(runtime.Dict)
	if !ok {
		return "", scheme, false, OptionValueError("%s opts must be a dict", label)
	}
	if err := CheckOptionKeys(opts, label, signatureOptionKeys); err != nil {
		return "", scheme, false, err
	}
	value, found := dictLookup(opts, "ecdsaFormat")
	if !found {
		return alg, scheme, false, nil
	}
	if scheme.curve == nil {
		return "", scheme, false, OptionValueError("%s opts.ecdsaFormat applies only to ES256, ES384 and ES512, not %s", label, alg)
	}
	format, ok := value.(runtime.String)
	if !ok || (format.Value != "der" && format.Value != "raw") {
		return "", scheme, false, OptionValueError("%s opts.ecdsaFormat must be \"der\" or \"raw\"", label)
	}
	return alg, scheme, format.Value == "raw", nil
}

// signatureShown withholds a value long enough to be a misplaced key.
func signatureShown(value string) string {
	if len(value) > signatureMaxShownValue {
		return "(too long to show)"
	}
	return strconv.Quote(value)
}

func signatureData(value runtime.Value, label string) ([]byte, error) {
	switch data := value.(type) {
	case runtime.String:
		return []byte(data.Value), nil
	case runtime.Bytes:
		return data.Value, nil
	}
	return nil, OptionValueError("%s data must be a string or bytes", label)
}

func signaturePublicKey(value runtime.Value, alg, label string) (crypto.PublicKey, error) {
	if jwk, ok := value.(runtime.Dict); ok {
		return signatureJWK(jwk, alg, label)
	}
	text, err := jwtKeyPEM(value, label)
	if err != nil {
		return nil, OptionValueError("%s key must be a public key or certificate PEM (string or bytes), or a JWK dict", label)
	}
	if block, _ := pem.Decode([]byte(text)); block != nil && strings.HasSuffix(block.Type, "PRIVATE KEY") {
		return nil, OptionValueError("%s key is a private key; pass the public key, for example crypt.publicKey(privatePem)", label)
	}
	pub, err := parsePublicKeyPEM(text, label)
	if err != nil {
		return nil, OptionValueError("%s key is not a valid public key or certificate PEM", label)
	}
	return pub, nil
}

func signatureJWK(jwk runtime.Dict, alg, label string) (crypto.PublicKey, error) {
	if _, found := dictLookup(jwk, "keys"); found {
		return nil, OptionValueError("%s key is a JWKS document; pass one JWK from its keys", label)
	}
	if _, found := dictLookup(jwk, "d"); found {
		return nil, OptionValueError("%s key is a private JWK; pass the public one", label)
	}
	if value, found := dictLookup(jwk, "alg"); found {
		declared, ok := value.(runtime.String)
		if !ok {
			return nil, OptionValueError("%s JWK alg must be a string", label)
		}
		if declared.Value != alg {
			return nil, OptionValueError("%s JWK is for alg %s, not %s", label, signatureShown(declared.Value), alg)
		}
	}
	if value, found := dictLookup(jwk, "use"); found {
		if use, ok := value.(runtime.String); !ok || use.Value != "sig" {
			return nil, OptionValueError("%s JWK use must be \"sig\"", label)
		}
	}
	switch kty := dictString(jwk, "kty"); kty {
	case "RSA":
		return signatureRSAJWK(jwk, label)
	case "EC":
		return signatureECJWK(jwk, label)
	case "OKP":
		if crv := dictString(jwk, "crv"); crv != "Ed25519" {
			return nil, OptionValueError("%s JWK crv %s is not supported for OKP; use Ed25519", label, signatureShown(crv))
		}
		x, err := signatureJWKMember(jwk, "x", label)
		if err != nil {
			return nil, err
		}
		if len(x) != ed25519.PublicKeySize {
			return nil, OptionValueError("%s JWK x must be %d bytes for Ed25519", label, ed25519.PublicKeySize)
		}
		return ed25519.PublicKey(x), nil
	default:
		return nil, OptionValueError("%s JWK kty %s is not supported; use RSA, EC or OKP", label, signatureShown(kty))
	}
}

func signatureRSAJWK(jwk runtime.Dict, label string) (crypto.PublicKey, error) {
	n, err := signatureJWKMember(jwk, "n", label)
	if err != nil {
		return nil, err
	}
	e, err := signatureJWKMember(jwk, "e", label)
	if err != nil {
		return nil, err
	}
	key, ok := rsaPublicKey(n, e)
	if !ok {
		return nil, signatureExponentError(label)
	}
	return key, nil
}

// rsaPublicKey reads a JWK's modulus and exponent; ok is false for an exponent RSA cannot use.
func rsaPublicKey(n, e []byte) (key *rsa.PublicKey, ok bool) {
	exponent := new(big.Int).SetBytes(e)
	if !signatureExponentInRange(exponent) {
		return nil, false
	}
	return &rsa.PublicKey{N: new(big.Int).SetBytes(n), E: int(exponent.Int64())}, true
}

func signatureECJWK(jwk runtime.Dict, label string) (crypto.PublicKey, error) {
	var curve elliptic.Curve
	switch crv := dictString(jwk, "crv"); crv {
	case "P-256":
		curve = elliptic.P256()
	case "P-384":
		curve = elliptic.P384()
	case "P-521":
		curve = elliptic.P521()
	default:
		return nil, OptionValueError("%s JWK crv %s is not supported for EC; use P-256, P-384 or P-521", label, signatureShown(crv))
	}
	x, err := signatureJWKMember(jwk, "x", label)
	if err != nil {
		return nil, err
	}
	y, err := signatureJWKMember(jwk, "y", label)
	if err != nil {
		return nil, err
	}
	size := (curve.Params().BitSize + 7) / 8
	if len(x) != size || len(y) != size {
		return nil, OptionValueError("%s JWK x and y must each be %d bytes for %s", label, size, curve.Params().Name)
	}
	pub, err := ecdsa.ParseUncompressedPublicKey(curve, slices.Concat([]byte{4}, x, y))
	if err != nil {
		return nil, OptionValueError("%s JWK point is not on curve %s", label, curve.Params().Name)
	}
	return pub, nil
}

func signatureJWKMember(jwk runtime.Dict, name, label string) ([]byte, error) {
	text := dictString(jwk, name)
	decoded, err := base64.RawURLEncoding.DecodeString(text)
	// Re-encoding catches the line breaks and stray bits the decoder ignores.
	if err != nil || text == "" || base64.RawURLEncoding.EncodeToString(decoded) != text {
		return nil, OptionValueError("%s JWK %s must be unpadded base64url", label, name)
	}
	return decoded, nil
}

func signatureExponentInRange(e *big.Int) bool {
	return e.BitLen() <= 31 && e.Bit(0) == 1 && e.Cmp(big.NewInt(3)) >= 0
}

func signatureExponentError(label string) error {
	return OptionValueError("%s RSA exponent must be odd and from 3 to 2147483647", label)
}

func signatureCheckPublicKey(pub crypto.PublicKey, alg string, scheme signatureScheme, label string) error {
	got := ""
	switch key := pub.(type) {
	case *rsa.PublicKey:
		got = "RSA"
	case *ecdsa.PublicKey:
		got = "EC " + key.Curve.Params().Name
	case ed25519.PublicKey:
		got = "Ed25519"
	default:
		return OptionValueError("%s key type is not supported; use RSA, EC or Ed25519", label)
	}
	if want := scheme.keyName(); got != want {
		return OptionValueError("%s: %s needs a key of type %s, got %s", label, alg, want, got)
	}
	switch key := pub.(type) {
	case *rsa.PublicKey:
		if err := signatureCheckRSASize(key, label); err != nil {
			return err
		}
		if key.N.Bit(0) == 0 {
			return OptionValueError("%s RSA modulus must be odd", label)
		}
		if !signatureExponentInRange(big.NewInt(int64(key.E))) {
			return signatureExponentError(label)
		}
	case ed25519.PublicKey:
		if !ed25519UsablePoint(key) {
			return OptionValueError("%s Ed25519 key is not a usable curve point", label)
		}
	}
	return nil
}

func signatureCheckRSASize(key *rsa.PublicKey, label string) error {
	if bits := key.N.BitLen(); bits < signatureMinRSABits || bits > signatureMaxRSABits {
		return OptionValueError("%s RSA key must be %d to %d bits, got %d", label, signatureMinRSABits, signatureMaxRSABits, bits)
	}
	return nil
}

func (s signatureScheme) sign(key crypto.Signer, data []byte, raw bool) ([]byte, error) {
	switch priv := key.(type) {
	case ed25519.PrivateKey:
		return ed25519.Sign(priv, data), nil
	case *rsa.PrivateKey:
		if s.pss {
			return rsa.SignPSS(rand.Reader, priv, s.hash, s.digest(data), &rsa.PSSOptions{SaltLength: rsa.PSSSaltLengthEqualsHash})
		}
		return rsa.SignPKCS1v15(rand.Reader, priv, s.hash, s.digest(data))
	case *ecdsa.PrivateKey:
		if !raw {
			return ecdsa.SignASN1(rand.Reader, priv, s.digest(data))
		}
		rVal, sVal, err := ecdsa.Sign(rand.Reader, priv, s.digest(data))
		if err != nil {
			return nil, err
		}
		size := s.rawIntegerSize()
		out := make([]byte, 2*size)
		rVal.FillBytes(out[:size])
		sVal.FillBytes(out[size:])
		return out, nil
	}
	return nil, errors.New("unsupported key")
}

// verify returns false for a bad signature, and an error only for a key the library refuses.
func (s signatureScheme) verify(pub crypto.PublicKey, data, signature []byte, raw bool) (bool, error) {
	switch key := pub.(type) {
	case ed25519.PublicKey:
		return ed25519.Verify(key, data, signature), nil
	case *rsa.PublicKey:
		var err error
		if s.pss {
			err = rsa.VerifyPSS(key, s.hash, s.digest(data), signature, &rsa.PSSOptions{SaltLength: rsa.PSSSaltLengthEqualsHash})
		} else {
			err = rsa.VerifyPKCS1v15(key, s.hash, s.digest(data), signature)
		}
		if errors.Is(err, rsa.ErrVerification) {
			return false, nil
		}
		return err == nil, err
	case *ecdsa.PublicKey:
		if !raw {
			return ecdsa.VerifyASN1(key, s.digest(data), signature), nil
		}
		size := s.rawIntegerSize()
		if len(signature) != 2*size {
			return false, nil
		}
		rVal, sVal := new(big.Int).SetBytes(signature[:size]), new(big.Int).SetBytes(signature[size:])
		return ecdsa.Verify(key, s.digest(data), rVal, sVal), nil
	}
	return false, errors.New("unsupported key")
}

func (s signatureScheme) rawIntegerSize() int {
	return (s.curve.Params().BitSize + 7) / 8
}
