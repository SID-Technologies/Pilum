package recipe

import (
	"io/fs"
	"os"
	"path/filepath"
	"sort"

	"github.com/sid-technologies/pilum/lib/errors"
	"github.com/sid-technologies/pilum/lib/output"
	"github.com/sid-technologies/pilum/recipes"

	"gopkg.in/yaml.v3"
)

// BuiltinSource is the Source of a recipe embedded in the Pilum binary.
const BuiltinSource = "built-in"

// Info contains the essential recipe information.
type Info struct {
	Provider string
	Service  string
	Recipe   Recipe
	// Source is BuiltinSource, or the path of the file the recipe came from.
	Source string
}

// IsBuiltin reports whether the recipe is embedded in the Pilum binary.
func (ri Info) IsBuiltin() bool {
	return ri.Source == BuiltinSource
}

// RecipeKey returns the composite lookup key for this recipe.
// Matches the format used by ServiceInfo.RecipeKey().
// If Service is non-empty: "provider-service" (e.g., "gcp-cloud-run")
// If Service is empty: "provider" (e.g., "homebrew")
func (ri Info) RecipeKey() string {
	if ri.Service != "" {
		return ri.Provider + "-" + ri.Service
	}
	return ri.Provider
}

// LoadRecipesFromDirectory loads all recipe YAML files from the specified directory
// Returns a slice of Info structs, ordered by the files' names.
func LoadRecipesFromDirectory(dirPath string) ([]Info, error) {
	// Get all files from the directory
	files, err := os.ReadDir(dirPath)
	if err != nil {
		return nil, errors.Wrap(err, "failed to read directory %s", dirPath)
	}

	// Filter for YAML files and sort by name
	var yamlFiles []string
	for _, file := range files {
		if !file.IsDir() && (filepath.Ext(file.Name()) == ".yaml" || filepath.Ext(file.Name()) == ".yml") {
			yamlFiles = append(yamlFiles, file.Name())
		}
	}

	// Sort files by name to ensure consistent order
	sort.Strings(yamlFiles)

	// Load recipes from each file
	recipeInfos := make([]Info, 0, len(yamlFiles))
	for _, fileName := range yamlFiles {
		filePath := filepath.Join(dirPath, fileName)

		// Load YAML file
		data, err := os.ReadFile(filePath)
		if err != nil {
			return nil, errors.Wrap(err, "failed to read file %s", filePath)
		}

		// To ensure order is preserved, first unmarshal into a map
		// YAML doesn't guarantee order but we'll enforce it in our transformation
		var rawData map[string]any
		if err := yaml.Unmarshal(data, &rawData); err != nil {
			return nil, errors.Wrap(err, "failed to parse YAML from %s", filePath)
		}

		// Now marshal back to YAML with consistent ordering
		orderedYAML, err := yaml.Marshal(rawData)
		if err != nil {
			return nil, errors.Wrap(err, "failed to reorder YAML from %s", filePath)
		}

		// Finally unmarshal to Recipe struct
		var recipe Recipe
		if err := yaml.Unmarshal(orderedYAML, &recipe); err != nil {
			return nil, errors.Wrap(err, "failed to parse ordered YAML from %s", filePath)
		}

		// Create Info with provider and service info
		recipeInfo := Info{
			Provider: recipe.Provider,
			Service:  recipe.Service,
			Recipe:   recipe,
			Source:   filePath,
		}

		output.Debugf("Loaded recipe: %s from file: %s", recipe.Name, filePath)
		for _, step := range recipe.Steps {
			output.Debugf("  Step: %s", step.Name)
		}

		recipeInfos = append(recipeInfos, recipeInfo)
	}

	return recipeInfos, nil
}

// LoadEmbeddedRecipes loads the recipes embedded in the Pilum binary.
func LoadEmbeddedRecipes() ([]Info, error) {
	return loadRecipesFromFS(recipes.FS, ".")
}

// loadRecipesFromFS loads recipes from any fs.FS implementation.
func loadRecipesFromFS(fsys fs.FS, root string) ([]Info, error) {
	entries, err := fs.ReadDir(fsys, root)
	if err != nil {
		return nil, errors.Wrap(err, "failed to read embedded recipes")
	}

	// Filter for YAML files and sort by name
	var yamlFiles []string
	for _, entry := range entries {
		if !entry.IsDir() && (filepath.Ext(entry.Name()) == ".yaml" || filepath.Ext(entry.Name()) == ".yml") {
			yamlFiles = append(yamlFiles, entry.Name())
		}
	}

	sort.Strings(yamlFiles)

	// Load recipes from each file
	recipeInfos := make([]Info, 0, len(yamlFiles))
	for _, fileName := range yamlFiles {
		filePath := fileName
		if root != "." {
			filePath = root + "/" + fileName
		}

		data, err := fs.ReadFile(fsys, filePath)
		if err != nil {
			return nil, errors.Wrap(err, "failed to read embedded file %s", filePath)
		}

		var rawData map[string]any
		if err := yaml.Unmarshal(data, &rawData); err != nil {
			return nil, errors.Wrap(err, "failed to parse YAML from %s", filePath)
		}

		orderedYAML, err := yaml.Marshal(rawData)
		if err != nil {
			return nil, errors.Wrap(err, "failed to reorder YAML from %s", filePath)
		}

		var recipe Recipe
		if err := yaml.Unmarshal(orderedYAML, &recipe); err != nil {
			return nil, errors.Wrap(err, "failed to parse ordered YAML from %s", filePath)
		}

		recipeInfo := Info{
			Provider: recipe.Provider,
			Service:  recipe.Service,
			Recipe:   recipe,
			Source:   BuiltinSource,
		}

		output.Debugf("Loaded embedded recipe: %s", recipe.Name)
		for _, step := range recipe.Steps {
			output.Debugf("  Step: %s", step.Name)
		}

		recipeInfos = append(recipeInfos, recipeInfo)
	}

	return recipeInfos, nil
}

// Load returns the built-in recipes together with the recipes in each of
// dirs, a project's own recipe folders. A project recipe with the same key as
// a built-in one ("gcp-cloud-run") replaces it, with a warning. Two project
// recipes with the same key are an error: neither is obviously the one meant.
func Load(dirs []string) ([]Info, error) {
	builtins, err := LoadEmbeddedRecipes()
	if err != nil {
		return nil, err
	}

	project := map[string]Info{}
	var order []string
	for _, dir := range dirs {
		infos, err := LoadRecipesFromDirectory(dir)
		if err != nil {
			return nil, err
		}
		for _, info := range infos {
			key := info.RecipeKey()
			if prev, dup := project[key]; dup {
				return nil, errors.New("recipe %q is defined twice: in %s and in %s", key, prev.Source, info.Source)
			}
			project[key] = info
			order = append(order, key)
		}
	}

	merged := make([]Info, 0, len(builtins)+len(order))
	for _, info := range builtins {
		override, ok := project[info.RecipeKey()]
		if !ok {
			merged = append(merged, info)
			continue
		}
		output.Warning("%s replaces the built-in recipe %q", override.Source, info.RecipeKey())
		merged = append(merged, override)
		delete(project, info.RecipeKey())
	}
	for _, key := range order {
		if info, ok := project[key]; ok {
			merged = append(merged, info)
		}
	}
	return merged, nil
}
