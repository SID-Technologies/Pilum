package errclass_test

import (
	"testing"

	"github.com/sid-technologies/pilum/lib/errclass"

	"github.com/stretchr/testify/require"
)

func TestNonRetryable(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		text string
		want errclass.Class
	}{
		// AWS
		{"aws expired token", "An error occurred (ExpiredToken) when calling the GetCallerIdentity operation", errclass.Auth},
		{"aws expired token exception", "An error occurred (ExpiredTokenException) when calling the GetFunctionConfiguration operation: The security token included in the request is expired", errclass.Auth},
		{"aws access denied", "An error occurred (AccessDenied) when calling the PutObject operation", errclass.Permission},
		{"aws access denied exception", "An error occurred (AccessDeniedException) when calling the UpdateFunctionCode operation: User is not authorized", errclass.Permission},
		{"aws unrecognized client", "An error occurred (UnrecognizedClientException) when calling the ListFunctions operation: The security token included in the request is invalid.", errclass.Auth},
		{"aws invalid client token id", "An error occurred (InvalidClientTokenId) when calling the GetCallerIdentity operation", errclass.Auth},
		{"aws invalid signature", "An error occurred (InvalidSignatureException) when calling the RegisterTaskDefinition operation", errclass.Auth},
		{"aws auth failure", "An error occurred (AuthFailure) when calling the DescribeInstances operation", errclass.Auth},
		// GCP
		{"gcp unauthenticated", "ERROR: (gcloud.run.services.describe) There was a problem (401 UNAUTHENTICATED)", errclass.Auth},
		{"gcp permission denied", "ERROR: (gcloud.run.deploy) PERMISSION_DENIED: Permission 'run.services.update' denied", errclass.Permission},
		{"gcloud reauthentication", "ERROR: (gcloud.run.deploy) There was a problem refreshing your current auth tokens: Reauthentication required.", errclass.Auth},
		{"gcloud invalid grant", "('invalid_grant: Bad Request', {'error': 'invalid_grant'})", errclass.Auth},
		// Azure
		{"azure authorization failed", "(AuthorizationFailed) The client 'x' does not have authorization to perform action", errclass.Permission},
		{"azure invalid authentication token", "(InvalidAuthenticationToken) The access token is invalid.", errclass.Auth},
		// Cloudflare
		{"cloudflare authentication error", "A request to the Cloudflare API (/accounts/x) failed.\n  Authentication error [code: 10000]", errclass.Auth},
		{"cloudflare invalid token", "Invalid access token [code: 9109]", errclass.Auth},
		// Retryable: must stay None
		{"cloudflare throttled", "Please wait and consider throttling your request speed [code: 971]", errclass.None},
		{"aws throttling", "An error occurred (ThrottlingException) when calling the UpdateFunctionCode operation: Rate exceeded", errclass.None},
		{"aws too many requests", "An error occurred (TooManyRequestsException) when calling the Invoke operation", errclass.None},
		{"gcp resource exhausted", "ERROR: (gcloud.run.deploy) RESOURCE_EXHAUSTED: Quota exceeded", errclass.None},
		{"service unavailable", "An error occurred (503) Service Unavailable", errclass.None},
		{"internal error", "HTTP 500 Internal Server Error", errclass.None},
		{"connection reset", "read tcp 10.0.0.1:443: connection reset by peer", errclass.None},
		{"cloud run flag", "gcloud run deploy api --allow-unauthenticated failed: 503", errclass.None},
		{"empty", "", errclass.None},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			require.Equal(t, tc.want, errclass.NonRetryable(tc.text))
		})
	}
}

func TestTransient(t *testing.T) {
	t.Parallel()

	for text, want := range map[string]bool{
		"✘ [ERROR] fetch failed": true,
		"Please wait and consider throttling your request speed [code: 971]": true,
		"GET /accounts/x/workers/scripts/edge -> 502 Bad Gateway":            true,
		"This Worker does not exist on your account. [code: 10007]":          false,
		"fetch failed: Authentication error [code: 10000]":                   false,
		"command timed out after 30s for edge":                               false,
		"":                                                                   false,
	} {
		require.Equal(t, want, errclass.Transient(text), text)
	}
}
