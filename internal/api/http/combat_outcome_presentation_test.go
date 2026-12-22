package http

import (
	"net/http"
	"testing"

	"github.com/witchcraze/party2re/internal/battle"
)

func TestMonsterTameGatewayPresentation(t *testing.T) {
	for _, tc := range []struct {
		name          string
		success, full bool
		want          string
	}{
		{"success", true, false, "倒れたスライムが身を起こし、こちらへ歩み寄ってきた。スライムは仲間になりたそうに、アレックスのモンスター預かり所へと駆けていった。"},
		{"full box", false, true, "倒れたスライムが身を起こし、こちらへ歩み寄ってきた。だが、アレックスのモンスター預かり所には空きがなかった。スライムは名残惜しそうに姿を消した。"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newRunGatewayFixture(t)
			f.runs.tames = []battle.MonsterTameResult{{MonsterID: "monster-002", MonsterName: "スライム", TamerName: "アレックス", Success: tc.success, BoxFull: tc.full}}
			status, response := f.post(f.router(), "run_operation", `{"run_id":"run","version":3,"command_id":"c","operation":"attack","target_id":"foe"}`)
			if status != http.StatusOK {
				t.Fatalf("status=%d response=%s", status, response)
			}
			got := decodeRunReceipt(t, response).Tames
			if len(got) != 1 || got[0].Message != tc.want || got[0].Success != tc.success || got[0].BoxFull != tc.full || got[0].MonsterID != "monster-002" {
				t.Fatalf("lost taming outcome: %s", response)
			}
		})
	}
	if toMonsterTames(nil) != nil {
		t.Fatal("empty outcomes must stay absent")
	}
}
