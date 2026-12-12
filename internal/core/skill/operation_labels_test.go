package skill

import (
	"testing"

	corebattle "github.com/witchcraze/party2re/internal/core/battle"
)

// Labels pair one-to-one with source keys, so a reviewed replacement never
// merges two legacy commands or splits one in the menu.
func TestOperationLabelsCoverSourceKeysOneToOne(t *testing.T) {
	if len(operationNames.Labels) != len(operationNames.Names) {
		t.Fatalf("%d labels for %d source keys", len(operationNames.Labels), len(operationNames.Names))
	}
	byKey, byLabel := map[string]string{}, map[string]string{}
	for id, key := range operationNames.Names {
		label := operationNames.Labels[id]
		if label == "" {
			t.Errorf("%s has no label", id)
			continue
		}
		if prev, ok := byKey[key]; ok && prev != label {
			t.Errorf("source key of %s labeled %q and %q", id, prev, label)
		}
		if prev, ok := byLabel[label]; ok && prev != key {
			t.Errorf("label %q shared by different source keys (%s)", label, id)
		}
		byKey[key], byLabel[label] = label, key
	}
}

func TestBindingLabel(t *testing.T) {
	for _, tc := range []struct {
		binding corebattle.CallbackBinding
		burn    bool
		want    string
	}{
		{corebattle.CallbackBinding{CallbackEntry: corebattle.CallbackEntry{ID: "job-1-entry-1"}}, false, "かぶとわり"},
		{corebattle.CallbackBinding{CallbackEntry: corebattle.CallbackEntry{ID: "job-6-entry-3"}}, false, "閃熱"},
		{corebattle.CallbackBinding{CallbackEntry: corebattle.CallbackEntry{ID: "job-36-copy"}}, false, "姿写し"},
		{corebattle.CallbackBinding{CallbackEntry: corebattle.CallbackEntry{ID: "job-84-entry-2"}}, true, "ブレイズストライク"},
		{corebattle.CallbackBinding{Invocation: corebattle.CallbackInvocation{GeneratedChildID: "job-6-entry-3"}}, false, "カラクリウェポン_閃熱"},
		{corebattle.CallbackBinding{CallbackEntry: corebattle.CallbackEntry{ID: "missing"}}, false, ""},
		{corebattle.CallbackBinding{CallbackEntry: corebattle.CallbackEntry{ID: "npc-custom", Name: "はちのじのまい"}}, false, "はちのじのまい"},
		{corebattle.CallbackBinding{CallbackEntry: corebattle.CallbackEntry{ID: "npc-dejon"}}, false, "空間追放"},
	} {
		if got := BindingLabel(tc.binding, tc.burn); got != tc.want {
			t.Errorf("BindingLabel(%+v, %t) = %q, want %q", tc.binding, tc.burn, got, tc.want)
		}
	}
}
