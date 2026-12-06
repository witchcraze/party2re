package runhost

import (
	"slices"
	"testing"

	"github.com/witchcraze/party2re/internal/placelog"
)

// A private row reaches only its sender and recipient; rows come newest first
// (system.cgi:618–633).
func TestVisibleLogFiltersPrivateRows(t *testing.T) {
	public := LogRow{Entry: placelog.Entry{SpeakerKind: placelog.SpeakerCharacter, SpeakerCharacterID: "a", Name: "public"}}
	private := LogRow{Entry: placelog.Entry{SpeakerKind: placelog.SpeakerCharacter, SpeakerCharacterID: "a", Name: "private", RecipientCharacterID: "b"}}
	r := State{Log: []LogRow{public, private}}
	for viewer, want := range map[string][]string{"a": {"private", "public"}, "b": {"private", "public"}, "c": {"public"}, "": {"public"}} {
		got := r.visibleLog(viewer)
		names := make([]string, len(got))
		for i, row := range got {
			names[i] = row.Name
		}
		if !slices.Equal(names, want) {
			t.Fatalf("viewer %q sees %v, want %v", viewer, names, want)
		}
	}
}
