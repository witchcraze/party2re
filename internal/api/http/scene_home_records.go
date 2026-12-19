package http

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"

	"github.com/witchcraze/party2re/internal/collection"
	"github.com/witchcraze/party2re/internal/core/item"
	"github.com/witchcraze/party2re/internal/customskill"
	"github.com/witchcraze/party2re/internal/gemstore"
	jobapp "github.com/witchcraze/party2re/internal/job"
	"github.com/witchcraze/party2re/internal/playercontext"
)

// Home record views (home.cgi aitemuzukan/monster_book/job_master) show the
// observed home owner's records to owner and visitors alike; ＠かすたむすきる
// is offered only in one's own home.
var (
	homeRecordScenes        = []string{"home_collection", "home_monster_book", "home_job_master", "home_profile", "home_adventure_record"}
	homeCollectionFacility  = facility{title: "アイテム図鑑", read: (*Handler).homeCollectionSceneData}
	homeMonsterBookFacility = facility{title: "モンスターブック", read: (*Handler).homeMonsterBookSceneData}
	homeJobMasterFacility   = facility{title: "ジョブマスター", read: (*Handler).homeJobMasterSceneData}
	homeCustomSkillFacility = facility{title: "カスタムスキル", commands: []string{"custom_skill_set"}, read: (*Handler).homeCustomSkillSceneData}
)

// CollectionSection is one completion-tracked list of the item collection.
type CollectionSection struct {
	Entries  []HomeCollectionEntry         `json:"entries"`
	Progress collection.CompletionProgress `json:"progress"`
}

type HomeCollectionEntry struct {
	collection.ItemCollectionEntry
	Power  *int `json:"power,omitempty"`
	Weight *int `json:"weight,omitempty"`
	Price  *int `json:"price,omitempty"`
}

type HomeCollectionSceneData struct {
	Parent    string            `json:"parent"`
	OwnerID   string            `json:"owner_id"`
	OwnerName string            `json:"owner_name"`
	Weapons   CollectionSection `json:"weapons"`
	Armors    CollectionSection `json:"armors"`
	Items     CollectionSection `json:"items"`
}

type HomeMonsterBookSceneData struct {
	Parent    string                        `json:"parent"`
	OwnerID   string                        `json:"owner_id"`
	OwnerName string                        `json:"owner_name"`
	Entries   []collection.MonsterBookEntry `json:"entries"`
	Progress  collection.CompletionProgress `json:"progress"`
}

type HomeJobMasterSceneData struct {
	Parent    string                     `json:"parent"`
	OwnerName string                     `json:"owner_name"`
	Mastery   jobapp.CharacterJobMastery `json:"mastery"`
}

type HomeCustomSkillSceneData struct {
	Parent string `json:"parent"`
	// CustomSkill is null until the owner first sets one.
	CustomSkill *customskill.CustomSkill `json:"custom_skill"`
	Gems        []CustomSkillGem         `json:"gems"`
}

// CustomSkillGem is one kind of gem the skill can take and how many there are.
type CustomSkillGem struct {
	DefinitionID string `json:"definition_id"`
	Name         string `json:"name"`
	Quantity     int    `json:"quantity"`
	SlotCost     int    `json:"slot_cost"`
	MPCost       int    `json:"mp_cost"`
}

// homeRecordOwner is whose records the scene shows; legacy heads each page with the name.
func (h *Handler) homeRecordOwner(ctx context.Context, r playercontext.Result) (id, name string, err error) {
	id = homeOwner(r.Navigation, r.Snapshot.Character.ID)
	if id == r.Snapshot.Character.ID {
		return id, r.Snapshot.Character.Name, nil
	}
	owner, err := h.characters.Get(ctx, id)
	return id, owner.Name, err
}

func (h *Handler) homeCollectionSceneData(ctx context.Context, r playercontext.Result) (any, error) {
	if h.collections == nil || h.collections.catalog == nil {
		return nil, errSceneNotConfigured
	}
	owner, name, err := h.homeRecordOwner(ctx, r)
	if err != nil {
		return nil, err
	}
	data := HomeCollectionSceneData{Parent: "home", OwnerID: owner, OwnerName: name}
	for _, section := range []struct {
		into  *CollectionSection
		read  func(context.Context, string) ([]collection.ItemCollectionEntry, collection.CompletionProgress, error)
		stats func(string) (int, int)
	}{
		{&data.Weapons, h.collections.GetWeaponCollection, item.NominalWeaponStats},
		{&data.Armors, h.collections.GetArmorCollection, item.NominalArmorStats},
		{&data.Items, func(ctx context.Context, id string) ([]collection.ItemCollectionEntry, collection.CompletionProgress, error) {
			return h.collections.GetItemCollection(ctx, id, "item")
		}, nil},
	} {
		entries, progress, err := section.read(ctx, owner)
		if err != nil {
			return nil, err
		}
		section.into.Progress = progress
		section.into.Entries = make([]HomeCollectionEntry, 0, len(entries))
		for _, entry := range entries {
			row := HomeCollectionEntry{ItemCollectionEntry: entry}
			def, err := h.collections.catalog.FindByID(entry.ItemID)
			if err == nil {
				row.Price = &def.Price
				if section.stats != nil {
					power, weight := section.stats(def.ID)
					row.Power, row.Weight = &power, &weight
				}
			} else if !errors.Is(err, item.ErrDefinitionNotFound) {
				return nil, fmt.Errorf("read collection catalog item %s: %w", entry.ItemID, err)
			}
			section.into.Entries = append(section.into.Entries, row)
		}
	}
	return data, nil
}

func (h *Handler) homeMonsterBookSceneData(ctx context.Context, r playercontext.Result) (any, error) {
	if h.collections == nil {
		return nil, errSceneNotConfigured
	}
	owner, name, err := h.homeRecordOwner(ctx, r)
	if err != nil {
		return nil, err
	}
	entries, progress, err := h.collections.GetMonsterBook(ctx, owner)
	if err != nil {
		return nil, err
	}
	return HomeMonsterBookSceneData{Parent: "home", OwnerID: owner, OwnerName: name, Entries: append([]collection.MonsterBookEntry{}, entries...), Progress: progress}, nil
}

func (h *Handler) homeJobMasterSceneData(ctx context.Context, r playercontext.Result) (any, error) {
	if h.jobs == nil {
		return nil, errSceneNotConfigured
	}
	owner, name, err := h.homeRecordOwner(ctx, r)
	if err != nil {
		return nil, err
	}
	mastery, err := h.jobs.GetJobMastery(ctx, owner)
	if err != nil {
		return nil, err
	}
	if mastery.Jobs == nil {
		mastery.Jobs = []jobapp.JobProgress{}
	}
	return HomeJobMasterSceneData{Parent: "home", OwnerName: name, Mastery: mastery}, nil
}

// homeCustomSkillSceneData always observes the actor, as custom_skill_set does.
func (h *Handler) homeCustomSkillSceneData(ctx context.Context, r playercontext.Result) (any, error) {
	if h.customSkills == nil || h.gemstore == nil {
		return nil, errSceneNotConfigured
	}
	skill, err := h.customSkills.GetCustomSkill(ctx, r.Snapshot.Character.ID)
	if err != nil {
		return nil, err
	}
	box, err := h.gemstore.GetGemBox(ctx, r.Snapshot.Character.ID)
	if err != nil {
		return nil, err
	}
	catalog, err := gemCatalog()
	if err != nil {
		return nil, err
	}
	gems := []CustomSkillGem{}
	for _, id := range customskill.ChoosableGems(box, skill) {
		if i := slices.IndexFunc(gems, func(g CustomSkillGem) bool { return g.DefinitionID == id }); i >= 0 {
			gems[i].Quantity++
		} else if gem, ok := catalog.FindGemByID(id); ok {
			gems = append(gems, CustomSkillGem{DefinitionID: id, Name: gem.Name, Quantity: 1, SlotCost: gem.SlotCost, MPCost: gem.MPCost})
		}
	}
	return HomeCustomSkillSceneData{Parent: "home", CustomSkill: skill, Gems: gems}, nil
}

type CustomSkillService interface {
	GetCustomSkill(ctx context.Context, characterID string) (*customskill.CustomSkill, error)
	SetCustomSkill(ctx context.Context, characterID, name, comment string, gems [3]string) (*customskill.CustomSkill, error)
}

// customSkillSetRequest has one input per gem slot, as custom_skill.cgi has; an omitted one is empty.
type customSkillSetRequest struct {
	Name    string `json:"name"`
	Comment string `json:"comment"`
	Gem1    string `json:"gem1"`
	Gem2    string `json:"gem2"`
	Gem3    string `json:"gem3"`
}

// WithCustomSkill configures the custom skill view and its custom_skill_set command.
func WithCustomSkill(skills CustomSkillService) Option {
	return func(h *Handler) {
		h.customSkills = skills
		if skills == nil {
			withActionCommand[customSkillSetRequest]("custom_skill_set", nil, nil)(h)
			return
		}
		withActionCommand("custom_skill_set", func(ctx context.Context, actor string, p customSkillSetRequest) (any, error) {
			return skills.SetCustomSkill(ctx, actor, p.Name, p.Comment, [3]string{p.Gem1, p.Gem2, p.Gem3})
		}, customSkillRejection)(h)
	}
}

func customSkillRejection(err error) (int, ErrorDetail) {
	switch {
	case errors.Is(err, customskill.ErrInvalidSkillName):
		return http.StatusBadRequest, ErrorDetail{Code: "CUSTOM_SKILL_INVALID_NAME", Message: "Enter a valid skill name."}
	case errors.Is(err, customskill.ErrInvalidSkillComment):
		return http.StatusBadRequest, ErrorDetail{Code: "CUSTOM_SKILL_INVALID_COMMENT", Message: "Enter a valid skill line."}
	case errors.Is(err, customskill.ErrTooManyGemSlots):
		return http.StatusBadRequest, ErrorDetail{Code: "CUSTOM_SKILL_TOO_MANY_SLOTS", Message: "The gems need more than 3 slots."}
	case errors.Is(err, customskill.ErrGemNotOwned), errors.Is(err, customskill.ErrGemNotFound):
		return http.StatusBadRequest, ErrorDetail{Code: "CUSTOM_SKILL_GEM_UNAVAILABLE", Message: "Choose gems from your gem box."}
	case errors.Is(err, gemstore.ErrGemBoxFull):
		return http.StatusConflict, ErrorDetail{Code: "GEM_BOX_FULL", Message: "The gem box cannot take the replaced gems back."}
	default:
		return 0, ErrorDetail{}
	}
}

// CollectionService reads a character's monster book and item collections.
type CollectionService interface {
	GetMonsterBook(ctx context.Context, characterID string) ([]collection.MonsterBookEntry, collection.CompletionProgress, error)
	GetItemCollection(ctx context.Context, characterID, category string) ([]collection.ItemCollectionEntry, collection.CompletionProgress, error)
	GetWeaponCollection(ctx context.Context, characterID string) ([]collection.ItemCollectionEntry, collection.CompletionProgress, error)
	GetArmorCollection(ctx context.Context, characterID string) ([]collection.ItemCollectionEntry, collection.CompletionProgress, error)
}

type collectionReader struct {
	CollectionService
	catalog item.DefinitionProvider
}

// WithCollection configures the collection reads of the Home record views and trajectory.
func WithCollection(c CollectionService, catalog item.DefinitionProvider) Option {
	return func(h *Handler) {
		h.collections = nil
		if c != nil {
			h.collections = &collectionReader{CollectionService: c, catalog: catalog}
		}
	}
}
