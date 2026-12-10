package main

import (
	"os"

	"tasktracker/internal/cmd"
)

// version is the release tag, stamped by the build: -X main.version=<tag>.
var version = "dev"

func main() {
	if err := cmd.Execute(version); err != nil {
		os.Exit(1)
	}
}
