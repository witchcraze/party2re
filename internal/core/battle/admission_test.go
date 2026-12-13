package battle

import (
	"errors"
	"testing"
)

func TestIncompleteNativePayloadsRejected(t *testing.T) {
	for _, sk := range []ActionSkill{
		{Kind: ActionKindStatus},
		{Kind: ActionKindStatus, Status: "unimplemented"},
		{Kind: ActionKindBuff, BuffStat: "mp"},
		{Kind: ActionKindAttack, TargetScope: "random"},
		{Kind: ActionKindAttack, MPCost: -1},
	} {
		if err := ValidateSkillAction(sk); !errors.Is(err, ErrUnsupportedEffect) {
			t.Errorf("incomplete skill accepted: %+v (%v)", sk, err)
		}
	}
	for _, gem := range []GemEffect{
		{Kind: "field"},
		{Kind: "field", Element: "unimplemented", Duration: 3},
		{Kind: "anti_field"},
		{Kind: ActionKindHeal, TargetScope: TargetScopeSelf},
		{Kind: ActionKindBuff, BuffStat: "mp"},
	} {
		if err := ValidateCustomSkillAction(ActionCustomSkill{Gems: []GemEffect{gem}}); !errors.Is(err, ErrUnsupportedEffect) {
			t.Errorf("incomplete gem accepted: %+v (%v)", gem, err)
		}
	}
}

func TestAdmissionEmptyCustomSkillRejected(t *testing.T) {
	if err := ValidateCustomSkillAction(ActionCustomSkill{CMPCost: 5}); !errors.Is(err, ErrUnsupportedEffect) {
		t.Fatalf("empty: %v", err)
	}
}
