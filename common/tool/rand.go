package tool

import (
	"crypto/rand"
	"math/big"
)

const letterBytes = "0123456789abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ"

func RandStringBytes(n int) string {
	b := make([]byte, n)
	limit := big.NewInt(int64(len(letterBytes)))
	for i := range b {
		index, err := rand.Int(rand.Reader, limit)
		if err != nil {
			panic(err)
		}
		b[i] = letterBytes[index.Int64()]
	}
	return string(b)
}
