package fal

import "encoding/json"

// ObjectExpiration is a symbolic upload lifetime. The valid values are the
// Expire* constants below; any other value is rejected when the upload is
// performed. For an explicit duration (the Python client's integer form) set
// StorageSettings.ExpiresInSeconds instead.
type ObjectExpiration string

const (
	ExpireNever     ObjectExpiration = "never"
	ExpireImmediate ObjectExpiration = "immediate"
	Expire1h        ObjectExpiration = "1h"
	Expire1d        ObjectExpiration = "1d"
	Expire7d        ObjectExpiration = "7d"
	Expire30d       ObjectExpiration = "30d"
	Expire1y        ObjectExpiration = "1y"
)

// expirationSeconds maps the symbolic values to durations in seconds, matching
// _UPLOAD_LIFECYCLE_EXPIRATION_VALUES. "never" has no duration.
var expirationSeconds = map[ObjectExpiration]int{
	ExpireImmediate: 60,
	Expire1h:        3600,
	Expire1d:        86400,
	Expire7d:        604800,
	Expire30d:       2592000,
	Expire1y:        31536000,
}

// StorageACLDecision is an access decision for an uploaded object.
type StorageACLDecision string

const (
	ACLHide   StorageACLDecision = "hide"
	ACLForbid StorageACLDecision = "forbid"
	ACLAllow  StorageACLDecision = "allow"
)

// StorageACLRule grants a per-user decision. It mirrors fal_client.StorageACLRule.
type StorageACLRule struct {
	User     string             `json:"user"`
	Decision StorageACLDecision `json:"decision"`
}

// StorageACL is the access-control list for an uploaded object. It mirrors
// fal_client.StorageACL.
type StorageACL struct {
	Default *StorageACLDecision `json:"default,omitempty"`
	Rules   []StorageACLRule    `json:"rules,omitempty"`
}

// StorageSettings configures the lifecycle of an uploaded object. It mirrors
// fal_client.StorageSettings.
type StorageSettings struct {
	// ExpiresIn must be one of the Expire* constants (or empty for the server
	// default). An invalid value surfaces as an error from the upload call.
	ExpiresIn ObjectExpiration
	// ExpiresInSeconds is an explicit expiration in seconds (must be > 0), the
	// equivalent of the Python client's integer ObjectExpiration. When non-zero it
	// takes precedence over ExpiresIn.
	ExpiresInSeconds int
	InitialACL       *StorageACL
}

// expirationDurationSeconds resolves the configured expiration to a number of
// seconds, mirroring _get_upload_expiration_duration_seconds. The bool is false
// when no duration applies ("never" or unset).
func (s *StorageSettings) expirationDurationSeconds() (int, bool, error) {
	if s.ExpiresInSeconds != 0 {
		if s.ExpiresInSeconds <= 0 {
			return 0, false, &Error{Message: "fal: ExpiresInSeconds must be greater than 0"}
		}
		return s.ExpiresInSeconds, true, nil
	}
	if s.ExpiresIn == "" || s.ExpiresIn == ExpireNever {
		return 0, false, nil
	}
	secs, ok := expirationSeconds[s.ExpiresIn]
	if !ok {
		return 0, false, &Error{Message: "fal: invalid expiration: " + string(s.ExpiresIn)}
	}
	return secs, true, nil
}

// lifecycleJSON renders the object-lifecycle header value. The bool is false when
// the settings are empty and the header should be omitted.
func (s *StorageSettings) lifecycleJSON() (string, bool, error) {
	if s == nil {
		return "", false, nil
	}
	payload := map[string]any{}
	if secs, ok, err := s.expirationDurationSeconds(); err != nil {
		return "", false, err
	} else if ok {
		payload["expiration_duration_seconds"] = secs
	}
	if s.InitialACL != nil {
		payload["initial_acl"] = s.InitialACL
	}
	if len(payload) == 0 {
		return "", false, nil
	}
	b, err := json.Marshal(payload)
	if err != nil {
		return "", false, err
	}
	return string(b), true, nil
}
