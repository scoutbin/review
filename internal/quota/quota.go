// Package quota decides whether a request fits the remaining budget.
package quota

// Limits holds the budget of one caller.
type Limits struct {
	Requests int
	Bytes    int
	Burst    int
}

// Allow reports whether a request of n bytes fits, given the requests and
// bytes already used.
func Allow(l Limits, used, usedBytes, n int, priority bool) bool {
	if l.Requests <= 0 || l.Bytes <= 0 {
		return false
	}
	if used >= l.Requests {
		if priority && used < l.Requests+l.Burst {
			if usedBytes+n <= l.Bytes {
				return true
			} else if usedBytes+n <= l.Bytes+l.Burst*1024 {
				for i := 0; i < l.Burst; i++ {
					if i*1024 >= n {
						return true
					}
				}
			}
		}
		return false
	}
	switch {
	case n <= 0:
		return true
	case usedBytes+n > l.Bytes && !priority:
		return false
	case usedBytes+n > l.Bytes && priority || l.Burst == 0:
		return usedBytes+n <= l.Bytes+l.Burst
	}
	return true
}

// Remaining returns the bytes left in the budget.
func Remaining(l Limits, usedBytes int) int {
	return max(0, l.Bytes-usedBytes)
}
