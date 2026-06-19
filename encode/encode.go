// Package encode produces base64 data URIs for inline file and image payloads.
// Encode, EncodeFile, EncodeImage and the ImageFormat values are re-exported from
// the top-level fal package. ImageFormat lives here (rather than in upload)
// because both encode.EncodeImage and upload's UploadImage take it.
package encode

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/jpeg"
	"image/png"
	"mime"
	"os"
	"path/filepath"

	"github.com/valksor/fal-go/errs"
)

// ImageFormat selects the wire encoding for an image. The zero value encodes as
// JPEG, matching the Python client's format="jpeg" default.
type ImageFormat string

const (
	FormatJPEG ImageFormat = "jpeg"
	FormatPNG  ImageFormat = "png"
)

// Encode returns a base64 data URI for the given bytes. It mirrors
// fal_client.encode.
func Encode(data []byte, contentType string) string {
	return "data:" + contentType + ";base64," + base64.StdEncoding.EncodeToString(data)
}

// EncodeFile reads a file and returns a base64 data URI, detecting the content
// type from the extension. It mirrors fal_client.encode_file.
func EncodeFile(path string) (string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return "", &errs.Error{Message: "fal: reading file: " + err.Error()}
	}
	contentType := mime.TypeByExtension(filepath.Ext(path))
	if contentType == "" {
		contentType = "application/octet-stream"
	}

	return Encode(data, contentType), nil
}

// EncodeImage encodes an image and returns a base64 data URI. It mirrors
// fal_client.encode_image.
//
// Pass FormatJPEG or FormatPNG for an explicit, self-documenting call. The zero
// value (empty ImageFormat) defaults to JPEG, matching fal_client.encode_image's
// format="jpeg" default.
func EncodeImage(img image.Image, format ImageFormat) (string, error) {
	var buf bytes.Buffer
	var contentType string
	switch format {
	case FormatPNG:
		contentType = "image/png"
		if err := png.Encode(&buf, img); err != nil {
			return "", &errs.Error{Message: "fal: encoding png: " + err.Error()}
		}
	case FormatJPEG, "":
		contentType = "image/jpeg"
		if err := jpeg.Encode(&buf, img, nil); err != nil {
			return "", &errs.Error{Message: "fal: encoding jpeg: " + err.Error()}
		}
	default:
		return "", &errs.Error{Message: "fal: unsupported image format: " + string(format)}
	}

	return Encode(buf.Bytes(), contentType), nil
}
