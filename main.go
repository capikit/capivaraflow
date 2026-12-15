// Command capivaraflow is a single self-contained binary that serves the REST
// API, the web interface, the scheduler and the workflow workers.
package main

import (
	"os"

	"capivaraflow/internal/cli"
	"capivaraflow/internal/container"
)

func main() {
	// The same binary is PID 1 of every container the built-in engine runs.
	if len(os.Args) == 3 && os.Args[1] == container.InitArg {
		container.InitMain(os.Args[2])
	}
	if err := cli.Execute(); err != nil {
		os.Exit(1)
	}
}
