package guild

import (
	"context"
	"errors"
	"strings"

	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	"github.com/witchcraze/party2re/internal/economy"
	"github.com/witchcraze/party2re/internal/validation"
)

// AssignOutcome is the roster change made by the guild leader.
type AssignOutcome string

const (
	AssignApproved                AssignOutcome = "approved"
	AssignRetitled                AssignOutcome = "retitled"
	AssignRejected                AssignOutcome = "rejected"
	AssignExpelled                AssignOutcome = "expelled"
	AssignStaleApplicationRemoved AssignOutcome = "stale_application_removed"
)

// Assign applies the current guild leader's title or removal command.
// Transaction: RunInTx covers authorization, affiliation, roster changes and the target's letter.
// Lock Order: characters(2, leader and target ascending) -> guilds(7) -> guild_members(7).
func (s *Service) Assign(ctx context.Context, guildID, leaderID, targetID, title string) (AssignOutcome, error) {
	guildID = strings.TrimSpace(guildID)
	if guildID == "" {
		return "", ErrInvalidGuildID
	}
	leaderID = strings.TrimSpace(leaderID)
	targetID = strings.TrimSpace(targetID)
	if leaderID == "" || targetID == "" {
		return "", ErrCharacterNotFound
	}
	title = validation.StripLegacyText(title)
	removing := title == RemovalTitle
	if !removing {
		normalized, err := ValidateRoleTitle(title)
		if err != nil {
			return "", err
		}
		title = normalized
	}

	var outcome AssignOutcome
	err := s.txProvider.RunInTx(ctx, func(txCtx context.Context) error {
		// Saving the letter locks both characters, so take them before the guild.
		if err := economy.LockInOrder(txCtx, []string{leaderID, targetID}, func(txCtx context.Context, id string) error {
			err := s.repo.LockCharacterForUpdate(txCtx, id)
			if errors.Is(err, ErrCharacterNotFound) {
				if id == leaderID {
					return ErrUnauthorized
				}
				return ErrTargetNotMember
			}
			return err
		}); err != nil {
			return err
		}
		lockedGuild, members, err := s.repo.GetGuildForUpdate(txCtx, guildID)
		if err != nil {
			return err
		}
		if err := authorizeCurrentLeader(lockedGuild, members, leaderID); err != nil {
			return err
		}
		var target *Member
		for i := range members {
			if members[i].CharacterID == targetID {
				target = &members[i]
				break
			}
		}
		if target == nil {
			return ErrTargetNotMember
		}
		if target.Role == RoleLeader {
			if removing {
				return ErrCannotKickLeader
			}
			return ErrCannotAssignToLeader
		}

		switch {
		case target.IsPending:
			outcome = AssignApproved
			if removing {
				outcome = AssignRejected
			}
			// The legacy roster rewrite discards the application before either branch.
			activeGuild, _, err := s.repo.GetGuildByCharacter(txCtx, targetID)
			switch {
			case err == nil && activeGuild.ID != guildID:
				outcome = AssignStaleApplicationRemoved
			case err == nil:
				return ErrMemberNotPending
			case !errors.Is(err, ErrCharacterNotInGuild):
				return err
			}
		case removing:
			outcome = AssignExpelled
		default:
			outcome = AssignRetitled
		}

		switch outcome {
		case AssignStaleApplicationRemoved, AssignRejected, AssignExpelled:
			if err := s.repo.RemoveMember(txCtx, guildID, targetID); err != nil {
				return err
			}
		case AssignApproved:
			if err := s.repo.ApproveMember(txCtx, guildID, targetID, title); err != nil {
				return err
			}
			if err := s.memories.Record(txCtx, targetID, corecharacter.MemoryGuildJoin, lockedGuild.Name+"の一員になりました。"); err != nil {
				return err
			}
		case AssignRetitled:
			if err := s.repo.AssignCustomRole(txCtx, guildID, targetID, title); err != nil {
				return err
			}
		}
		if err := s.sendAssignLetter(txCtx, outcome, lockedGuild.Name, leaderID, targetID); err != nil {
			return err
		}
		return s.repo.TouchActive(txCtx, guildID)
	})
	if err != nil {
		return "", err
	}
	return outcome, nil
}

// sendAssignLetter tells the target about an approval, rejection or expulsion.
func (s *Service) sendAssignLetter(ctx context.Context, outcome AssignOutcome, guildName, leaderID, targetID string) error {
	var before, after string
	switch outcome {
	case AssignApproved:
		before, after = "【加入のお知らせ】", "より、加入を歓迎します。これからよろしくお願いします。"
	case AssignRejected:
		before, after = "【申請の結果】", "より、今回の加入申請はお断りします。"
	case AssignExpelled:
		before, after = "【追放のお知らせ】", "より、あなたをギルドから追放しました。"
	default:
		return nil
	}
	return s.sendRosterLetter(ctx, leaderID, targetID, func(leaderName string) string {
		return before + guildName + " (ギルマス " + leaderName + ")" + after
	})
}

// sendRosterLetter saves a letter about a roster change in that change's transaction.
// A letter refused by the consecutive-letter wait is skipped (lib/system.cgi:send_letter only sets $mes).
func (s *Service) sendRosterLetter(ctx context.Context, senderID, recipientID string, content func(senderName string) string) error {
	if s.letterSender == nil || s.charReader == nil {
		return nil
	}
	sender, err := s.charReader.FindByID(ctx, senderID)
	if err != nil {
		return err
	}
	if err := s.letterSender.SendLetter(ctx, senderID, recipientID, content(sender.Name)); !errors.Is(err, ErrLetterThrottled) {
		return err
	}
	return nil
}
