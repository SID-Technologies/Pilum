package build

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/sid-technologies/pilum/ingredients/aws"
	serviceinfo "github.com/sid-technologies/pilum/lib/service_info"
)

// ResolveImageName returns the fully-qualified image reference.
// CLI tag > service.Version > "latest". gcp-mig-container image > registry override > provider path.
func ResolveImageName(service serviceinfo.ServiceInfo, registry, tag string) string {
	imageBase := imageBaseName(service)

	var imageName string
	switch {
	case service.Type == "gcp-mig-container" && service.Image != "":
		// `image:` is the repository; the tag comes from --tag.
		imageName = service.Image
	case service.Image != "" && !knownImageProvider(service.Provider):
		// A custom recipe's service names its image outright. One that
		// already carries a tag or digest is used as written.
		if hasTagOrDigest(service.Image) {
			return service.Image
		}
		imageName = service.Image
	case registry != "" && !isRegistryName(registry, service):
		imageName = fmt.Sprintf("%s/%s", registry, imageBase)
	default:
		imageName = generateProviderImageName(service, imageBase)
	}

	return fmt.Sprintf("%s:%s", imageName, ResolveTag(service, tag))
}

// GenerateBuildCommand returns the source-compile command and the image name.
// Returns (nil, imageName) for Dockerfile-only services so docker build / push
// downstream still have a tag.
func GenerateBuildCommand(service serviceinfo.ServiceInfo, registry, tag string) ([]string, string) {
	imageName := ResolveImageName(service, registry, tag)

	buildCmd := service.BuildConfig.Cmd
	if buildCmd == "" {
		return nil, imageName
	}

	command := withFlags(buildCmd, service.BuildConfig.FlagArgs())

	return []string{"/bin/sh", "-c", command}, imageName
}

// imageBaseName returns the leaf segment of the image reference (the part
// AFTER the registry/repo). Defaults to the Pilum service name; overridable
// via `image_name:` in pilum.yaml for types like gcp-artifact-registry-image
// where the service identifier and the image identifier should differ.
func imageBaseName(service serviceinfo.ServiceInfo) string {
	if service.ImageName != "" {
		return service.ImageName
	}

	return service.Name
}

// ResolveTag picks the image tag with CLI > pilum.yaml > "latest" precedence.
// CLI wins so CI can inject git-sha tags; pilum.yaml `version:` wins over
// "latest" so platform-image types can pin a deliberate version in source.
func ResolveTag(service serviceinfo.ServiceInfo, cliTag string) string {
	if cliTag != "" {
		return cliTag
	}

	if service.Version != "" {
		return service.Version
	}

	return "latest"
}

// isRegistryName checks if the registry param matches the service's RegistryName
// (meaning it was passed through from service config, not a CLI override).
func isRegistryName(registry string, service serviceinfo.ServiceInfo) bool {
	return registry == service.RegistryName
}

// generateProviderImageName creates the full image name using provider-specific formatting.
// `imageBase` is the leaf segment (caller-resolved from ImageName or Name).
func generateProviderImageName(service serviceinfo.ServiceInfo, imageBase string) string {
	switch service.Provider {
	case "gcp":
		// registry_name is documented and normally used as a bare Artifact
		// Registry repository name (e.g. "romans-dev"), which gets slotted
		// into the region-scoped path below. Tolerate a pasted full host
		// (docker.pkg.dev or the legacy gcr.io) instead of double-wrapping it.
		if host := service.RegistryName; strings.Contains(host, "docker.pkg.dev") || strings.Contains(host, "gcr.io") {
			return fmt.Sprintf("%s/%s", strings.TrimSuffix(host, "/"), imageBase)
		}
		if service.Region != "" && service.Project != "" {
			registryName := service.RegistryName
			if registryName == "" {
				registryName = service.Project
			}
			return fmt.Sprintf("%s-docker.pkg.dev/%s/%s/%s",
				service.Region, service.Project, registryName, imageBase)
		}
	case "aws":
		host := aws.RegistryHost(service)
		if host != "" {
			return host + "/" + imageBase
		}
	case "azure":
		if service.RegistryName != "" {
			// Bare ACR name expected; tolerate a pasted full login server.
			return fmt.Sprintf("%s.azurecr.io/%s", strings.TrimSuffix(service.RegistryName, ".azurecr.io"), imageBase)
		}
	case "github":
		if service.RegistryName != "" {
			return fmt.Sprintf("ghcr.io/%s/%s", service.RegistryName, imageBase)
		}
	case "dockerhub":
		return fmt.Sprintf("docker.io/%s", imageBase)
	default:
		// A provider Pilum doesn't know, such as a custom recipe's:
		// registry_name is the registry and repository path, as written.
		if service.RegistryName != "" {
			return fmt.Sprintf("%s/%s", strings.TrimSuffix(service.RegistryName, "/"), imageBase)
		}
	}
	return imageBase
}

// knownImageProvider reports whether generateProviderImageName builds the
// image path for provider itself.
func knownImageProvider(provider string) bool {
	switch provider {
	case "gcp", "aws", "azure", "github", "dockerhub":
		return true
	default:
		return false
	}
}

// hasTagOrDigest reports whether an image reference ends in :tag or @digest.
// A colon before the last slash is a registry port, not a tag.
func hasTagOrDigest(image string) bool {
	if strings.Contains(image, "@") {
		return true
	}
	return strings.Contains(image[strings.LastIndex(image, "/")+1:], ":")
}

// GenerateBuildCommandString returns just the command string for display/dry-run.
func GenerateBuildCommandString(service serviceinfo.ServiceInfo) string {
	buildCmd := service.BuildConfig.Cmd
	if buildCmd == "" {
		return ""
	}

	return withFlags(buildCmd, service.BuildConfig.FlagArgs())
}

// goBuild finds each `go build` or `go install` in a command, at the start or
// after a separator such as && or ;.
var goBuild = regexp.MustCompile(`(^|[\s;&|(])(go\s+(?:build|install))(\s|$)`)

// withFlags adds build.flags to cmd. The go tool takes flags only before its
// packages (anything after them is read as another package), so for Go they
// go right after each `go build` or `go install`. Other tools, such as cargo,
// take options anywhere, so the flags are appended.
func withFlags(cmd string, flags []string) string {
	if len(flags) == 0 {
		return cmd
	}
	joined := strings.Join(flags, " ")
	if goBuild.MatchString(cmd) {
		return goBuild.ReplaceAllString(cmd, "${1}${2} "+strings.ReplaceAll(joined, "$", "$$")+"${3}")
	}
	return cmd + " " + joined
}
