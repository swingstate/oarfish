package brokerclient

import "testing"

func TestAppListAnswers(t *testing.T) {
	for _, c := range AppListCodes {
		raw := `{"v":1,"code":"` + string(c) + `"}`
		if c == CodeRateLimited {
			raw = `{"v":1,"code":"rate_limited","retry_after_s":20}`
		}
		if got, _ := decodeShortAnswer([]byte(raw), appListCodeSet); got != c {
			t.Errorf("%s: %s", c, got)
		}
	}
	if got, _ := decodeShortAnswer([]byte(`{"v":1,"code":"share_failed"}`), appListCodeSet); got != CodeInternal {
		t.Error("a foreign code:", got)
	}
}
