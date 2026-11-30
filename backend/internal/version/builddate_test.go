package version

import (
	"strconv"
	"testing"
	"time"
)

func TestBuildDate(t *testing.T) {
	defer func(old string) { BuildTime = old }(BuildTime)
	later := time.Date(2027, 3, 4, 5, 6, 7, 0, time.UTC)
	for in, want := range map[string]time.Time{
		"":                                  floorDate,
		"unknown":                           floorDate,
		"0":                                 floorDate,
		"-5":                                floorDate,
		strconv.FormatInt(later.Unix(), 10): later,
		strconv.FormatInt(floorDate.Unix()-1, 10): floorDate, // never below the floor
	} {
		BuildTime = in
		if got := BuildDate(); !got.Equal(want) {
			t.Errorf("BuildTime %q -> %v, want %v", in, got, want)
		}
	}
}
