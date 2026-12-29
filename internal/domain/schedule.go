package domain

import (
	"fmt"
	"strings"

	"github.com/robfig/cron/v3"
)

// ParseSchedule reads when something runs, as people write it: a cron line
// (minute hour day month weekday), a time zone before it (CRON_TZ=Area/City)
// or a word (@daily, @every 1h). Whatever is typed gives a schedule or an
// error: every schedule of the server is read here.
func ParseSchedule(line string) (cron.Schedule, error) {
	line = strings.TrimSpace(line)
	// The parser ends the time zone at the first space, and takes for
	// granted that there is one.
	if (strings.HasPrefix(line, "TZ=") || strings.HasPrefix(line, "CRON_TZ=")) && !strings.Contains(line, " ") {
		return nil, fmt.Errorf("%q says only the time zone: write the times after it, like CRON_TZ=UTC 0 3 * * *", line)
	}
	return cron.ParseStandard(line)
}
