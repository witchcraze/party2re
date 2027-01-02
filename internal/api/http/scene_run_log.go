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
		var line runParts
		line.add(partPlain, r.Text)
		// A pending curse resolves before the NPC chooses its operation.
		for i, f := range r.Narration {
			if f.Kind == corebattle.NarrateCurseEnded {
				line.narrate(r.Narration[:i+1])
				r.Narration = r.Narration[i+1:]
				break
			}
		}
		if op := r.Operation; op != nil {
			line.add(partPlain, runOperationText(*op))
		}
		// A room action's notice precedes the level-up that follows it.
		if t := r.Treasure; t != nil {
			kind := partReward
			if t.Item == "" || t.DeliveredTo == "lost" {
				kind = partPlain
			}
			line.add(kind, runTreasureText(*t))
		}
		if l := r.Leader; l != nil {
			line.add(partPlain, leaderChangeText(l.Room, l.Leader))
		}
		if round := r.Round; round != nil {
			line.addRound(*round)
		}
		if len(r.Narration) > 0 {
			// action and npc_turn write the line, a space, then the narration.
			if r.Text != "" || r.Operation != nil {
				line.add(partPlain, " ")
			}
			line.narrate(r.Narration)
		}
		if r.Kicked != "" {
			line.add(partPlain, " "+kickOutcome(r.Kicked))
		}
		if r.WallBump != "" {
			line.add(partPlain, fmt.Sprintf(" %sは壁に突き当たった！%s", r.Name, r.WallBump))
		}
		e.Text, e.Parts = line.text(), line.published()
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

// runTreasureText renders the treasure opening log line.
func runTreasureText(t runhost.TreasureResult) string {
	if t.Item == "" {
		return "宝箱を開けたが、中は空だった。"
	}
	text := fmt.Sprintf("宝箱から%sが見つかった！", t.Item)
	switch t.DeliveredTo {
	case "inventory":
		return text + t.Item + "を手元に収めた。" + registeredNotice(t.Registered)
	case "lost":
		return text + fmt.Sprintf("しかし、%sの預かり所に空きがなく、%sは%sを受け取れなかった。", t.Opener, t.Opener, t.Item)
	}
	return text + t.Item + "は預かり所へ送られた。"
}

// addRound adds a team room's かいし $npc_com (vs_player.cgi:119–216,
// vs_guild.cgi:83–194); <br /> becomes a line break.
func (p *runParts) addRound(r runhost.RoundResult) {
	switch {
	case r.Draw:
		p.add(partPlain, fmt.Sprintf("第%dラウンドは引き分けに終わった！\n", r.Round))
	case r.Payout != nil && len(r.Payout.Names) == 0:
		p.add(partPlain, "今回は優勝パーティーが決まらなかった…")
	case r.Payout != nil:
		p.add(partReward, fmt.Sprintf("優勝した%sへ賞金%d Gが贈られた！", strings.Join(r.Payout.Names, "、"), r.Payout.Share))
		p.add(partPlain, "賞金は預かり所に届いている。")
	case r.Champions != nil:
		p.add(partPlain, fmt.Sprintf("%sの所属する「%sギルド」が優勝を果たした！", strings.Join(r.Champions.Names, "、"), r.Champions.Guild))
	}
	for _, t := range r.Tally {
		p.add(partPlain, fmt.Sprintf("%s %d勝 / ", t.Team, t.Wins))
	}
	if r.Started > 0 {
		p.add(partPlain, fmt.Sprintf("第 %d ラウンド試合開始！", r.Started))
	}
}
