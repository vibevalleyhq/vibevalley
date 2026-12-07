package crdt

import "strings"

// Base62 alphabet in strict ASCII lexicographical order:
// '0'-'9' (48-57) < 'A'-'Z' (65-90) < 'a'-'z' (97-122).
const (
	base62Digits = "0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz"
	base62Len    = 62
	base62Mid    = 31 // 'V'
)

var base62Index [128]int8

func init() {
	for i := range base62Index {
		base62Index[i] = -1
	}
	for i := 0; i < len(base62Digits); i++ {
		base62Index[base62Digits[i]] = int8(i)
	}
}

// IsValidOrderKey reports whether key is a non-empty base62 fractional index
// without trailing zero digits (canonical form).
func IsValidOrderKey(key string) bool {
	if len(key) == 0 {
		return false
	}
	for i := 0; i < len(key); i++ {
		b := key[i]
		if b >= 128 || base62Index[b] < 0 {
			return false
		}
	}
	return key[len(key)-1] != base62Digits[0]
}

// InitialOrderKey returns the deterministic midpoint key for the first child.
func InitialOrderKey() string {
	return string(base62Digits[base62Mid])
}

// OrderKeyBetween computes a deterministic, jitter-free base62 fractional index
// strictly between left and right (left < result < right lexicographically).
// Empty left means -infinity; empty right means +infinity.
func OrderKeyBetween(left, right string) (string, error) {
	if left != "" && !IsValidOrderKey(left) {
		return "", newErr(ErrInvalidArg, "invalid left order key %q", left)
	}
	if right != "" && !IsValidOrderKey(right) {
		return "", newErr(ErrInvalidArg, "invalid right order key %q", right)
	}
	if left != "" && right != "" && left >= right {
		return "", newErr(ErrInvalidArg, "left order key %q must be strictly less than right %q", left, right)
	}

	// Both empty: return midpoint.
	if left == "" && right == "" {
		return InitialOrderKey(), nil
	}

	// Compute fractional midpoint digit-by-digit treating missing trailing digits
	// of left as 0 and missing trailing digits of right as base62Len (or 0 when
	// right is non-empty and we have already matched right's prefix? No: in
	// lexicographical order, a shorter string is LESS than a longer string with
	// the same prefix, which equals padding with digit 0 ONLY because no valid
	// key ends with '0'!).
	var out strings.Builder
	i := 0
	for {
		var a int
		if i < len(left) {
			a = int(base62Index[left[i]])
		} else {
			a = 0
		}

		var b int
		if right == "" {
			b = base62Len
		} else if i < len(right) {
			b = int(base62Index[right[i]])
		} else {
			// right ended before left, impossible since left < right.
			b = base62Len
		}

		if a == b {
			out.WriteByte(base62Digits[a])
			i++
			continue
		}

		if b-a > 1 {
			mid := (a + b) / 2
			if mid == 0 {
				// Avoid trailing '0'; descend one digit.
				out.WriteByte(base62Digits[0])
				out.WriteByte(base62Digits[base62Mid])
				return out.String(), nil
			}
			out.WriteByte(base62Digits[mid])
			return out.String(), nil
		}

		// Adjacent digits: b == a + 1.
		// Write digit 'a' and continue with right = "" (since any suffix after 'a'
		// is strictly less than right starting with 'a+1').
		out.WriteByte(base62Digits[a])
		i++
		for {
			var la int
			if i < len(left) {
				la = int(base62Index[left[i]])
			} else {
				la = 0
			}
			if la < base62Len-1 {
				mid := (la + base62Len) / 2
				if mid <= la {
					mid = la + 1
				}
				out.WriteByte(base62Digits[mid])
				return out.String(), nil
			}
			// la == base62Len - 1 ('z'); carry digit and extend.
			out.WriteByte(base62Digits[base62Len-1])
			i++
		}
	}
}
