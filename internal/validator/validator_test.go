package validator

import "testing"

func TestNormalizeEthiopianPhone(t *testing.T) {
	cases := []struct {
		raw      string
		want     string
		wantOK   bool
	}{
		{"0911223344", "0911223344", true},
		{"0711223344", "0711223344", true},
		{"+251911223344", "0911223344", true},
		{"+251 71-122-3344", "0711223344", true},
		{"251911223344", "0911223344", true},
		{"0811223344", "", false},
		{"09112233", "", false},
		{"+14165550199", "", false},
	}

	for _, tc := range cases {
		t.Run(tc.raw, func(t *testing.T) {
			got, ok := NormalizeEthiopianPhone(tc.raw)
			if ok != tc.wantOK || got != tc.want {
				t.Fatalf("NormalizeEthiopianPhone(%q) = (%q, %v), want (%q, %v)", tc.raw, got, ok, tc.want, tc.wantOK)
			}
		})
	}
}
