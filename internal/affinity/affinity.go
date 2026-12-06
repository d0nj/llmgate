package affinity

import (
	"hash/fnv"
	"math/bits"
)

func Score(scope, keyID string) uint64 {
	hash := fnv.New64a()
	hash.Write([]byte(scope))
	hash.Write([]byte{0})
	hash.Write([]byte(keyID))
	return bits.ReverseBytes64(hash.Sum64())
}
