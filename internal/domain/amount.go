package domain

import (
	"encoding/json"
	"math/big"
	"strings"
)

// Keep six decimal places exactly, without float rounding or unbounded exponents.
func SubAmount(n json.Number) *int64 {
	text := n.String()
	if len(text) > 32 || strings.ContainsAny(text, "eE/-+") {
		return nil
	}
	x, ok := new(big.Rat).SetString(text)
	if !ok {
		return nil
	}
	x.Mul(x, big.NewRat(SubUnits, 1))
	if !x.IsInt() || !x.Num().IsInt64() {
		return nil
	}
	v := x.Num().Int64()
	return &v
}
