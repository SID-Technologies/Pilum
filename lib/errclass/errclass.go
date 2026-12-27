// Package errclass recognizes errors that retrying can't fix: expired or
// rejected credentials and missing permissions. The step runner stops
// retrying when a failed command's output names one, and telemetry reports
// the same class. It also names transient ones, for queries that retry only
// those.
package errclass

import "strings"

// Class is the kind of non-retryable error found in a command's output.
type Class string

const (
	// None means nothing non-retryable was found; the error may be transient.
	None Class = ""
	// Auth means the credentials are expired, invalid or need a fresh login.
	Auth Class = "auth"
	// Permission means the credentials are valid but lack the permission.
	Permission Class = "permission"
)

// nonRetryable lists the error codes and messages the cloud CLIs print for
// credential and permission failures. Codes are matched case-sensitively,
// as the CLIs print them, so a flag such as --allow-unauthenticated or prose
// like "access denied" in a build log doesn't match. Phrases are matched
// without case. Throttling (ThrottlingException, TooManyRequestsException,
// RESOURCE_EXHAUSTED), 5xx and network errors are deliberately absent: those
// can pass on a retry.
var nonRetryable = []struct {
	class   Class
	codes   []string
	phrases []string
}{
	{
		class: Auth,
		codes: []string{
			// AWS
			"ExpiredToken", // also ExpiredTokenException
			"UnrecognizedClientException",
			"InvalidClientTokenId",
			"InvalidSignatureException",
			"AuthFailure",
			// GCP
			"UNAUTHENTICATED",
			// Azure
			"InvalidAuthenticationToken",
			// Cloudflare, as wrangler prints it. 10000 also covers a valid
			// token without the permission.
			"[code: 10000]",
			"[code: 9109]",
		},
		phrases: []string{
			// gcloud, when the stored login has lapsed
			"reauthentication required",
			"invalid_grant",
		},
	},
	{
		class: Permission,
		codes: []string{
			// AWS
			"AccessDenied", // also AccessDeniedException
			// GCP
			"PERMISSION_DENIED",
			// Azure
			"AuthorizationFailed",
		},
	},
}

// NonRetryable returns the class of the first credential or permission
// error named in text, or None.
func NonRetryable(text string) Class {
	lower := strings.ToLower(text)
	for _, c := range nonRetryable {
		for _, code := range c.codes {
			if strings.Contains(text, code) {
				return c.class
			}
		}
		for _, phrase := range c.phrases {
			if strings.Contains(lower, phrase) {
				return c.class
			}
		}
	}
	return None
}

// transient lists messages for failures that often pass on a retry. gcloud,
// aws and az retry these themselves, so it holds what wrangler prints, which
// doesn't.
var transient = []string{
	"fetch failed",               // no connection, or one that dropped
	"[code: 971]",                // Cloudflare: too many requests
	"rate limited",               // Cloudflare, on a 429
	"-> 429",                     // a response that isn't the API's JSON:
	"-> 502", "-> 503", "-> 504", // "GET /accounts/... -> 502 Bad Gateway"
}

// Transient reports whether text names a failure worth retrying.
func Transient(text string) bool {
	if NonRetryable(text) != None {
		return false
	}
	lower := strings.ToLower(text)
	for _, phrase := range transient {
		if strings.Contains(lower, phrase) {
			return true
		}
	}
	return false
}
