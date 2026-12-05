package output

import "github.com/sid-technologies/pilum/lib/types"

func PrintAddHelp(config types.Config) {
	// Header
	Printf("\n* Add %s template to your project\n", config.Name)
	Print("\nUsage:\n")
	Printf("	pilum add %s [flags]\n", config.Name)
}

func PrintNextSteps(config types.Config) {
	Printf("\n* Added %s configuration!\n", config.Name)

	Print("\n Files Added:")
	for _, file := range config.Files {
		Printf("\n    - %s", file.OutputPath)
	}

	Print("\nSee README.md in each service for next steps.\n")
}
