package upload

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"

	"golang.org/x/sync/errgroup"

	"github.com/valksor/fal-go/errs"
	"github.com/valksor/fal-go/option"
	"github.com/valksor/fal-go/transport"
)

const multipartConcurrency = 10

// multipartChunkSize is the size of each multipart chunk. It is a var (not const)
// so tests can shrink it.
var multipartChunkSize = 10 * 1024 * 1024

// multipartUpload uploads large data to the fal CDN in parts. ETags are written
// into a slice preallocated by part count and indexed by part number, so the
// concurrent workers never race and the complete request lists parts in
// ascending order regardless of completion order.
func multipartUpload(ctx context.Context, core *transport.Core, data []byte, contentType, fileName string, o *option.CallOptions) (string, error) {
	tok, err := core.CDNToken(ctx)
	if err != nil {
		return "", err
	}

	// 1. initiate
	initReq, err := http.NewRequestWithContext(ctx, http.MethodPost, tok.BaseURL+"/files/upload/multipart", nil)
	if err != nil {
		return "", err
	}
	initReq.Header.Set("Authorization", tok.AuthHeader())
	initReq.Header.Set("User-Agent", core.UserAgent)
	initReq.Header.Set("Accept", "application/json")
	initReq.Header.Set("Content-Type", contentType)
	if fileName != "" {
		initReq.Header.Set("X-Fal-File-Name", fileName)
	}
	if err := applyLifecycleHeaders(initReq, o); err != nil {
		return "", err
	}
	var init struct {
		AccessURL string `json:"access_url"`
		UploadID  string `json:"uploadId"`
	}
	if err := core.DoJSON(initReq, &init); err != nil {
		return "", err
	}

	// 2. upload parts concurrently
	numParts := (len(data) + multipartChunkSize - 1) / multipartChunkSize
	etags := make([]string, numParts)

	g, gctx := errgroup.WithContext(ctx)
	g.SetLimit(multipartConcurrency)
	for i := range numParts {
		idx := i
		start := idx * multipartChunkSize
		end := min(start+multipartChunkSize, len(data))
		g.Go(func() error {
			etag, err := uploadPart(gctx, core, tok, init.AccessURL, init.UploadID, idx+1, contentType, data[start:end])
			if err != nil {
				return err
			}
			etags[idx] = etag

			return nil
		})
	}
	if err := g.Wait(); err != nil {
		return "", err
	}

	// 3. complete
	type part struct {
		PartNumber int    `json:"partNumber"`
		ETag       string `json:"etag"`
	}
	parts := make([]part, numParts)
	for i, et := range etags {
		parts[i] = part{PartNumber: i + 1, ETag: et}
	}
	body, err := json.Marshal(map[string]any{"parts": parts})
	if err != nil {
		return "", err
	}
	completeReq, err := http.NewRequestWithContext(ctx, http.MethodPost, init.AccessURL+"/multipart/"+url.PathEscape(init.UploadID)+"/complete", bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	completeReq.Header.Set("Authorization", tok.AuthHeader())
	completeReq.Header.Set("User-Agent", core.UserAgent)
	completeReq.Header.Set("Content-Type", "application/json")
	if err := core.DoJSON(completeReq, nil); err != nil {
		return "", err
	}

	return init.AccessURL, nil
}

func uploadPart(ctx context.Context, core *transport.Core, tok transport.Token, accessURL, uploadID string, partNum int, contentType string, chunk []byte) (string, error) {
	u := accessURL + "/multipart/" + url.PathEscape(uploadID) + "/" + strconv.Itoa(partNum)
	req, err := http.NewRequestWithContext(ctx, http.MethodPut, u, bytes.NewReader(chunk))
	if err != nil {
		return "", err
	}
	req.Header.Set("Authorization", tok.AuthHeader())
	req.Header.Set("User-Agent", core.UserAgent)
	req.Header.Set("Content-Type", contentType)
	req.Header.Set("Accept-Encoding", "identity")

	resp, err := core.Do(req) //nolint:bodyclose // body closed via transport.DrainAndClose below
	if err != nil {
		return "", err
	}
	etag := resp.Header.Get("ETag")
	transport.DrainAndClose(resp)
	if etag == "" {
		return "", &errs.Error{Message: "fal: multipart part " + strconv.Itoa(partNum) + " returned no ETag"}
	}

	return etag, nil
}
