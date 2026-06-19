// Package upload implements file and image uploads to the fal storage backends,
// including the multipart path for large files. It is surfaced through
// fal.Client (Upload, UploadFile, UploadImage) and the matching package-level
// functions.
package upload

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/jpeg"
	"image/png"
	"mime"
	"net/http"
	"os"
	"path/filepath"

	"github.com/valksor/fal-go/encode"
	"github.com/valksor/fal-go/errs"
	"github.com/valksor/fal-go/option"
	"github.com/valksor/fal-go/transport"
)

const (
	repoFalV3 = "fal_v3"
	repoFal   = "fal"
	repoCDN   = "cdn" // deprecated alias for fal_v3
)

// multipartThreshold is the size above which uploads switch to multipart. It is
// a var (not const) so tests can shrink it.
var multipartThreshold = 100 * 1024 * 1024

// Upload uploads raw data and returns its public URL. fileName may be "". It
// mirrors fal_client.upload / SyncClient.upload.
func Upload(ctx context.Context, core *transport.Core, data []byte, contentType, fileName string, o *option.CallOptions) (string, error) {
	return upload(ctx, core, data, contentType, fileName, o)
}

// UploadFile uploads a local file and returns its public URL. The content type
// is detected from the extension. It mirrors fal_client.upload_file.
func UploadFile(ctx context.Context, core *transport.Core, path string, o *option.CallOptions) (string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return "", &errs.Error{Message: "fal: reading file: " + err.Error()}
	}
	contentType := mime.TypeByExtension(filepath.Ext(path))
	if contentType == "" {
		contentType = "application/octet-stream"
	}

	return upload(ctx, core, data, contentType, filepath.Base(path), o)
}

// UploadImage encodes an image and uploads it. It mirrors fal_client.upload_image.
//
// Pass encode.FormatJPEG or encode.FormatPNG for an explicit, self-documenting
// call. The zero value (empty ImageFormat) defaults to JPEG, matching
// fal_client.upload_image's format="jpeg" default.
func UploadImage(ctx context.Context, core *transport.Core, img image.Image, format encode.ImageFormat, o *option.CallOptions) (string, error) {
	var buf bytes.Buffer
	var contentType string
	switch format {
	case encode.FormatPNG:
		contentType = "image/png"
		if err := png.Encode(&buf, img); err != nil {
			return "", &errs.Error{Message: "fal: encoding png: " + err.Error()}
		}
	case encode.FormatJPEG, "":
		contentType = "image/jpeg"
		if err := jpeg.Encode(&buf, img, nil); err != nil {
			return "", &errs.Error{Message: "fal: encoding jpeg: " + err.Error()}
		}
	default:
		return "", &errs.Error{Message: "fal: unsupported image format: " + string(format)}
	}

	return upload(ctx, core, buf.Bytes(), contentType, "", o)
}

// normalizeRepositories resolves the ordered, de-duplicated upload chain,
// mirroring the Python _normalize_upload_repositories: the primary defaults to
// "fal_v3", the fallback defaults to ["fal"] when WithFallbackRepository was not
// used, "cdn" is an alias for "fal_v3", and only "fal_v3"/"fal" are valid.
func normalizeRepositories(o *option.CallOptions) ([]string, error) {
	primary := repoFalV3
	if o.Repository != "" {
		primary = o.Repository
	}
	var fallback []string
	if o.FallbackSet {
		fallback = o.FallbackRepository
	} else {
		fallback = []string{repoFal}
	}

	ordered := append([]string{primary}, fallback...)
	seen := map[string]bool{}
	out := make([]string, 0, len(ordered))
	for _, repo := range ordered {
		if repo == repoCDN {
			repo = repoFalV3
		}
		if repo != repoFalV3 && repo != repoFal {
			return nil, &errs.Error{Message: "fal: unsupported upload repository: " + repo}
		}
		if !seen[repo] {
			seen[repo] = true
			out = append(out, repo)
		}
	}

	return out, nil
}

// upload runs the repository fallback chain. Large data destined for the v3 CDN
// is uploaded multipart and returned directly (no fallback), mirroring the Python
// client; otherwise each repository in the chain is tried in order and the next
// is attempted on any failure.
func upload(ctx context.Context, core *transport.Core, data []byte, contentType, fileName string, o *option.CallOptions) (string, error) {
	chain, err := normalizeRepositories(o)
	if err != nil {
		return "", err
	}
	// Surface an invalid lifecycle configuration up front (as Python's
	// _normalize_upload_lifecycle does), before any network call.
	if _, _, err := o.Lifecycle.LifecycleJSON(); err != nil {
		return "", err
	}

	if len(data) > multipartThreshold && chain[0] == repoFalV3 {
		fn := fileName
		if fn == "" {
			fn = "upload.bin"
		}

		return multipartUpload(ctx, core, data, contentType, fn, o)
	}

	var lastErr error
	for _, repo := range chain {
		var (
			url string
			err error
		)
		switch repo {
		case repoFalV3:
			url, err = cdnUpload(ctx, core, data, contentType, fileName, o)
		case repoFal:
			url, err = gcsUpload(ctx, core, data, contentType, fileName, o)
		default:
			err = &errs.Error{Message: "fal: unknown repository: " + repo}
		}
		if err == nil {
			return url, nil
		}
		lastErr = err
	}
	if lastErr == nil {
		lastErr = &errs.Error{Message: "fal: no upload repository configured"}
	}

	return "", lastErr
}

// cdnUpload performs a single-part upload to the fal CDN using a CDN token.
func cdnUpload(ctx context.Context, core *transport.Core, data []byte, contentType, fileName string, o *option.CallOptions) (string, error) {
	tok, err := core.CDNToken(ctx)
	if err != nil {
		return "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, tok.BaseURL+"/files/upload", bytes.NewReader(data))
	if err != nil {
		return "", err
	}
	req.Header.Set("Authorization", tok.AuthHeader())
	req.Header.Set("User-Agent", core.UserAgent)
	req.Header.Set("Content-Type", contentType)
	if fileName != "" {
		req.Header.Set("X-Fal-File-Name", fileName)
	}
	if err := applyLifecycleHeaders(req, o); err != nil {
		return "", err
	}

	var r struct {
		AccessURL string `json:"access_url"`
	}
	if err := core.DoJSON(req, &r); err != nil {
		return "", err
	}

	return r.AccessURL, nil
}

// gcsUpload initiates a GCS upload and PUTs the data to the signed URL.
func gcsUpload(ctx context.Context, core *transport.Core, data []byte, contentType, fileName string, o *option.CallOptions) (string, error) {
	name := fileName
	if name == "" {
		name = "upload.bin"
	}
	initBody, err := json.Marshal(map[string]string{
		"file_name":    name,
		"content_type": contentType,
	})
	if err != nil {
		return "", err
	}
	initReq, err := core.NewRequest(ctx, http.MethodPost, core.RestBase+"/storage/upload/initiate?storage_type=gcs", initBody, nil)
	if err != nil {
		return "", err
	}
	initReq.Header.Set("Accept", "application/json")
	if err := applyLifecycleHeaders(initReq, o); err != nil {
		return "", err
	}

	var init struct {
		UploadURL string `json:"upload_url"`
		FileURL   string `json:"file_url"`
	}
	if err := core.DoJSON(initReq, &init); err != nil {
		return "", err
	}

	putReq, err := http.NewRequestWithContext(ctx, http.MethodPut, init.UploadURL, bytes.NewReader(data))
	if err != nil {
		return "", err
	}
	putReq.Header.Set("Content-Type", contentType)
	resp, err := core.Do(putReq) //nolint:bodyclose // body closed via transport.DrainAndClose below
	if err != nil {
		return "", err
	}
	transport.DrainAndClose(resp)

	return init.FileURL, nil
}

// applyLifecycleHeaders sets both object-lifecycle headers on req when a lifecycle
// is configured, mirroring the Python _object_lifecycle_headers (which sets both
// X-Fal-Object-Lifecycle and X-Fal-Object-Lifecycle-Preference on every upload
// request, CDN and storage alike).
func applyLifecycleHeaders(req *http.Request, o *option.CallOptions) error {
	lc, ok, err := o.Lifecycle.LifecycleJSON()
	if err != nil {
		return err
	}
	if ok {
		req.Header.Set("X-Fal-Object-Lifecycle", lc)
		req.Header.Set("X-Fal-Object-Lifecycle-Preference", lc)
	}

	return nil
}
