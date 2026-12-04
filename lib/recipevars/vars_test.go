package recipevars

import (
	"testing"

	"github.com/sid-technologies/pilum/lib/recipe"
	serviceinfo "github.com/sid-technologies/pilum/lib/service_info"

	"github.com/stretchr/testify/require"
)

func testValues() *Values {
	svc := serviceinfo.ServiceInfo{
		Name:         "web",
		Path:         "services/web",
		Provider:     "fly",
		Region:       "iad",
		Project:      "acme",
		RegistryName: "registry.fly.io/acme",
		Config: map[string]any{
			"name":     "web",
			"provider": "fly",
			"fly": map[string]any{
				"app":    "acme-web",
				"memory": 512,
				"ha":     false,
				"tags":   []any{"a", "b"},
			},
			"region": "ignored-builtin-wins",
		},
	}
	rec := &recipe.Recipe{
		Name: "fly",
		OptionalFields: []recipe.Field{
			{Name: "fly.strategy", Default: "rolling"},
			{Name: "fly.app", Default: "never-used"},
		},
	}
	return New(svc, rec, "registry.fly.io/acme/web:v1", "v1")
}

func TestExpand(t *testing.T) {
	t.Parallel()

	v := testValues()
	tests := []struct {
		name  string
		in    string
		quote bool
		want  string
	}{
		{name: "builtins", in: "${name} ${service.path} ${tag} ${build.version}", want: "web services/web v1 v1"},
		{name: "image and registry", in: "${image} ${registry}", want: "registry.fly.io/acme/web:v1 registry.fly.io/acme"},
		{name: "builtin beats config", in: "${region}", want: "iad"},
		{name: "config string", in: "--app ${fly.app}", want: "--app acme-web"},
		{name: "config number", in: "${fly.memory}", want: "512"},
		{name: "config bool", in: "${fly.ha}", want: "false"},
		{name: "config beats recipe default", in: "${fly.app}", want: "acme-web"},
		{name: "recipe default when unset", in: "${fly.strategy}", want: "rolling"},
		{name: "escape", in: "echo $${HOME} ${name}", want: "echo ${HOME} web"},
		{name: "escape without close", in: "a $${HOME", want: "a ${HOME"},
		{name: "plain shell var untouched", in: "echo $HOME", want: "echo $HOME"},
		{name: "quoted", in: "deploy ${fly.app}", quote: true, want: "deploy 'acme-web'"},
		{name: "escape is not quoted", in: "echo $${HOME}", quote: true, want: "echo ${HOME}"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got, err := v.Expand(tt.in, tt.quote)
			require.NoError(t, err)
			require.Equal(t, tt.want, got)
		})
	}
}

func TestExpandErrors(t *testing.T) {
	t.Parallel()

	v := testValues()
	tests := []struct {
		name string
		in   string
		want string
	}{
		{name: "unknown", in: "${fly.ap}", want: "unknown variable ${fly.ap}"},
		{name: "shell variable", in: "${HOME}", want: "write $${HOME}"},
		{name: "list", in: "${fly.tags}", want: "${fly.tags} is a list or a map"},
		{name: "map", in: "${fly}", want: "${fly} is a list or a map"},
		{name: "unclosed", in: "echo ${name", want: "unclosed ${"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			_, err := v.Expand(tt.in, false)
			require.ErrorContains(t, err, tt.want)
		})
	}
}

func TestSubstitute(t *testing.T) {
	t.Parallel()

	v := testValues()

	got, err := v.Substitute("flyctl deploy --app ${fly.app}")
	require.NoError(t, err)
	require.Equal(t, "flyctl deploy --app 'acme-web'", got)

	got, err = v.Substitute([]string{"flyctl", "deploy", "--image", "${image}"})
	require.NoError(t, err)
	require.Equal(t, []string{"flyctl", "deploy", "--image", "registry.fly.io/acme/web:v1"}, got)

	got, err = v.Substitute([]any{"sleep", 30, "${fly.app}"})
	require.NoError(t, err)
	require.Equal(t, []any{"sleep", 30, "acme-web"}, got)

	got, err = v.Substitute(42)
	require.NoError(t, err)
	require.Equal(t, 42, got)

	_, err = v.Substitute([]string{"echo", "${nope}"})
	require.ErrorContains(t, err, "unknown variable ${nope}")
}

func TestCheck(t *testing.T) {
	t.Parallel()

	v := testValues()
	rec := &recipe.Recipe{
		Name: "fly",
		Steps: []recipe.Step{
			{Name: "build docker image"},
			{Name: "deploy", Command: "flyctl deploy --app ${fly.app}"},
			{Name: "notify", Command: []any{"curl", "${slack.url}"}, Tags: []string{"notify"}},
		},
	}

	err := Check(rec, v, nil)
	require.ErrorContains(t, err, "step 'notify'")
	require.ErrorContains(t, err, "unknown variable ${slack.url}")

	skipNotify := func(s *recipe.Step) bool { return s.Name != "notify" }
	require.NoError(t, Check(rec, v, skipNotify))
}

func TestNoRecipe(t *testing.T) {
	t.Parallel()

	v := New(serviceinfo.ServiceInfo{Name: "x"}, nil, "x:latest", "latest")
	got, err := v.Expand("${name} ${image}", false)
	require.NoError(t, err)
	require.Equal(t, "x x:latest", got)
}
