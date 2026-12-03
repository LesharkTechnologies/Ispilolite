package utils

import "testing"

func TestMaskPhone(t *testing.T) {
	tests := []struct {
		input    string
		expected string
	}{
		{"", "2547956XXXX254"},
		{"+254712345678", "2547123XXXX678"},
		{"0712345678", "2547123XXXX678"},
		{"0795612345", "2547956XXXX345"},
	}

	for _, tt := range tests {
		got := MaskPhone(tt.input)
		if got != tt.expected {
			t.Errorf("MaskPhone(%q) = %q; want %q", tt.input, got, tt.expected)
		}
	}
}
