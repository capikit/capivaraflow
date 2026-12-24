package ctl

import (
	"time"

	"capivaraflow/internal/domain"
)

// httpsState sums up a domain's certificate for a table cell: "-" without a
// host, the state otherwise, with the expiry date or the error.
func httpsState(st *domain.CertStatus) string {
	if st == nil {
		return "-"
	}
	switch {
	case st.Error != "":
		return st.State + ": " + st.Error
	case st.NotAfter != nil:
		return st.State + " (expires " + st.NotAfter.Local().Format(time.DateOnly) + ")"
	}
	return st.State
}
