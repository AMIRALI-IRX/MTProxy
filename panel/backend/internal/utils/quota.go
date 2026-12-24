package utils

// Quota math. Convention: quota_gb <= 0 means unlimited allocation budget.
// A plan volume of 0 GB means an unlimited-volume plan; an unlimited plan on a
// finite quota is refused. Plan volumes of existing subscriptions created by
// an admin count against that admin's quota; deleting frees volume.

// CanAllocate reports whether adding newVolumeGB on top of usedGB fits quotaGB.
func CanAllocate(quotaGB, usedGB, newVolumeGB float64) bool {
	if quotaGB <= 0 {
		return true // unlimited budget
	}
	if newVolumeGB <= 0 {
		return false // unlimited plan on finite quota
	}
	return usedGB+newVolumeGB <= quotaGB+1e-9
}

// RemainingGB returns the remaining budget; -1 means unlimited.
func RemainingGB(quotaGB, usedGB float64) float64 {
	if quotaGB <= 0 {
		return -1
	}
	r := quotaGB - usedGB
	if r < 0 {
		return 0
	}
	return r
}

// CounterDelta sums positive deltas of a cumulative counter series,
// tolerating resets (container recreation) by counting the post-reset value.
func CounterDelta(values []int64) int64 {
	var total int64
	for i := 1; i < len(values); i++ {
		d := values[i] - values[i-1]
		if d < 0 {
			d = values[i] // counter reset; everything since restart counts
		}
		if d > 0 {
			total += d
		}
	}
	return total
}

// ParseBytes parses docker-style sizes like "1.23MB", "456kB", "0B", "1.2GiB".
func ParseBytes(s string) int64 {
	if s == "" {
		return 0
	}
	units := []struct {
		suffix string
		mult   float64
	}{
		{"TiB", 1 << 40}, {"GiB", 1 << 30}, {"MiB", 1 << 20}, {"KiB", 1 << 10},
		{"TB", 1e12}, {"GB", 1e9}, {"MB", 1e6}, {"kB", 1e3}, {"KB", 1e3}, {"B", 1},
	}
	for _, u := range units {
		if len(s) > len(u.suffix) && s[len(s)-len(u.suffix):] == u.suffix {
			num := s[:len(s)-len(u.suffix)]
			var v float64
			if _, err := parseFloat(num, &v); err == nil {
				return int64(v * u.mult)
			}
			return 0
		}
	}
	var v float64
	if _, err := parseFloat(s, &v); err == nil {
		return int64(v)
	}
	return 0
}

func parseFloat(s string, out *float64) (bool, error) {
	var v float64
	var frac float64 = 1
	seenDigit := false
	seenDot := false
	for _, ch := range s {
		switch {
		case ch >= '0' && ch <= '9':
			seenDigit = true
			if seenDot {
				frac /= 10
				v += float64(ch-'0') * frac
			} else {
				v = v*10 + float64(ch-'0')
			}
		case ch == '.' && !seenDot:
			seenDot = true
		case ch == ' ':
		default:
			return false, errBadNumber
		}
	}
	if !seenDigit {
		return false, errBadNumber
	}
	*out = v
	return true, nil
}

type badNumberError struct{}

func (badNumberError) Error() string { return "bad number" }

var errBadNumber = badNumberError{}
