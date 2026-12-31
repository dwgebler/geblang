package native

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rc4"
	"crypto/subtle"
	"errors"
	"fmt"

	"geblang/internal/runtime"
)

// One message for every kind of bad padding, so the error does not help a padding oracle.
var errCbcPadding = errors.New("crypt.aesCbcDecrypt: wrong padding")

func registerCryptLegacy(r *Registry) {
	r.Register("crypt", "aesCbcEncrypt", aesCbcEncryptFn)
	r.Register("crypt", "aesCbcDecrypt", aesCbcDecryptFn)
	r.Register("crypt", "rc4", rc4Fn)
}

func aesCbcArgs(args []runtime.Value, label string) (cipher.Block, []byte, bool, error) {
	if len(args) != 3 && len(args) != 4 {
		return nil, nil, false, fmt.Errorf("%s expects (key, iv, data, options)", label)
	}
	key, ok := args[0].(runtime.Bytes)
	if !ok {
		return nil, nil, false, fmt.Errorf("%s key must be bytes", label)
	}
	iv, ok := args[1].(runtime.Bytes)
	if !ok {
		return nil, nil, false, fmt.Errorf("%s iv must be bytes", label)
	}
	opts, err := knownOptions(args, 3, label, "padding")
	if err != nil {
		return nil, nil, false, err
	}
	padding, err := choiceOption(opts, label, "padding", "pkcs7", "none")
	if err != nil {
		return nil, nil, false, err
	}
	if n := len(key.Value); n != 16 && n != 24 && n != 32 {
		return nil, nil, false, optionError("%s key must have 16, 24 or 32 bytes (got %d)", label, n)
	}
	if n := len(iv.Value); n != aes.BlockSize {
		return nil, nil, false, optionError("%s iv must have %d bytes (got %d)", label, aes.BlockSize, n)
	}
	block, err := aes.NewCipher(key.Value)
	return block, iv.Value, padding == "pkcs7", err
}

func aesCbcEncryptFn(args []runtime.Value) (runtime.Value, error) {
	const label = "crypt.aesCbcEncrypt"
	block, iv, padded, err := aesCbcArgs(args, label)
	if err != nil {
		return nil, err
	}
	data, err := aeadBytesArg(args[2], label+" data")
	if err != nil {
		return nil, err
	}
	extra := 0
	if padded {
		extra = aes.BlockSize - len(data)%aes.BlockSize
	} else if len(data)%aes.BlockSize != 0 {
		return nil, optionError("%s: without padding the data must be a multiple of %d bytes long (got %d)", label, aes.BlockSize, len(data))
	}
	out := make([]byte, len(data)+extra)
	copy(out[copy(out, data):], bytes.Repeat([]byte{byte(extra)}, extra))
	cipher.NewCBCEncrypter(block, iv).CryptBlocks(out, out)
	return runtime.Bytes{Value: out}, nil
}

func aesCbcDecryptFn(args []runtime.Value) (runtime.Value, error) {
	const label = "crypt.aesCbcDecrypt"
	block, iv, padded, err := aesCbcArgs(args, label)
	if err != nil {
		return nil, err
	}
	data, ok := args[2].(runtime.Bytes)
	if !ok {
		return nil, fmt.Errorf("%s data must be bytes", label)
	}
	if len(data.Value)%aes.BlockSize != 0 {
		return nil, optionError("%s: the data must be a multiple of %d bytes long (got %d)", label, aes.BlockSize, len(data.Value))
	}
	out := make([]byte, len(data.Value))
	cipher.NewCBCDecrypter(block, iv).CryptBlocks(out, data.Value)
	if padded {
		if out, err = stripPKCS7(out); err != nil {
			return nil, err
		}
	}
	return runtime.Bytes{Value: out}, nil
}

// stripPKCS7 checks the whole last block whatever the padding says, so its time does not show where it failed.
func stripPKCS7(data []byte) ([]byte, error) {
	if len(data) == 0 {
		return nil, errCbcPadding
	}
	last := data[len(data)-aes.BlockSize:]
	size := int(last[aes.BlockSize-1])
	good := subtle.ConstantTimeLessOrEq(1, size) & subtle.ConstantTimeLessOrEq(size, aes.BlockSize)
	for i, b := range last {
		inPadding := subtle.ConstantTimeLessOrEq(aes.BlockSize-i, size)
		good &= subtle.ConstantTimeSelect(inPadding, subtle.ConstantTimeByteEq(b, byte(size)), 1)
	}
	if good != 1 {
		return nil, errCbcPadding
	}
	return data[:len(data)-size], nil
}

func rc4Fn(args []runtime.Value) (runtime.Value, error) {
	const label = "crypt.rc4"
	if len(args) != 2 {
		return nil, fmt.Errorf("%s expects (key, data)", label)
	}
	key, ok := args[0].(runtime.Bytes)
	if !ok {
		return nil, fmt.Errorf("%s key must be bytes", label)
	}
	data, ok := args[1].(runtime.Bytes)
	if !ok {
		return nil, fmt.Errorf("%s data must be bytes", label)
	}
	stream, err := rc4.NewCipher(key.Value)
	if err != nil {
		return nil, optionError("%s key must have 1 to 256 bytes (got %d)", label, len(key.Value))
	}
	out := make([]byte, len(data.Value))
	stream.XORKeyStream(out, data.Value)
	return runtime.Bytes{Value: out}, nil
}
