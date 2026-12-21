package main

import (
	"testing"
	"time"
)

func TestJobTriggers(t *testing.T) {
	zone, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		trigger     jobTrigger
		start, want string
	}{
		{jobTrigger{Trigger: "monthly", Day: 31, Time: "09:30"}, "2028-01-31T09:30:00-05:00", "2028-02-29T09:30:00-05:00"},
		{jobTrigger{Trigger: "monthly", Day: 31, Time: "09:30"}, "2028-02-29T09:30:00-05:00", "2028-03-31T09:30:00-04:00"},
		{jobTrigger{Trigger: "weekly", Day: 1, Time: "09:30"}, "2026-03-02T09:30:00-05:00", "2026-03-09T09:30:00-04:00"},
		{jobTrigger{Trigger: "daily", Time: "02:30"}, "2026-03-07T02:30:00-05:00", "2026-03-09T02:30:00-04:00"},
		{jobTrigger{Trigger: "daily", Time: "01:30"}, "2026-11-01T01:30:00-04:00", "2026-11-02T01:30:00-05:00"},
	} {
		start, err := time.Parse(time.RFC3339, tc.start)
		if err != nil || !tc.trigger.valid() {
			t.Fatal(tc)
		}
		if got := tc.trigger.next(start, zone).Format(time.RFC3339); got != tc.want {
			t.Errorf("%+v: got %s", tc, got)
		}
	}
	for _, bad := range []jobTrigger{{Trigger: "weekly", Time: "09:30"}, {Trigger: "monthly", Time: "23:00", Day: 32}, {Trigger: "daily", Time: "24:00"}, {Trigger: "checkout", Time: "09:00"}, {Trigger: "checkin", Offset: -525601}, {}} {
		if bad.valid() {
			t.Errorf("invalid trigger accepted: %+v", bad)
		}
	}
	for _, event := range []string{"checkin", "checkout"} {
		start := time.Now()
		end := start.Add(72 * time.Hour)
		base := start
		if event == "checkout" {
			base = end
		}
		for _, offset := range []int{-90, 0, 45} {
			trigger := jobTrigger{Trigger: event, Offset: offset}
			if !trigger.valid() || !trigger.guestTime(start, end).Equal(base.Add(time.Duration(offset)*time.Minute)) {
				t.Error(trigger)
			}
		}
	}
}
