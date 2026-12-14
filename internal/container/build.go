package container

import (
	"llmflow/internal/build"
	"llmflow/internal/oci"
)

// BuildRequest is an image build on the built-in engine.
type BuildRequest struct {
	Plan    build.Plan
	Context string            // directory COPY and ADD read from ("" for none)
	Tag     string            // name of the image
	Args    map[string]string // build arguments (ARG)
	NoCache bool
	// Network of RUN steps: by default a private network of their own, with
	// internet but no access to the server's own ports.
	Network string
	// Auth gives the login for a base image's registry.
	Auth func(image string) Auth
	Log  func(line string)
}

// BuildResult is a finished build.
type BuildResult struct {
	Image  oci.Image
	Steps  int
	Cached int
}
