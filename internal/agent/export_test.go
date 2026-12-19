package agent

// SetMaxSteps lowers the step limit of one message, for tests.
func SetMaxSteps(a *Agent, n int) { a.maxIts = n }
