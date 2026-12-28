package nodes

import (
	"errors"
	"fmt"
	"net/url"
)

// CallError says that a service could not be reached, and names it by its
// host alone: the error of a call holds the whole address, and a run's
// history is no place for what an address may carry.
func CallError(err error) error {
	var ue *url.Error
	if !errors.As(err, &ue) {
		return err
	}
	if u, perr := url.Parse(ue.URL); perr == nil && u.Host != "" {
		return fmt.Errorf("could not reach %s: %w", u.Host, ue.Err)
	}
	return ue.Err
}
