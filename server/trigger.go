package main

import (
	"time"
	_ "time/tzdata" // The production image need not have a system zone database.
)

// Guest offsets are elapsed minutes. Calendar rules use property wall time,
// with Monday = 1 through Sunday = 7, or a day of the month from 1 to 31.
type jobTrigger struct {
	Trigger string `json:"trigger"`
	Offset  int    `json:"offsetMinutes,omitempty"`
	Day     int    `json:"day,omitempty"`
	Time    string `json:"time,omitempty"`
}

func (t jobTrigger) valid() bool {
	switch t.Trigger {
	case "checkin", "checkout":
		return t.Offset >= -525600 && t.Offset <= 525600 && t.Time == "" && t.Day == 0
	case "daily", "weekly", "monthly":
		clock, err := time.Parse("15:04", t.Time)
		return err == nil && clock.Format("15:04") == t.Time && t.Offset == 0 &&
			(t.Trigger == "daily" && t.Day == 0 ||
				t.Trigger == "weekly" && t.Day >= 1 && t.Day <= 7 ||
				t.Trigger == "monthly" && t.Day >= 1 && t.Day <= 31)
	}
	return false
}

func (t jobTrigger) guestTime(checkin, checkout time.Time) time.Time {
	base := checkin
	if t.Trigger == "checkout" {
		base = checkout
	}
	return base.Add(time.Duration(t.Offset) * time.Minute)
}

// Find the first calendar occurrence strictly after the cursor. Iterate civil
// dates at noon so 23/25-hour days do not shift the schedule. Skip a nonexistent
// clock time in spring and use just one instant on the repeated autumn hour.
func (t jobTrigger) next(after time.Time, zone *time.Location) time.Time {
	clock, _ := time.Parse("15:04", t.Time)
	y, m, d := after.In(zone).Date()
	date := time.Date(y, m, d, 12, 0, 0, 0, zone)
	for {
		y, m, d = date.Date()
		last := time.Date(y, m+1, 0, 12, 0, 0, 0, zone).Day()
		if t.Trigger == "daily" || t.Trigger == "weekly" && (int(date.Weekday())+6)%7+1 == t.Day ||
			t.Trigger == "monthly" && d == min(t.Day, last) {
			at := time.Date(y, m, d, clock.Hour(), clock.Minute(), 0, 0, zone)
			if at.After(after) && at.Format("15:04") == t.Time {
				return at
			}
		}
		date = date.AddDate(0, 0, 1)
	}
}
