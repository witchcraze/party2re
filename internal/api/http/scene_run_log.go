package http

import (
	"fmt"
	"strings"

	corebattle "github.com/witchcraze/party2re/internal/core/battle"
	"github.com/witchcraze/party2re/internal/placelog"
	"github.com/witchcraze/party2re/internal/runhost"
)

// runLogEntries renders the quest-room log facts in the legacy look
// (system.cgi:660–677). NPC rows speak as `＠` or the responding NPC, always
// in $npc_color.
func runLogEntries(rows []runhost.LogRow) []PlaceLogEntry {
	out := make([]PlaceLogEntry, 0, len(rows))
	for _, r := range rows {
		e := PlaceLogEntry{OccurredAt: r.OccurredAt.UTC(), SpeakerKind: string(r.SpeakerKind), Name: r.Name, Color: r.Color, Private: r.RecipientCharacterID != ""}
		if r.SpeakerKind == placelog.SpeakerNPC {
			e.Name, e.Color = "＠", npcColor
			if r.Name != "" && r.Name != "＠" {
				e.Name = "@" + strings.TrimPrefix(r.Name, "@")
			}
			for _, f := range r.Narration {
				if f.Kind == corebattle.NarrateMonsterRose {
					e.Name = f.Name // $npc_name loses its `@` (_battle.cgi:244–249).
				}
			}
		}
		var text strings.Builder
		text.WriteString(r.Text)
		// A pending curse resolves before the NPC chooses its operation.
		for i, f := range r.Narration {
			if f.Kind == corebattle.NarrateCurseEnded {
				text.WriteString(runNarrationText(r.Narration[:i+1]))
				r.Narration = r.Narration[i+1:]
				break
			}
		}
		if op := r.Operation; op != nil {
			text.WriteString(runOperationText(*op))
		}
		// A room action's notice precedes the level-up that follows it.
		if t := r.Treasure; t != nil {
			text.WriteString(runTreasureText(*t))
		}
		if l := r.Leader; l != nil {
			text.WriteString(leaderChangeText(l.Room, l.Leader))
		}
		if round := r.Round; round != nil {
			text.WriteString(runRoundText(*round))
		}
		if len(r.Narration) > 0 {
			// action and npc_turn write the line, a space, then the narration.
			if r.Text != "" || r.Operation != nil {
				text.WriteString(" ")
			}
			text.WriteString(runNarrationText(r.Narration))
		}
		if r.Kicked != "" {
			fmt.Fprintf(&text, " %sをきっくしました", r.Kicked)
		}
		if r.WallBump != "" {
			fmt.Fprintf(&text, " %s は壁にぶつかった！%s", r.Name, r.WallBump)
		}
		e.Text = text.String()
		out = append(out, e)
	}
	return out
}

func runLoggedName(n *runhost.LoggedName) string {
	if n.NPC {
		return "@" + strings.TrimPrefix(n.Name, "@")
	}
	return n.Name
}

// runStepText is `＠A`, `＠A>target`, `＠A>target input` or, for an input-only
// operation, `＠A>input`: legacy text puts the first argument after `>`.
func runStepText(s runhost.LoggedStep) string {
	text := "＠" + s.Name
	sep := ">"
	for _, arg := range []*runhost.LoggedName{s.Target, s.Input} {
		if arg != nil {
			text += sep + runLoggedName(arg)
			sep = " "
		}
	}
	return text
}

// runOperationText is the submitted line: `＠A>a`, the darkness field's
// `＠A>＠B b` and the additional `＠A>a ＠B>b` (_battle.cgi:563).
func runOperationText(op runhost.LoggedOperation) string {
	text := runStepText(op.First)
	if f := op.FollowUp; f != nil {
		text += ">＠" + f.Name
		if f.Target != nil {
			text += " " + runLoggedName(f.Target)
		}
	}
	if s := op.Second; s != nil {
		text += " " + runStepText(*s)
	}
	return text
}

// runTreasureText is shiraberu's $npc_com (_npc_action.cgi:63–82).
func runTreasureText(t runhost.TreasureResult) string {
	if t.Item == "" {
		return "しかし、宝箱の中身はからっぽだった…"
	}
	text := fmt.Sprintf("宝箱の中身は… %s でした！", t.Item)
	switch t.DeliveredTo {
	case "inventory":
		return text + t.Item + "を手に入れました！"
	case "lost":
		return text + fmt.Sprintf("しかし、%sの預かり所はいっぱいだった…。%sは%sをあきらめた", t.Opener, t.Opener, t.Item)
	}
	return text + t.Item + "は預かり所に送られました"
}

// runRoundText is a team room's かいし $npc_com (vs_player.cgi:119–216,
// vs_guild.cgi:83–194); <br /> becomes a line break.
func runRoundText(r runhost.RoundResult) string {
	var text strings.Builder
	switch {
	case r.Draw:
		fmt.Fprintf(&text, "第 %d ラウンドの勝負の結果は 「引き分け！」\n", r.Round)
	case r.Payout != nil && len(r.Payout.Names) == 0:
		text.WriteString("優勝パーティーがいないようです…")
	case r.Payout != nil:
		fmt.Fprintf(&text, "優勝パーティーの%sに %d Gが送られました！", strings.Join(r.Payout.Names, ","), r.Payout.Share)
	case r.Champions != nil:
		fmt.Fprintf(&text, "優勝は%sが所属する *+.%sギルド.+* です！", strings.Join(r.Champions.Names, ","), r.Champions.Guild)
	}
	for _, t := range r.Tally {
		fmt.Fprintf(&text, "%s %d勝 / ", t.Team, t.Wins)
	}
	if r.Started > 0 {
		fmt.Fprintf(&text, "第 %d ラウンド試合開始！", r.Started)
	}
	return text.String()
}
