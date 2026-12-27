package native

import (
	"crypto/ed25519"
	"math/big"
	"slices"
	"sync"
)

var ed25519P = new(big.Int).Sub(new(big.Int).Lsh(big.NewInt(1), 255), big.NewInt(19))

var ed25519D = sync.OnceValue(func() *big.Int {
	d := new(big.Int).ModInverse(big.NewInt(121666), ed25519P)
	return d.Mod(d.Mul(d, big.NewInt(-121665)), ed25519P)
})

// ed25519UsablePoint rejects off-curve keys and small-order ones, whose signatures anyone can forge.
func ed25519UsablePoint(key ed25519.PublicKey) bool {
	encoded := slices.Clone(key)
	encoded[ed25519.PublicKeySize-1] &= 0x7f
	slices.Reverse(encoded)
	y := new(big.Int).SetBytes(encoded)
	if y.Cmp(ed25519P) >= 0 {
		return false
	}
	mod := func(v *big.Int) *big.Int { return v.Mod(v, ed25519P) }
	one := big.NewInt(1)
	ySquared := mod(new(big.Int).Mul(y, y))
	u := mod(new(big.Int).Sub(ySquared, one))
	v := mod(new(big.Int).Mul(ed25519D(), ySquared))
	v.Add(v, one)
	if big.Jacobi(mod(new(big.Int).Mul(u, v)), ed25519P) < 0 {
		return false
	}
	// Orders 1 and 2 have x = 0, order 4 has y = 0, order 8 has x*x = -y*y.
	order8 := new(big.Int).Mul(ySquared, v)
	mod(order8.Add(order8, u))
	return u.Sign() != 0 && y.Sign() != 0 && order8.Sign() != 0
}
