package vers

import "strings"

// SplitJunk splits s into the leading junk (everything before the first
// digit), the version (the run of digits and "." from there, ending on a
// digit) and the trailing junk. A later digit run, such as the "64" of "x64",
// is not the version. ok is false when s has no digit.
func SplitJunk(s string) (leadingJunk, ver, trailingJunk string, ok bool) {
	first := strings.IndexFunc(s, isDigit)
	if first < 0 {
		return "", "", "", false
	}
	end, lastDigit := first, first
	for end < len(s) && (isDigit(rune(s[end])) || s[end] == '.') {
		if isDigit(rune(s[end])) {
			lastDigit = end
		}
		end++
	}
	return s[:first], s[first : lastDigit+1], s[lastDigit+1:], true
}

func isDigit(r rune) bool { return r >= '0' && r <= '9' }

// Normalize strips all leading non-digit characters from a version string.
// "bun-v1.3.13" → "1.3.13", "v0.71.0" → "0.71.0", "1.2.3" → "1.2.3".
func Normalize(v string) string {
	_, ver, trailing, ok := SplitJunk(v)
	if !ok {
		return v
	}
	return ver + trailing
}
