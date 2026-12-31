package core

import (
	"fmt"
	"time"
	// Containers often lack the time zone database.
	_ "time/tzdata"
)

// DailyHours is a range of hours that repeats each day, such as 9:00 to 17:00.
type DailyHours struct {
	// From and To are minutes after midnight. To may be 24 hours.
	From int
	To   int
	// TimeZone is an IANA name. The hours follow its clock, also when that changes
	// between winter and summer.
	TimeZone string
}

// ParseDailyHours reads times such as 09:00. The end has to be after the start on the
// same day.
func ParseDailyHours(from, to, zone string) (DailyHours, error) {
	hours := DailyHours{TimeZone: zone}
	var err error
	if hours.From, err = parseMinutes(from); err != nil {
		return DailyHours{}, err
	}
	if hours.To, err = parseMinutes(to); err != nil {
		return DailyHours{}, err
	}
	if hours.From >= hours.To {
		return DailyHours{}, invalid("the daily hours must end after they start")
	}
	// "" and "Local" would mean the zone of whichever server answers.
	if zone == "" || zone == "Local" {
		return DailyHours{}, invalid("the time zone is missing")
	}
	if _, err := time.LoadLocation(zone); err != nil {
		return DailyHours{}, invalid("the time zone is not known")
	}
	return hours, nil
}

func parseMinutes(text string) (int, error) {
	if text == "24:00" {
		return 24 * 60, nil
	}
	at, err := time.Parse("15:04", text)
	if err != nil || len(text) != 5 {
		return 0, invalid("a time of day must look like 09:00")
	}
	return at.Hour()*60 + at.Minute(), nil
}

// FromText returns the start as 09:00.
func (h DailyHours) FromText() string { return minutesText(h.From) }

// ToText returns the end as 17:00.
func (h DailyHours) ToText() string { return minutesText(h.To) }

func minutesText(minutes int) string { return fmt.Sprintf("%02d:%02d", minutes/60, minutes%60) }

// on returns the hours of the day that contains now in the zone, or of a later day.
func (h DailyHours) on(now time.Time, later int) (opens, closes time.Time, err error) {
	zone, err := time.LoadLocation(h.TimeZone)
	if err != nil {
		return time.Time{}, time.Time{}, err
	}
	year, month, day := now.In(zone).Date()
	at := func(minutes int) time.Time { return time.Date(year, month, day+later, 0, minutes, 0, 0, zone) }
	return at(h.From), at(h.To), nil
}
