package util

import (
	"net/url"
	"strings"
)

// secretQueryParams are query parameters that carry credentials in URLs the server builds for itself.
var secretQueryParams = []string{"token", "auth_token"}

// RedactURLSecrets returns s with the values of credential query parameters replaced, for logging.
// Anything that isn't an http(s) URL is returned unchanged.
func RedactURLSecrets(s string) string {
	if !strings.HasPrefix(s, "http://") && !strings.HasPrefix(s, "https://") {
		return s
	}
	u, err := url.Parse(s)
	if err != nil {
		return s
	}
	query := u.Query()
	redacted := false
	for _, param := range secretQueryParams {
		if query.Has(param) {
			query.Set(param, "REDACTED")
			redacted = true
		}
	}
	if !redacted {
		return s
	}
	u.RawQuery = query.Encode()
	return u.String()
}
