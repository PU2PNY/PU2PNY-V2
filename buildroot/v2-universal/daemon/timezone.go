package main

import (
	"os"
	"strings"
	"time"
	_ "time/tzdata" // the image has no time zone files
)

// The hotspot runs in UTC. The zone chosen in the panel (or taken from the browser the
// first time the panel is opened) is used for the spoken time.

var timezoneFile = "/etc/timezone"

func timezoneSet() bool {
	_, ok := localNow()
	return ok
}

// localNow is the time where the operator is; ok is false while no zone was chosen.
func localNow() (time.Time, bool) {
	tz := strings.TrimSpace(readFile(timezoneFile))
	if tz == "" {
		return time.Now().UTC(), false
	}
	loc, err := time.LoadLocation(tz)
	if err != nil {
		return time.Now().UTC(), false
	}
	return time.Now().In(loc), true
}

func saveTimezone(tz string) bool {
	if tz = strings.TrimSpace(tz); tz == "" || tz == "Local" {
		return false
	}
	if _, err := time.LoadLocation(tz); err != nil {
		return false
	}
	return os.WriteFile(timezoneFile, []byte(tz+"\n"), 0o644) == nil
}
