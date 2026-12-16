package user

import "testing"

func TestCSPPracticeConfigKey(t *testing.T) {
	if !IsInWhitelist("csp_practice_config") {
		t.Fatal("CSP practice settings should have their own user KV key")
	}
	for _, key := range []string{"csp_practice_history", "csp_practice_proficiency"} {
		if IsInWhitelist(key) {
			t.Errorf("local-only key %q must not be enabled", key)
		}
	}
}
