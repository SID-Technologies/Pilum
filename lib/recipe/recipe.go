package recipe

import (
	"reflect"
	"strings"

	"github.com/sid-technologies/pilum/lib/configutil"
	"github.com/sid-technologies/pilum/lib/errors"
	serviceinfo "github.com/sid-technologies/pilum/lib/service_info"
)

// Field defines a configuration field for a recipe.
// Used for both required and optional fields.
type Field struct {
	Name        string `yaml:"name"`
	Description string `yaml:"description"`
	Type        string `yaml:"type"`    // string, int, bool, list
	Default     string `yaml:"default"` // default value if not provided
}

// RequiredField is an alias for Field for backwards compatibility.
type RequiredField = Field

// Recipe defines a deployment workflow.
type Recipe struct {
	Name           string  `yaml:"name"`
	Description    string  `yaml:"description"`
	Provider       string  `yaml:"provider"`
	Service        string  `yaml:"service"`
	RequiredFields []Field `yaml:"required_fields"`
	OptionalFields []Field `yaml:"optional_fields"`
	Steps          []Step  `yaml:"steps"`
}

// Step defines a single step in a recipe.
type Step struct {
	Name          string            `yaml:"name"`
	Command       any               `yaml:"command,omitempty"` // string or []string
	ExecutionMode string            `yaml:"execution_mode"`
	EnvVars       map[string]string `yaml:"env_vars,omitempty"`
	BuildFlags    map[string]any    `yaml:"build_flags,omitempty"`
	Timeout       int               `yaml:"timeout,omitempty"`
	Debug         bool              `yaml:"debug,omitempty"`
	// Retries, when set (0 included), is the step's retry count and beats
	// both --retries and default_retries. Use retries: 0 on steps that must
	// not run twice, such as a rollout wait or a job execution.
	Retries *int `yaml:"retries,omitempty"`
	// DefaultRetries applies when neither the step's retries nor --retries
	// is set.
	DefaultRetries int      `yaml:"default_retries,omitempty"`
	Tags           []string `yaml:"tags,omitempty"` // Tags for filtering (e.g., "deploy", "build")

	// AlwaysRun marks the step as a cleanup/restore step that must execute even
	// when an earlier step in the pipeline failed. Think of it as Go's defer or
	// a try/finally — used for restoring source state (e.g., restoring
	// package.json after npm publish mutated it). The pipeline's overall exit
	// code still reflects the original failure; always-run steps just guarantee
	// their cleanup logic runs before the pipeline returns.
	AlwaysRun bool `yaml:"always_run,omitempty"`
}

// ValidateService checks if a service has all required fields for this recipe.
func (r *Recipe) ValidateService(svc *serviceinfo.ServiceInfo) error {
	for _, field := range r.RequiredFields {
		value := getServiceField(svc, field.Name)
		if value == "" && field.Default == "" {
			if field.Name == "template" {
				return errors.New(
					"recipe '%s' requires field '%s': %s\n"+
						"  This is a Dockerfile in YOUR project at _templates/<name>, not something Pilum ships.\n"+
						"  Run 'pilum init' to scaffold one automatically, or see example Dockerfiles per language: "+
						"https://github.com/sid-technologies/pilum/tree/main/examples",
					r.Name, field.Name, field.Description)
			}
			return errors.New("recipe '%s' requires field '%s': %s",
				r.Name, field.Name, field.Description)
		}
	}
	return nil
}

// GetRequiredFields returns the list of required fields with descriptions.
func (r *Recipe) GetRequiredFields() []Field {
	return r.RequiredFields
}

// GetOptionalFields returns the list of optional fields with descriptions.
func (r *Recipe) GetOptionalFields() []Field {
	return r.OptionalFields
}

// getServiceField extracts a field value from ServiceInfo by name.
// Supports nested field names like "homebrew.tap_url".
func getServiceField(svc *serviceinfo.ServiceInfo, fieldName string) string {
	// Map common field names to ServiceInfo struct fields
	fieldMap := map[string]func(*serviceinfo.ServiceInfo) string{
		"name":          func(s *serviceinfo.ServiceInfo) string { return s.Name },
		"description":   func(s *serviceinfo.ServiceInfo) string { return s.Description },
		"type":          func(s *serviceinfo.ServiceInfo) string { return s.Type },
		"project":       func(s *serviceinfo.ServiceInfo) string { return s.Project },
		"license":       func(s *serviceinfo.ServiceInfo) string { return s.License },
		"region":        func(s *serviceinfo.ServiceInfo) string { return s.Region },
		"provider":      func(s *serviceinfo.ServiceInfo) string { return s.Provider },
		"template":      func(s *serviceinfo.ServiceInfo) string { return s.Template },
		"registry_name": func(s *serviceinfo.ServiceInfo) string { return s.RegistryName },
		"image":         func(s *serviceinfo.ServiceInfo) string { return s.Image },
		"mig.name": func(s *serviceinfo.ServiceInfo) string {
			return configutil.GetNestedString(s.Config, "mig", "name")
		},
		"mig.template_base": func(s *serviceinfo.ServiceInfo) string {
			return configutil.GetNestedString(s.Config, "mig", "template_base")
		},
		// Not a real key: a MIG is zonal or regional, so one of the two is required.
		"mig.location": func(s *serviceinfo.ServiceInfo) string {
			zone := configutil.GetNestedString(s.Config, "mig", "zone")
			if zone != "" {
				return zone
			}
			return configutil.GetNestedString(s.Config, "mig", "region")
		},
		"homebrew.project_url": func(s *serviceinfo.ServiceInfo) string {
			return configutil.GetNestedString(s.Config, "homebrew", "project_url")
		},
		"homebrew.tap_url": func(s *serviceinfo.ServiceInfo) string {
			return configutil.GetNestedString(s.Config, "homebrew", "tap_url")
		},
		"homebrew.token_env": func(s *serviceinfo.ServiceInfo) string {
			return configutil.GetNestedString(s.Config, "homebrew", "token_env")
		},
		"npm.scope": func(s *serviceinfo.ServiceInfo) string {
			return configutil.GetNestedString(s.Config, "npm", "scope")
		},
		"npm.registry": func(s *serviceinfo.ServiceInfo) string {
			return configutil.GetNestedString(s.Config, "npm", "registry")
		},
		"npm.token_env": func(s *serviceinfo.ServiceInfo) string {
			return configutil.GetNestedString(s.Config, "npm", "token_env")
		},
		"npm.access": func(s *serviceinfo.ServiceInfo) string {
			return configutil.GetNestedString(s.Config, "npm", "access")
		},
		"cloudflare.account_id": func(s *serviceinfo.ServiceInfo) string {
			return configutil.GetNestedString(s.Config, "cloudflare", "account_id")
		},
		// Not a real key: the account ID is given directly or read from an env var.
		"cloudflare.account": func(s *serviceinfo.ServiceInfo) string {
			id := configutil.GetNestedString(s.Config, "cloudflare", "account_id")
			if id != "" {
				return id
			}
			return configutil.GetNestedString(s.Config, "cloudflare", "account_id_env")
		},
		// Not a real key: the account ID is aws.account_id, or registry_name
		// in configs from before the aws: block.
		"aws.account": func(s *serviceinfo.ServiceInfo) string {
			id := configutil.GetString(configutil.MapFromAny(s.Config["aws"]), "account_id", "")
			if id != "" {
				return id
			}
			return s.RegistryName
		},
		"cloudflare.token_env": func(s *serviceinfo.ServiceInfo) string {
			return configutil.GetNestedString(s.Config, "cloudflare", "token_env")
		},
		"cloudflare.production_branch": func(s *serviceinfo.ServiceInfo) string {
			return configutil.GetNestedString(s.Config, "cloudflare", "production_branch")
		},
		"cloudflare.package_manager": func(s *serviceinfo.ServiceInfo) string {
			return configutil.GetNestedString(s.Config, "cloudflare", "package_manager")
		},
	}

	if getter, exists := fieldMap[fieldName]; exists {
		return getter(svc)
	}

	// Try to get from the raw config map; a dotted name is a nested key.
	if svc.Config != nil {
		value := configutil.GetNestedString(svc.Config, strings.Split(fieldName, ".")...)
		if value != "" {
			return value
		}
	}

	// Try reflection as fallback for any other fields
	v := reflect.ValueOf(svc).Elem()
	t := v.Type()
	for i := range t.NumField() {
		field := t.Field(i)
		yamlTag := field.Tag.Get("yaml")
		if yamlTag == fieldName || field.Name == fieldName {
			fieldVal := v.Field(i)
			if fieldVal.Kind() == reflect.String {
				return fieldVal.String()
			}
		}
	}

	return ""
}
