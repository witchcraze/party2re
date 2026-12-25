package battle

import (
	"context"
	"errors"
	"strings"

	corebattle "github.com/witchcraze/party2re/internal/core/battle"
	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	corejob "github.com/witchcraze/party2re/internal/core/job"
)

// JobHistoryRepository is deliberately read-only: battle copies never record
// training, change the permanent job pair or save a temporary SP baseline.
type JobHistoryRepository interface {
	FindByCharacterID(context.Context, string) (corejob.CharacterJob, error)
}

func WithJobHistoryRepository(repo JobHistoryRepository) Option {
	return func(s *Service) { s.jobHistory = repo }
}

// AppearanceProvider reads a character's currently worn appearance asset ID.
// An empty string with nil error means no costume or wish appearance is worn.
type AppearanceProvider interface {
	GetActiveAppearance(ctx context.Context, characterID string) (string, error)
}

// WithAppearanceProvider configures the worn-appearance reader used when
// building run actors.
func WithAppearanceProvider(provider AppearanceProvider) Option {
	return func(s *Service) { s.appearances = provider }
}

// DefaultActorIcon is the fallback appearance used when neither a worn
// appearance nor a job appearance can be derived.
const DefaultActorIcon = "assets/images/placeholders/character/character-default.svg"

// ResolveActorAppearance returns char's worn appearance asset ID when active,
// otherwise its job appearance asset ID, falling back to DefaultActorIcon.
func ResolveActorAppearance(ctx context.Context, provider AppearanceProvider, char corecharacter.Character) (string, error) {
	if provider != nil && strings.TrimSpace(char.ID) != "" {
		worn, err := provider.GetActiveAppearance(ctx, char.ID)
		if err != nil {
			return "", err
		}
		if trimmed := strings.TrimSpace(worn); trimmed != "" {
			return trimmed, nil
		}
	}
	if jobIcon := corecharacter.JobAppearance(char.JobID, char.Gender); jobIcon != "" {
		return jobIcon, nil
	}
	return DefaultActorIcon, nil
}

// BuildLifetimeActor shares the equipment-aware participant builder. The
// consumer supplies the original appearance identity reference, and retains
// transaction/snapshot ownership. Run reloads use saved state, not this builder.
func (s *Service) BuildLifetimeActor(ctx context.Context, characterID, icon string) (corebattle.LifetimeActor, error) {
	if s.charRepo == nil || strings.TrimSpace(characterID) == "" {
		return corebattle.LifetimeActor{}, ErrCharacterNotFound
	}
	if s.jobHistory == nil {
		return corebattle.LifetimeActor{}, ErrInvalidRequest
	}
	char, err := s.charRepo.FindByID(ctx, strings.TrimSpace(characterID))
	if err != nil {
		return corebattle.LifetimeActor{}, err
	}
	return s.BuildLifetimeActorFromCharacter(ctx, char, icon)
}

// BuildLifetimeActorFromCharacter uses the same character record used to admit the player.
func (s *Service) BuildLifetimeActorFromCharacter(ctx context.Context, char corecharacter.Character, icon string) (corebattle.LifetimeActor, error) {
	if s.jobHistory == nil {
		return corebattle.LifetimeActor{}, ErrInvalidRequest
	}
	p, inv, err := s.buildParticipantFromCharacter(ctx, char, nil)
	if err != nil {
		return corebattle.LifetimeActor{}, err
	}
	history, err := s.jobHistory.FindByCharacterID(ctx, char.ID)
	if errors.Is(err, corejob.ErrCharacterJobNotFound) {
		history, err = corejob.NewCharacterJob(char.ID, char.JobID)
	}
	if err != nil {
		return corebattle.LifetimeActor{}, err
	}
	if history.CharacterID != char.ID {
		return corebattle.LifetimeActor{}, ErrInvalidRequest
	}
	if icon == "" {
		icon, err = ResolveActorAppearance(ctx, s.appearances, char)
		if err != nil {
			return corebattle.LifetimeActor{}, err
		}
	}
	p.Icon = icon
	// Explicit effects inspect equipped identities, never bag contents. The
	// batch participant's historical inventory-based passives stay separate.
	p.ItemDefinitionIDs = nil
	for _, id := range []string{p.Gear.WeaponID, p.Gear.ArmorID, p.Gear.AccessoryID} {
		if id != "" {
			p.ItemDefinitionIDs = append(p.ItemDefinitionIDs, id)
		}
	}
	// Explicit state preserves fallen entrants; the batch builder's HP fallback
	// remains unchanged for its existing callers.
	p.HP = char.Stats.HP
	p.ExperienceReward, p.GoldReward = char.BattleRowRewards()
	jobs := corebattle.BattleJobs{JobID: char.JobID, SP: char.SP, OldJobID: char.OldJobID, OldSP: char.OldSP}
	a := corebattle.LifetimeActor{Participant: p, Jobs: jobs, OriginalJobs: jobs, WeaponSeal: char.WeaponSeal, Tension: 1, Hit: 95}
	provider := s.jobProvider
	if provider == nil {
		provider, err = corejob.InitialCatalog()
		if err != nil {
			return corebattle.LifetimeActor{}, err
		}
	}
	var tiers [2]int
	for i, id := range []string{char.JobID, char.OldJobID} {
		if id == "" {
			continue
		}
		job, err := provider.FindByID(id)
		if err != nil {
			return corebattle.LifetimeActor{}, err
		}
		tiers[i] = job.CMPTier
	}
	// quest.cgi:1191–1192 starts with the derived CMP pool full.
	a.MaxCMP = char.CMP(tiers[0], tiers[1])
	a.CMP = a.MaxCMP
	// quest.cgi:1199–1200 draws the first recharge wait (3–9) on room entry,
	// so the first recovery waits for a drawn threshold instead of firing at once.
	a.CMPNeedCharge = 3 + s.rollIntn(7)
	if s.customSkills != nil {
		custom, err := s.customSkills.FindCustomSkill(ctx, char.ID)
		if err != nil {
			return corebattle.LifetimeActor{}, err
		}
		if custom != nil {
			a.Custom = &corebattle.CustomLoadout{Name: custom.Name, Gems: custom.Gems, Cost: custom.CMP}
		}
	}
	if s.invRepo != nil {
		a.HeldToolID = inv.HeldToolID()
	}
	a.JobHistory = make(map[string]*int)
	for _, change := range history.History {
		if change.FromJobID != "" {
			a.JobHistory[change.FromJobID] = nil
		}
	}
	for _, ids := range [][]string{history.MasteredJobs, history.RecordedJobIDs} {
		for _, id := range ids {
			if id != "" {
				a.JobHistory[id] = nil
			}
		}
	}
	for id := range a.JobHistory {
		if sp, known := history.SavedSP(id); known {
			a.JobHistory[id] = &sp
		}
	}
	if len(a.JobHistory) == 0 {
		a.JobHistory = nil
	}
	return a, nil
}
