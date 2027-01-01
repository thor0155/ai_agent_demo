package tool

import (
	"encoding/json"

	"github.com/cockroachdb/errors"
)

// maxList is how many bytes of a list a tool returns. Two full lists and a
// few small results fit into one run with the smallest model
// (agent.LimitsFor), and a CPU reads one in about a minute.
const maxList = 8 << 10

// Newest returns the first items that together stay within what a tool result
// can hold, and whether it left any out.
func Newest[T any](items []T) ([]T, bool, error) {
	size := 0
	for i := range items {
		b, err := json.Marshal(items[i])
		if err != nil {
			return nil, false, errors.WithStack(err)
		}
		if size += len(b) + 1; size > maxList { // with its comma
			return items[:i], true, nil
		}
	}
	return items, false, nil
}
