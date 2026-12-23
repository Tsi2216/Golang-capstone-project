package upload

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
)

// MaxImageBytes caps dish image uploads at 2 MiB.
const MaxImageBytes = 2 << 20

var (
	ErrEmpty           = errors.New("uploaded file is empty")
	ErrTooLarge        = errors.New("uploaded file exceeds 2 MiB limit")
	ErrUnsupportedType = errors.New("image must be JPEG, PNG, or WebP")
)

var allowedContentTypes = map[string]string{
	"image/jpeg": ".jpg",
	"image/png":  ".png",
	"image/webp": ".webp",
}

// ValidateAndGenerateKey sniffs content bytes (never trusting the filename or header)
// and returns the detected MIME type and a non-guessable generated storage key.
func ValidateAndGenerateKey(data []byte) (contentType string, key string, err error) {
	if len(data) == 0 {
		return "", "", ErrEmpty
	}
	if len(data) > MaxImageBytes {
		return "", "", ErrTooLarge
	}

	ct := http.DetectContentType(data)
	ext, ok := allowedContentTypes[ct]
	if !ok {
		return "", "", ErrUnsupportedType
	}

	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", "", err
	}
	return ct, fmt.Sprintf("dish-%s%s", hex.EncodeToString(b[:]), ext), nil
}
