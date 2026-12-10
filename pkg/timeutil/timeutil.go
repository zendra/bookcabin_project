// Package timeutil parses and formats dates, times and durations.
package timeutil

import (
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Layouts with a UTC offset, tried in order.
var offsetLayouts = []string{
	time.RFC3339,               // 2025-12-15T06:00:00+07:00  (Garuda, AirAsia)
	"2006-01-02T15:04:05Z0700", // 2025-12-15T07:15:00+0700   (Batik: offset without colon)
}

// localLayout is a date-time without an offset (Lion Air).
const localLayout = "2006-01-02T15:04:05"

// ParseDateTime parses a date-time with an offset, e.g. "2025-12-15T06:00:00+07:00".
func ParseDateTime(s string) (time.Time, error) {
	s = strings.TrimSpace(s)
	for _, layout := range offsetLayouts {
		if t, err := time.Parse(layout, s); err == nil {
			return t, nil
		}
	}
	return time.Time{}, fmt.Errorf("invalid date-time %q: want an ISO 8601 time with a UTC offset", s)
}

// ParseLocalDateTime parses a date-time without an offset, in loc.
func ParseLocalDateTime(s string, loc *time.Location) (time.Time, error) {
	if loc == nil {
		return time.Time{}, fmt.Errorf("invalid local date-time %q: no time zone", s)
	}
	t, err := time.ParseInLocation(localLayout, strings.TrimSpace(s), loc)
	if err != nil {
		return time.Time{}, fmt.Errorf("invalid local date-time %q: want YYYY-MM-DDTHH:MM:SS", s)
	}
	return t, nil
}

var humanDuration = regexp.MustCompile(`^(?i)\s*(?:(\d+)\s*h)?\s*(?:(\d+)\s*m)?\s*$`)

// ParseHumanDuration parses durations like "1h 45m", "3h", "55m" or "2h5m".
func ParseHumanDuration(s string) (time.Duration, error) {
	m := humanDuration.FindStringSubmatch(s)
	if m == nil || (m[1] == "" && m[2] == "") {
		return 0, fmt.Errorf("invalid duration %q: want e.g. \"1h 45m\" or \"55m\"", s)
	}
	h, _ := strconv.Atoi(orZero(m[1]))
	min, _ := strconv.Atoi(orZero(m[2]))
	return time.Duration(h)*time.Hour + time.Duration(min)*time.Minute, nil
}

func orZero(s string) string {
	if s == "" {
		return "0"
	}
	return s
}

// FromHours converts hours to a duration, rounded to the minute (1.67 → 1h 40m).
func FromHours(h float64) time.Duration {
	return time.Duration(math.Round(h*60)) * time.Minute
}

// FormatDuration formats a duration as "Xh Ym", e.g. "4h 20m".
func FormatDuration(d time.Duration) string {
	sign := ""
	if d < 0 {
		sign, d = "-", -d
	}
	total := int64(d.Round(time.Minute) / time.Minute)
	return fmt.Sprintf("%s%dh %dm", sign, total/60, total%60)
}

var clockFormat = regexp.MustCompile(`^\d{2}:\d{2}$`)

// ParseClock parses "HH:MM" into minutes since midnight.
func ParseClock(s string) (int, error) {
	s = strings.TrimSpace(s)
	t, err := time.Parse("15:04", s)
	if err != nil || !clockFormat.MatchString(s) { // require two digits, e.g. "06:00"
		return 0, fmt.Errorf("invalid time of day %q: want HH:MM (00:00–23:59)", s)
	}
	return t.Hour()*60 + t.Minute(), nil
}
