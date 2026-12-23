package upload

import (
	"errors"
	"strings"
	"testing"
)

func TestValidateAndGenerateKey(t *testing.T) {
	pngHeader := []byte{0x89, 0x50, 0x4E, 0x47, 0x0D, 0x0A, 0x1A, 0x0A, 0x00, 0x00, 0x00, 0x0D}
	jpgHeader := []byte{0xFF, 0xD8, 0xFF, 0xE0, 0x00, 0x10, 0x4A, 0x46, 0x49, 0x46}

	cases := []struct {
		name    string
		data    []byte
		wantExt string
		wantErr error
	}{
		{name: "valid PNG", data: pngHeader, wantExt: ".png"},
		{name: "valid JPEG", data: jpgHeader, wantExt: ".jpg"},
		{name: "text renamed to .jpg is refused", data: []byte("plain text pretending to be a jpg"), wantErr: ErrUnsupportedType},
		{name: "empty payload refused", data: nil, wantErr: ErrEmpty},
		{name: "oversized payload refused", data: make([]byte, MaxImageBytes+1), wantErr: ErrTooLarge},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ct, key, err := ValidateAndGenerateKey(tc.data)
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("err = %v, want %v", err, tc.wantErr)
			}
			if tc.wantErr == nil {
				if ct == "" || !strings.HasSuffix(key, tc.wantExt) {
					t.Fatalf("unexpected ct=%q key=%q", ct, key)
				}
			}
		})
	}
}
