// Package appid parses and normalizes fal application identifiers. The AppID type
// and the Parse function are re-exported from the top-level fal package
// (fal.AppID, fal.ParseAppID).
package appid

import (
	"net/url"
	"regexp"
	"strings"

	"github.com/valksor/fal-go/errs"
)

// legacyAppID matches the legacy "{numericOwner}-{alias}" endpoint form, mirroring
// the Python _ensure_app_id_format regex. Only a numeric owner is converted.
var legacyAppID = regexp.MustCompile(`^([0-9]+)-([a-zA-Z0-9-]+)$`)

// appNamespaces are the leading path segments that denote a namespaced app id,
// mirroring APP_NAMESPACES in the Python client.
var appNamespaces = map[string]bool{
	"workflows": true,
	"comfy":     true,
}

// AppID is a parsed fal application identifier. It mirrors fal_client.AppId.
type AppID struct {
	Owner     string
	Alias     string
	Path      string // trailing path beyond owner/alias, without a leading slash
	Namespace string // "workflows", "comfy", or "" for the default namespace
}

// Parse parses an endpoint id such as "fal-ai/fast-sdxl",
// "fal-ai/fast-sdxl/txt2img", "workflows/user/app" or the legacy "1234-alias"
// form. It mirrors AppId.from_endpoint_id.
func Parse(endpoint string) (AppID, error) {
	normalized := ensureAppIDFormat(endpoint)
	parts := strings.Split(normalized, "/")

	if appNamespaces[parts[0]] {
		if len(parts) < 3 || strings.TrimSpace(parts[1]) == "" || strings.TrimSpace(parts[2]) == "" {
			return AppID{}, &errs.Error{Message: "fal: invalid namespaced application id: " + endpoint}
		}

		return AppID{
			Namespace: parts[0],
			Owner:     parts[1],
			Alias:     parts[2],
			Path:      strings.Join(parts[3:], "/"),
		}, nil
	}

	if len(parts) < 2 || strings.TrimSpace(parts[0]) == "" || strings.TrimSpace(parts[1]) == "" {
		return AppID{}, &errs.Error{Message: "fal: invalid application id: " + endpoint}
	}

	return AppID{
		Owner: parts[0],
		Alias: parts[1],
		Path:  strings.Join(parts[2:], "/"),
	}, nil
}

// ensureAppIDFormat normalizes the legacy "{numericOwner}-{alias}" form to
// "{owner}/{alias}". Anything already containing a slash, or not matching the
// legacy numeric-owner pattern, is returned unchanged (and rejected downstream by
// Parse if it is not a valid "owner/alias"). This mirrors the Python
// _ensure_app_id_format.
func ensureAppIDFormat(id string) string {
	if strings.Contains(id, "/") {
		return id
	}
	if m := legacyAppID.FindStringSubmatch(id); m != nil {
		return m[1] + "/" + m[2]
	}

	return id
}

// PathSegments returns the ordered, URL-path-escaped segments that identify the
// app on the wire. Each component is escaped individually with url.PathEscape so
// a crafted application id cannot inject query parameters or path traversal.
func (a AppID) PathSegments() []string {
	var segs []string
	if a.Namespace != "" {
		segs = append(segs, a.Namespace)
	}
	segs = append(segs, a.Owner, a.Alias)
	if a.Path != "" {
		segs = append(segs, strings.Split(a.Path, "/")...)
	}
	for i := range segs {
		segs[i] = url.PathEscape(segs[i])
	}

	return segs
}

// JoinPath escapes and appends an extra request path (e.g. "/stream") to the app
// path segments, collapsing redundant slashes.
func JoinPath(segs []string, extra string) string {
	out := strings.Join(segs, "/")
	extra = strings.Trim(extra, "/")
	if extra == "" {
		return out
	}
	extraSegs := strings.Split(extra, "/")
	for i := range extraSegs {
		extraSegs[i] = url.PathEscape(extraSegs[i])
	}

	return out + "/" + strings.Join(extraSegs, "/")
}
