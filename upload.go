package fal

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
)

const (
	repoFalV3 = "fal_v3"
	repoFal   = "fal"
	repoCDN   = "cdn" // deprecated alias for fal_v3
)

// multipartThreshold is the size above which uploads switch to multipart. It is
// a var (not const) so tests can shrink it.
var multipartThreshold = 100 * 1024 * 1024

// ImageFormat is an encoding format for UploadImage.
type ImageFormat string

const (
	FormatJPEG ImageFormat = "jpeg"
	FormatPNG  ImageFormat = "png"
)

// Upload uploads raw data and returns its public URL. file_name may be "". It
// mirrors fal_client.upload / SyncClient.upload.
func (c *Client) Upload(ctx context.Context, data []byte, contentType, fileName string, opts ...UploadOption) (string, error) {
	o := newCallOptions()
	for _, opt := range opts {
		opt.applyUpload(o)
	}
	return c.upload(ctx, data, contentType, fileName, o)
}

// UploadFile uploads a local file and returns its public URL. The content type
// is detected from the extension. It mirrors fal_client.upload_file.
func (c *Client) UploadFile(ctx context.Context, path string, opts ...UploadOption) (string, error) {
	o := newCallOptions()
	for _, opt := range opts {
		opt.applyUpload(o)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return "", &Error{Message: "fal: reading file: " + err.Error()}
	}
	contentType := mime.TypeByExtension(filepath.Ext(path))
	if contentType == "" {
		contentType = "application/octet-stream"
	}
	return c.upload(ctx, data, contentType, filepath.Base(path), o)
}

// UploadImage encodes an image and uploads it. It mirrors fal_client.upload_image.
//
// Pass FormatJPEG or FormatPNG for an explicit, self-documenting call. The zero
// value (empty ImageFormat) defaults to JPEG, matching fal_client.upload_image's
// format="jpeg" default.
func (c *Client) UploadImage(ctx context.Context, img image.Image, format ImageFormat, opts ...UploadOption) (string, error) {
	o := newCallOptions()
	for _, opt := range opts {
		opt.applyUpload(o)
	}
	var buf bytes.Buffer
	var contentType string
	switch format {
	case FormatPNG:
		contentType = "image/png"
		if err := png.Encode(&buf, img); err != nil {
			return "", &Error{Message: "fal: encoding png: " + err.Error()}
		}
	case FormatJPEG, "":
		contentType = "image/jpeg"
		if err := jpeg.Encode(&buf, img, nil); err != nil {
			return "", &Error{Message: "fal: encoding jpeg: " + err.Error()}
		}
	default:
		return "", &Error{Message: "fal: unsupported image format: " + string(format)}
	}
	return c.upload(ctx, buf.Bytes(), contentType, "", o)
}

// normalizeRepositories resolves the ordered, de-duplicated upload chain,
// mirroring the Python _normalize_upload_repositories: the primary defaults to
// "fal_v3", the fallback defaults to ["fal"] when WithFallbackRepository was not
// used, "cdn" is an alias for "fal_v3", and only "fal_v3"/"fal" are valid.
func normalizeRepositories(o *callOptions) ([]string, error) {
	primary := repoFalV3
	if o.repository != "" {
		primary = o.repository
	}
	var fallback []string
	if o.fallbackSet {
		fallback = o.fallbackRepository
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
			return nil, &Error{Message: "fal: unsupported upload repository: " + repo}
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
func (c *Client) upload(ctx context.Context, data []byte, contentType, fileName string, o *callOptions) (string, error) {
	chain, err := normalizeRepositories(o)
	if err != nil {
		return "", err
	}
	// Surface an invalid lifecycle configuration up front (as Python's
	// _normalize_upload_lifecycle does), before any network call.
	if _, _, err := o.lifecycle.lifecycleJSON(); err != nil {
		return "", err
	}

	if len(data) > multipartThreshold && chain[0] == repoFalV3 {
		fn := fileName
		if fn == "" {
			fn = "upload.bin"
		}
		return c.multipartUpload(ctx, data, contentType, fn, o)
	}

	var lastErr error
	for _, repo := range chain {
		var (
			url string
			err error
		)
		switch repo {
		case repoFalV3:
			url, err = c.cdnUpload(ctx, data, contentType, fileName, o)
		case repoFal:
			url, err = c.gcsUpload(ctx, data, contentType, fileName, o)
		default:
			err = &Error{Message: "fal: unknown repository: " + repo}
		}
		if err == nil {
			return url, nil
		}
		lastErr = err
	}
	if lastErr == nil {
		lastErr = &Error{Message: "fal: no upload repository configured"}
	}
	return "", lastErr
}

// cdnUpload performs a single-part upload to the fal CDN using a CDN token.
func (c *Client) cdnUpload(ctx context.Context, data []byte, contentType, fileName string, o *callOptions) (string, error) {
	tok, err := c.cdn.get(ctx)
	if err != nil {
		return "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, tok.baseURL+"/files/upload", bytes.NewReader(data))
	if err != nil {
		return "", err
	}
	req.Header.Set("Authorization", tok.authHeader())
	req.Header.Set("User-Agent", userAgent)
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
	if err := c.doJSON(req, &r); err != nil {
		return "", err
	}
	return r.AccessURL, nil
}

// gcsUpload initiates a GCS upload and PUTs the data to the signed URL.
func (c *Client) gcsUpload(ctx context.Context, data []byte, contentType, fileName string, o *callOptions) (string, error) {
	name := fileName
	if name == "" {
		name = "upload.bin"
	}
	initBody, _ := json.Marshal(map[string]string{
		"file_name":    name,
		"content_type": contentType,
	})
	initReq, err := c.newRequest(ctx, http.MethodPost, c.restBase+"/storage/upload/initiate?storage_type=gcs", initBody, nil)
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
	if err := c.doJSON(initReq, &init); err != nil {
		return "", err
	}

	putReq, err := http.NewRequestWithContext(ctx, http.MethodPut, init.UploadURL, bytes.NewReader(data))
	if err != nil {
		return "", err
	}
	putReq.Header.Set("Content-Type", contentType)
	resp, err := c.do(putReq)
	if err != nil {
		return "", err
	}
	drainAndClose(resp)
	return init.FileURL, nil
}

// applyLifecycleHeaders sets both object-lifecycle headers on req when a lifecycle
// is configured, mirroring the Python _object_lifecycle_headers (which sets both
// X-Fal-Object-Lifecycle and X-Fal-Object-Lifecycle-Preference on every upload
// request, CDN and storage alike).
func applyLifecycleHeaders(req *http.Request, o *callOptions) error {
	lc, ok, err := o.lifecycle.lifecycleJSON()
	if err != nil {
		return err
	}
	if ok {
		req.Header.Set("X-Fal-Object-Lifecycle", lc)
		req.Header.Set("X-Fal-Object-Lifecycle-Preference", lc)
	}
	return nil
}
