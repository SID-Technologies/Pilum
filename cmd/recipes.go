package cmd

import (
	"cmp"
	"slices"

	"github.com/sid-technologies/pilum/lib/errors"
	"github.com/sid-technologies/pilum/lib/exitcodes"
	"github.com/sid-technologies/pilum/lib/output"
	"github.com/sid-technologies/pilum/lib/recipe"
	"github.com/sid-technologies/pilum/lib/suggest"

	"github.com/spf13/cobra"
)

func RecipesCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:     "recipes [name]",
		Aliases: []string{"providers"},
		Short:   "List available recipes or describe a specific one",
		Long: "List all available deployment recipes, or pass a recipe name to see its required fields, optional fields, and deployment steps. " +
			"Lists the project's own recipes too: the folders under recipes: in .pilum.yml, and any --recipe-path.",
		Args: cobra.MaximumNArgs(1),
		RunE: withJSON(func(cmd *cobra.Command, args []string) (any, error) {
			recipePaths, _ := cmd.Flags().GetStringSlice("recipe-path")
			recipes, err := loadRecipes(recipePaths)
			if err != nil {
				return nil, err
			}

			// Sort recipes by name for consistent output
			slices.SortFunc(recipes, func(a, b recipe.Info) int {
				return cmp.Compare(a.Recipe.Name, b.Recipe.Name)
			})

			// No args: list all recipes
			if len(args) == 0 {
				return listRecipes(recipes)
			}

			// With arg: describe a specific recipe
			return describeRecipe(recipes, args[0])
		}),
	}
	cmd.Flags().StringSlice("recipe-path", nil, "Also load recipes from this directory (repeatable); one with a built-in recipe's name replaces it")

	return cmd
}

// listedSource is a recipe's source for the list view: empty when built in,
// so only the project's own recipes are marked.
func listedSource(r recipe.Info) string {
	if r.IsBuiltin() {
		return ""
	}
	return r.Source
}

func listRecipes(recipes []recipe.Info) (any, error) {
	items := make([]output.RecipeListItem, len(recipes))
	for i, r := range recipes {
		items[i] = output.RecipeListItem{
			Key:         r.Recipe.Name,
			Description: r.Recipe.Description,
			Source:      listedSource(r),
		}
	}

	// Text output (suppressed in JSON mode)
	output.PrintRecipeList(items)

	// JSON output
	type jsonRecipe struct {
		Name        string `json:"name"`
		Description string `json:"description"`
		Provider    string `json:"provider"`
		Service     string `json:"service,omitempty"`
		Source      string `json:"source"`
	}
	result := make([]jsonRecipe, len(recipes))
	for i, r := range recipes {
		result[i] = jsonRecipe{
			Name:        r.Recipe.Name,
			Description: r.Recipe.Description,
			Provider:    r.Provider,
			Service:     r.Service,
			Source:      r.Source,
		}
	}
	return result, nil
}

func describeRecipe(recipes []recipe.Info, name string) (any, error) {
	// Find the recipe by name or key
	var found *recipe.Info
	var allNames []string
	for i, r := range recipes {
		allNames = append(allNames, r.Recipe.Name)
		if r.Recipe.Name == name || r.RecipeKey() == name {
			found = &recipes[i]
			break
		}
	}

	if found == nil {
		suggestion := suggest.FormatSuggestion(name, allNames)
		if suggestion != "" {
			return nil, exitcodes.WithCode(exitcodes.InvalidArgs,
				errors.New("unknown recipe '%s'. %s", name, suggestion))
		}
		return nil, exitcodes.WithCode(exitcodes.InvalidArgs,
			errors.New("unknown recipe '%s'. Run 'pilum recipes' to see available recipes", name))
	}

	r := found.Recipe

	// Build detail view
	detail := output.RecipeDetail{
		Name:        r.Name,
		Description: r.Description,
		Provider:    found.Provider,
		Service:     found.Service,
		Source:      found.Source,
	}

	for _, f := range r.RequiredFields {
		detail.RequiredFields = append(detail.RequiredFields, output.RecipeField{
			Name:        f.Name,
			Description: f.Description,
			Type:        f.Type,
			Default:     f.Default,
		})
	}

	for _, f := range r.OptionalFields {
		detail.OptionalFields = append(detail.OptionalFields, output.RecipeField{
			Name:        f.Name,
			Description: f.Description,
			Type:        f.Type,
			Default:     f.Default,
		})
	}

	for _, s := range r.Steps {
		detail.Steps = append(detail.Steps, output.RecipeStep{
			Name:    s.Name,
			Tags:    s.Tags,
			Timeout: s.Timeout,
		})
	}

	// Text output (suppressed in JSON mode)
	output.PrintRecipeDetail(detail)

	// JSON output
	return detail, nil
}

// nolint: gochecknoinits // Standard Cobra pattern for initializing commands
func init() {
	rootCmd.AddCommand(RecipesCmd())
}
