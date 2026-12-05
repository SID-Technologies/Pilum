// Package errclass recognizes errors that retrying can't fix: expired or
// rejected credentials and missing permissions. The step runner stops
// retrying when a failed command's output names one, and telemetry reports
// the same class.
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
