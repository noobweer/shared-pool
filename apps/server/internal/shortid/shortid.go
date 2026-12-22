package shortid

import (
	"crypto/rand"
	"math/big"
)

// Human-friendly lowercase alphabet (omits confusing 0/o/1/l/i).
const alphabet = "23456789abcdefghjkmnpqrstuvwxyz"

func New(length int) string {
	if length <= 0 {
		length = 6
	}
	max := big.NewInt(int64(len(alphabet)))
	out := make([]byte, length)
	for i := range out {
		n, err := rand.Int(rand.Reader, max)
		if err != nil {
			panic("shortid: crypto/rand failed: " + err.Error())
		}
		out[i] = alphabet[n.Int64()]
	}
	return string(out)
}
