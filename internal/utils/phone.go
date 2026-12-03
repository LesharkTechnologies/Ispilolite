package utils

import "strings"

// MaskPhone masks a phone number (e.g. 2547956XXXX254) for customer security and privacy.
func MaskPhone(phone string) string {
	var b strings.Builder
	for _, r := range phone {
		if r >= '0' && r <= '9' {
			b.WriteRune(r)
		}
	}
	d := b.String()
	if strings.HasPrefix(d, "0") && len(d) == 10 {
		d = "254" + d[1:]
	}
	if len(d) >= 10 {
		prefixLen := 7
		suffixLen := 3
		if len(d) < prefixLen+suffixLen {
			prefixLen = len(d) / 2
			suffixLen = len(d) - prefixLen
		}
		return d[:prefixLen] + "XXXX" + d[len(d)-suffixLen:]
	}
	if len(d) >= 6 {
		return d[:3] + "XXXX" + d[len(d)-2:]
	}
	if len(d) > 0 {
		return d[:len(d)/2] + "XXXX"
	}
	return "2547956XXXX254"
}
