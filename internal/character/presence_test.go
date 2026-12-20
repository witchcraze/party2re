package character

import (
	"testing"
	"time"
)

func TestPresenceStateOnlineBoundary(t *testing.T) {
	now := time.Unix(1_700_000_000, 0)
	if (PresenceState{}).Online(now) || (PresenceState{}).ShareCardOnline(now) {
		t.Fatal("zero SampledAt must be offline for both checks")
	}
	for _, tc := range []struct {
		name            string
		elapsed         time.Duration
		wantOnline      bool
		wantShareOnline bool
	}{
		{"before sampled", -time.Second, true, true},
		{"exact sampled", 0, true, true},
		{"899s", 899 * time.Second, true, true},
		{"exact 900s boundary", PresenceWindowSeconds * time.Second, true, false},
		{"900s + 1ns", PresenceWindowSeconds*time.Second + time.Nanosecond, false, false},
		{"901s", 901 * time.Second, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			state := PresenceState{SampledAt: now.Add(-tc.elapsed)}
			if got := state.Online(now); got != tc.wantOnline {
				t.Errorf("Online(%s): got %v, want %v", tc.name, got, tc.wantOnline)
			}
			if got := state.ShareCardOnline(now); got != tc.wantShareOnline {
				t.Errorf("ShareCardOnline(%s): got %v, want %v", tc.name, got, tc.wantShareOnline)
			}
		})
	}
}

// The public presence icon follows the stored avatar contract exactly.
func TestIsSafePresenceIcon(t *testing.T) {
	for icon, want := range map[string]bool{
		"":                                    true,
		"https://i.imgur.com/abc12.gif":       true,
		"https://i.imgur.com/abcd123456.gif":  true,
		"https://i.imgur.com/abcd.gif":        false,
		"https://i.imgur.com/abcd1234567.gif": false,
		"https://i.imgur.com/abc-12.gif":      false,
		"https://i.imgur.com/abc12.png":       false,
		"http://i.imgur.com/abc12.gif":        false,
		"https://example.com/a.png":           false,
		"data:image/png;base64,iVBORw0KGgo=":  false,
		"data:image/svg+xml;base64,PHN2Zz4=":  false,
		"javascript:alert(1)":                 false,
		" https://i.imgur.com/abc12.gif":      false,
		"https://i.imgur.com/abc12.gif\n":     false,
	} {
		if got := IsSafePresenceIcon(icon); got != want {
			t.Errorf("%q: got %v, want %v", icon, got, want)
		}
	}
}
