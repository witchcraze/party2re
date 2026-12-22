package http

import (
	"testing"

	"github.com/witchcraze/party2re/internal/alchemy"
	"github.com/witchcraze/party2re/internal/blackmarket"
	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	"github.com/witchcraze/party2re/internal/gemstore"
)

// Branches not reached by the gateway fixtures.
func TestCommerceReplyBranches(t *testing.T) {
	for name, tc := range map[string]struct{ got, want string }{
		"alchemy known result": {
			alchemySynthesisReply(alchemy.SynthesisResult{IngredientNames: []string{"薬草", "聖水"}, ResultItemName: "エリクサー"}).Message,
			"薬草と聖水を預かったぞ。エリクサーの錬金に取りかかったぞい。ひと眠りしてから取りにおいで。",
		},
		"black market u-rare": {
			blackMarketSacrificeReply(&blackmarket.SacrificeResult{ItemName: "x", URarePointsGained: 2}).Message,
			"これは……ただの品ではないな。裏レアポイントを2刻んでおこう",
		},
		"gem store item": {
			gemStoreAppraiseReply(gemstore.AppraiseResult{Character: corecharacter.Character{Name: "Hero"}, IdentifiedName: "鉄の剣"}).Message,
			"拝見しました……こちらは鉄の剣ですね。",
		},
	} {
		if tc.got != tc.want {
			t.Errorf("%s: got %q, want %q", name, tc.got, tc.want)
		}
	}
}
