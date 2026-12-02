// Package templates provides embedded build configuration templates.
package templates

import (
	"embed"
	"path/filepath"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"
)

//go:embed builds/*.yaml
var buildsFS embed.FS

// BuildResources represents declared resource requirements for builds.
type BuildResources struct {
	Memory int `yaml:"memory"` // Estimated build memory in MB
}

// BuildConfig represents a language-specific build configuration.
type BuildConfig struct {
	Language  string            `yaml:"language"`
	Version   string            `yaml:"version"`
	Cmd       string            `yaml:"cmd"`
	Resources BuildResources    `yaml:"resources"`
	EnvVars   map[string]string `yaml:"env_vars"`
	Flags     map[string]any    `yaml:"flags"`
}

// languageAliases maps other spellings of build.language to the name of a
// template in builds/.
var languageAliases = map[string]string{
	"golang":     "go",
	"nodejs":     "node",
	"javascript": "node",
	"js":         "node",
	"typescript": "node",
	"ts":         "node",
	"csharp":     "dotnet",
	"c#":         "dotnet",
	"fsharp":     "dotnet",
	"f#":         "dotnet",
	".net":       "dotnet",
	"c++":        "cpp",
	"cxx":        "cpp",
	"rb":         "ruby",
}

// Canonical normalizes a build.language value to its template name. Unknown
// languages pass through, lowercased.
func Canonical(language string) string {
	lang := strings.ToLower(strings.TrimSpace(language))
	canonical, ok := languageAliases[lang]
	if ok {
		return canonical
	}
	return lang
}

// DefaultBuildMemoryMB is the fallback when language is unknown or has no template.
const DefaultBuildMemoryMB = 1024

// MemoryForLanguage returns the estimated build memory in MB for a given language.
// Loads the value from the embedded build template YAML. Falls back to DefaultBuildMemoryMB.
func MemoryForLanguage(language string) int {
	if language == "" {
		return DefaultBuildMemoryMB
	}
	config, err := GetBuildConfig(language)
	if err != nil || config.Resources.Memory == 0 {
		return DefaultBuildMemoryMB
	}
	return config.Resources.Memory
}

// GetAvailableLanguages returns a list of supported build languages.
func GetAvailableLanguages() []string {
	entries, err := buildsFS.ReadDir("builds")
	if err != nil {
		return nil
	}

	var languages []string
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		if strings.HasSuffix(name, ".yaml") {
			lang := strings.TrimSuffix(name, ".yaml")
			languages = append(languages, lang)
		}
	}

	slices.Sort(languages)
	return languages
}

// GetBuildConfig loads the build configuration for a specific language.
func GetBuildConfig(language string) (*BuildConfig, error) {
	filename := filepath.Join("builds", Canonical(language)+".yaml")
	data, err := buildsFS.ReadFile(filename)
	if err != nil {
		return nil, err
	}

	var config BuildConfig
	if err := yaml.Unmarshal(data, &config); err != nil {
		return nil, err
	}

	return &config, nil
}

// GetBuildConfigYAML returns the raw YAML content for a language's build config.
func GetBuildConfigYAML(language string) (string, error) {
	filename := filepath.Join("builds", language+".yaml")
	data, err := buildsFS.ReadFile(filename)
	if err != nil {
		return "", err
	}
	return string(data), nil
}
