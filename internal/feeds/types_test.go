package feeds

import "testing"

func TestParsePrice(t *testing.T) {
	tests := []struct {
		name    string
		input   string
		wantVal float64
		wantOK  bool
	}{
		{"valid price", "99234.50", 99234.50, true},
		{"valid small", "0.55", 0.55, true},
		{"valid zero", "0", 0, true},
		{"empty string", "", 0, false},
		{"garbage", "abc", 0, false},
		{"null literal", "null", 0, false},
		{"whitespace", " ", 0, false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			val, ok := parsePrice(tt.input, "test")
			if ok != tt.wantOK {
				t.Errorf("parsePrice(%q): ok = %v, want %v", tt.input, ok, tt.wantOK)
			}
			if val != tt.wantVal {
				t.Errorf("parsePrice(%q): val = %v, want %v", tt.input, val, tt.wantVal)
			}
		})
	}
}
