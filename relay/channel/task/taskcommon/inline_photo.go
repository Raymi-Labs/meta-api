package taskcommon

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"strings"

	_ "golang.org/x/image/webp"
)

// MaxInlinePhotoBytes bounds the decoded bytes of one gateway photo upload.
const MaxInlinePhotoBytes = 20 << 20

// ValidateInlinePhoto checks a PNG/JPEG/WebP data URI without fetching anything.
// Check decoded size and pixel budget before decoding the image itself.
func ValidateInlinePhoto(value string, budget *int64) (image.Config, error) {
	header, encoded, _ := strings.Cut(value, ",")
	switch header {
	case "data:image/png;base64", "data:image/jpeg;base64", "data:image/webp;base64":
	default:
		return image.Config{}, fmt.Errorf("use a PNG, JPEG or WebP image data URI")
	}
	if len(encoded) > base64.StdEncoding.EncodedLen(MaxInlinePhotoBytes) {
		return image.Config{}, fmt.Errorf("photo exceeds gateway 20 MiB per-image limit")
	}
	raw, err := base64.StdEncoding.Strict().DecodeString(encoded)
	if err != nil || len(raw) == 0 {
		return image.Config{}, fmt.Errorf("invalid photo base64 encoding")
	}
	if len(raw) > MaxInlinePhotoBytes {
		return image.Config{}, fmt.Errorf("photo exceeds gateway 20 MiB per-image limit")
	}
	*budget -= int64(len(raw))
	if *budget < 0 {
		return image.Config{}, fmt.Errorf("photos exceed gateway 64 MiB aggregate limit")
	}
	mime := strings.TrimSuffix(strings.TrimPrefix(header, "data:"), ";base64")
	return ValidatePhotoBytes(raw, mime)
}

// ValidatePhotoBytes applies the same bounded decoder to a binary file upload.
func ValidatePhotoBytes(raw []byte, mime string) (image.Config, error) {
	if len(raw) == 0 || len(raw) > MaxInlinePhotoBytes {
		return image.Config{}, fmt.Errorf("invalid photo byte size")
	}
	switch mime {
	case "image/png", "image/jpeg", "image/webp":
	default:
		return image.Config{}, fmt.Errorf("use a PNG, JPEG or WebP photo")
	}
	cfg, format, err := image.DecodeConfig(bytes.NewReader(raw))
	if err != nil || mime != "image/"+format {
		return image.Config{}, fmt.Errorf("photo content is invalid or does not match its declared PNG/JPEG/WebP format")
	}
	if cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width > 8192 || cfg.Height > 8192 || int64(cfg.Width)*int64(cfg.Height) > 16*1024*1024 {
		return image.Config{}, fmt.Errorf("photo exceeds gateway 8192-pixel side or 16-megapixel decode budget; resize the photo")
	}
	if _, _, err := image.Decode(bytes.NewReader(raw)); err != nil {
		return image.Config{}, fmt.Errorf("photo is damaged or incomplete")
	}
	return cfg, nil
}
