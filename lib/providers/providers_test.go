package providers_test

import (
	"testing"

	"github.com/sid-technologies/pilum/lib/providers"

	"github.com/stretchr/testify/require"
)

func TestIsValidProvider(t *testing.T) {
	t.Parallel()

	tests := []struct {
		provider string
		valid    bool
	}{
		{"gcp", true},
		{"aws", true},
		{"azure", true},
		{"homebrew", true},
		{"npm", true},
		{"invalid", false},
		{"", false},
	}

	for _, tt := range tests {
		t.Run(tt.provider, func(t *testing.T) {
			t.Parallel()
			require.Equal(t, tt.valid, providers.IsValidProvider(tt.provider))
		})
	}
}

func TestIsValidService(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		provider string
		service  string
		valid    bool
	}{
		{"gcp cloud-run", "gcp", "cloud-run", true},
		{"gcp cloud-run-job", "gcp", "cloud-run-job", true},
		{"gcp mig-container", "gcp", "mig-container", true},
		{"gcp gke", "gcp", "gke", false},
		{"gcp invalid", "gcp", "invalid", false},
		{"aws lambda", "aws", "lambda", true},
		{"aws ecs", "aws", "ecs", true},
		{"aws invalid", "aws", "fargate", false},
		{"cloudflare workers", "cloudflare", "workers", true},
		{"homebrew empty", "homebrew", "", true},
		{"homebrew with service", "homebrew", "something", false},
		{"npm empty", "npm", "", true},
		{"npm with service", "npm", "something", false},
		{"invalid provider", "invalid", "cloud-run", false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			require.Equal(t, tt.valid, providers.IsValidService(tt.provider, tt.service))
		})
	}
}

func TestGetProviders(t *testing.T) {
	t.Parallel()

	providerList := providers.GetProviders()

	require.Contains(t, providerList, "gcp")
	require.Contains(t, providerList, "aws")
	require.Contains(t, providerList, "azure")
	require.Contains(t, providerList, "homebrew")
	require.Contains(t, providerList, "npm")
}

func TestGetServices(t *testing.T) {
	t.Parallel()

	gcpServices := providers.GetServices("gcp")
	require.Contains(t, gcpServices, "cloud-run")
	require.Contains(t, gcpServices, "cloud-run-job")
	require.Contains(t, gcpServices, "mig-container")

	awsServices := providers.GetServices("aws")
	require.Contains(t, awsServices, "lambda")

	homebrewServices := providers.GetServices("homebrew")
	require.Empty(t, homebrewServices)

	npmServices := providers.GetServices("npm")
	require.Empty(t, npmServices)

	invalidServices := providers.GetServices("invalid")
	require.Nil(t, invalidServices)
}

func TestGetAllRecipeKeys(t *testing.T) {
	t.Parallel()

	keys := providers.GetAllRecipeKeys()

	require.Contains(t, keys, "gcp-cloud-run")
	require.Contains(t, keys, "gcp-cloud-run-job")
	require.Contains(t, keys, "gcp-mig-container")
	require.Contains(t, keys, "aws-lambda")
	require.Contains(t, keys, "homebrew")
	require.Contains(t, keys, "npm")
}

func TestGetProviderName(t *testing.T) {
	t.Parallel()

	require.Equal(t, "Google Cloud Platform", providers.GetProviderName("gcp"))
	require.Equal(t, "Amazon Web Services", providers.GetProviderName("aws"))
	require.Equal(t, "invalid", providers.GetProviderName("invalid"))
}

func TestDefaultRecipeKey(t *testing.T) {
	t.Parallel()

	require.Equal(t, "cloudflare-pages", providers.DefaultRecipeKey("cloudflare"))
	require.Empty(t, providers.DefaultRecipeKey("gcp"))
	require.Empty(t, providers.DefaultRecipeKey("invalid"))
}
