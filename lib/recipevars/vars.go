// Package recipevars fills in the ${...} variables in recipe step commands.
//
// A variable is one of the built-in names below, or a dotted path into the
// service's pilum.yaml (after --env overrides), such as ${fly.app}. A field
// the recipe declares with a default resolves to that default when the
// service leaves it unset. Anything else is an error, so a typo fails
// `pilum check` instead of reaching the shell as literal text. $${VAR}
// passes a literal ${VAR} through, for shell variables.
package recipevars

import (
	"strings"

	"github.com/sid-technologies/pilum/lib/configutil"
	"github.com/sid-technologies/pilum/lib/errors"
	"github.com/sid-technologies/pilum/lib/recipe"
	serviceinfo "github.com/sid-technologies/pilum/lib/service_info"
	"github.com/sid-technologies/pilum/lib/shellutil"
)

// Builtin lists the variables every command can use, whatever the service's
// config holds. They take precedence over pilum.yaml keys of the same name.
var Builtin = []string{
	"name", "service.name", "service.path", "provider", "region", "project",
	"tag", "build.version", "image", "registry",
}

// Values resolves variables for one service.
type Values struct {
	builtin  map[string]string
	config   map[string]any
	defaults map[string]string
}

// New collects the values for svc under rec. image is the full image
// reference with its tag, and tag the resolved tag.
func New(svc serviceinfo.ServiceInfo, rec *recipe.Recipe, image, tag string) *Values {
	defaults := map[string]string{}
	if rec != nil {
		for _, fields := range [][]recipe.Field{rec.RequiredFields, rec.OptionalFields} {
			for _, f := range fields {
				if f.Default != "" {
					defaults[f.Name] = f.Default
				}
			}
		}
	}

	return &Values{
		builtin: map[string]string{
			"name":          svc.Name,
			"service.name":  svc.Name,
			"service.path":  svc.Path,
			"provider":      svc.Provider,
			"region":        svc.Region,
			"project":       svc.Project,
			"tag":           tag,
			"build.version": tag,
			"image":         image,
			"registry":      svc.RegistryName,
		},
		config:   svc.Config,
		defaults: defaults,
	}
}

// Lookup returns a variable's value. A pilum.yaml key that holds a map or a
// list is an error: a command can only use a single value.
func (v *Values) Lookup(name string) (string, error) {
	if value, ok := v.builtin[name]; ok {
		return value, nil
	}

	raw, found := configutil.Nested(v.config, strings.Split(name, ".")...)
	if found && raw != nil {
		value, ok := configutil.ScalarString(raw)
		if !ok {
			return "", errors.New("${%s} is a list or a map in pilum.yaml; a command can only use a single value", name)
		}
		return value, nil
	}

	if value, ok := v.defaults[name]; ok {
		return value, nil
	}

	if strings.Contains(name, ".") {
		return "", errors.New("unknown variable ${%s}: pilum.yaml has no %q and the recipe gives it no default",
			name, name)
	}
	// Could be a shell variable, such as ${HOME}.
	return "", errors.New("unknown variable ${%s}: not built in (%s), not in pilum.yaml, and no recipe default; "+
		"for a shell variable write $${%s}",
		name, strings.Join(Builtin, ", "), name)
}

// Expand replaces the variables in s. With quote, each value is shell-quoted,
// for commands run through sh -c.
func (v *Values) Expand(s string, quote bool) (string, error) {
	var b strings.Builder
	rest := s
	for {
		i := strings.Index(rest, "${")
		if i < 0 {
			b.WriteString(rest)
			return b.String(), nil
		}

		// $${ is an escaped ${: keep one $ and the text after it as written.
		if i > 0 && rest[i-1] == '$' {
			b.WriteString(rest[:i-1])
			end := strings.Index(rest[i:], "}")
			if end < 0 {
				b.WriteString(rest[i:])
				return b.String(), nil
			}
			b.WriteString(rest[i : i+end+1])
			rest = rest[i+end+1:]
			continue
		}

		end := strings.Index(rest[i:], "}")
		if end < 0 {
			return "", errors.New("unclosed ${ in %q", s)
		}
		name := rest[i+2 : i+end]
		value, err := v.Lookup(name)
		if err != nil {
			return "", err
		}
		if quote {
			value = shellutil.Quote(value)
		}

		b.WriteString(rest[:i])
		b.WriteString(value)
		rest = rest[i+end+1:]
	}
}

// Substitute fills in a step command. A string command runs through sh -c,
// so its values are shell-quoted; a list command runs without a shell, so
// each value goes in as one argument, unquoted.
func (v *Values) Substitute(cmd any) (any, error) {
	switch c := cmd.(type) {
	case string:
		return v.Expand(c, true)
	case []string:
		result := make([]string, len(c))
		for i, s := range c {
			expanded, err := v.Expand(s, false)
			if err != nil {
				return nil, err
			}
			result[i] = expanded
		}
		return result, nil
	case []any:
		result := make([]any, len(c))
		for i, item := range c {
			s, ok := item.(string)
			if !ok {
				result[i] = item
				continue
			}
			expanded, err := v.Expand(s, false)
			if err != nil {
				return nil, err
			}
			result[i] = expanded
		}
		return result, nil
	default:
		return cmd, nil
	}
}

// Check substitutes every step command of rec that include accepts, and
// returns the first failure, naming its step. A nil include checks them all.
func Check(rec *recipe.Recipe, v *Values, include func(*recipe.Step) bool) error {
	for i := range rec.Steps {
		step := &rec.Steps[i]
		if step.Command == nil || (include != nil && !include(step)) {
			continue
		}
		_, err := v.Substitute(step.Command)
		if err != nil {
			return errors.Wrap(err, "recipe '%s', step '%s'", rec.Name, step.Name)
		}
	}
	return nil
}
