// Command llmflow is a single self-contained binary that serves the REST
// API, the web interface, the scheduler and the workflow workers.
package main

import (
	"os"

	"llmflow/internal/cli"
)

func main() {
	if err := cli.Execute(); err != nil {
		os.Exit(1)
	}
}
