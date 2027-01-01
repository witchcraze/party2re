package http

import (
	"context"
	"errors"
	"io/fs"
	"slices"
	"testing/fstest"
	"time"

	"github.com/witchcraze/party2re/internal/adventure"
	"github.com/witchcraze/party2re/internal/assets"
	"github.com/witchcraze/party2re/internal/bank"
	"github.com/witchcraze/party2re/internal/blackmarket"
	"github.com/witchcraze/party2re/internal/boss"
	"github.com/witchcraze/party2re/internal/casino"
	"github.com/witchcraze/party2re/internal/challenge"
	"github.com/witchcraze/party2re/internal/character"
	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	corejob "github.com/witchcraze/party2re/internal/core/job"
	"github.com/witchcraze/party2re/internal/dungeon"
	"github.com/witchcraze/party2re/internal/guild"
	"github.com/witchcraze/party2re/internal/gvg"
	"github.com/witchcraze/party2re/internal/home"
	"github.com/witchcraze/party2re/internal/maintenance"
	"github.com/witchcraze/party2re/internal/pagination"
	"github.com/witchcraze/party2re/internal/party"
	"github.com/witchcraze/party2re/internal/placelog"
	"github.com/witchcraze/party2re/internal/playercontext"
	"github.com/witchcraze/party2re/internal/pvp"
	"github.com/witchcraze/party2re/internal/runhost"
	"github.com/witchcraze/party2re/internal/secretshop"
	"github.com/witchcraze/party2re/internal/testutil/contexttest"
	"github.com/witchcraze/party2re/internal/theme"
)

// OpenAPISpec returns the embedded OpenAPI 3.1 JSON specification bytes for package http_test.
func OpenAPISpec() []byte {
	return openapiJSON
}

// NewTestHandler builds a Handler from the services a test supplies, without
// NewHandler's completeness check. The services that requests and lists pass
// through default to idle ones; any other missing service panics when used.
func NewTestHandler(players PlayerService, characters CharacterService, adventures AdventureService, shops ShopService, opts ...Option) (*Handler, error) {
	h := newHandler(players, characters, adventures, shops, opts...)
	// Without either, places keep no log, so commands skip the member refresh.
	unlogged := h.placeLog == nil && h.placeMembers == nil
	if runs, ok := h.normalRuns.(RunService); ok && h.runs == nil {
		h.runs = runs
	}
	if h.playerContext == nil {
		h.playerContext = contexttest.NewService(nil, nil, StandingIn("town"))
	}
	setDefault[ActivityRecorder](&h.activity, idleActivity{})
	setDefault[PlaceLog](&h.placeLog, idlePlaceLog{})
	setDefault[PlaceMembers](&h.placeMembers, idlePlaceMembers{})
	setDefault[AppearanceService](&h.appearances, unadorned{})
	if members, ok := h.placeMembers.(interface {
		Leave(ctx context.Context, characterID string) error
	}); ok {
		playercontext.WithPlaceDeparture(members.Leave)(h.playerContext)
	}
	setDefault[CasinoService](&h.casino, idleCasino{})
	setDefault[JobService](&h.jobs, idleJobs{})
	setDefault[HomeService](&h.homes, idleHomes{})
	setDefault[ThemeService](&h.themes, theme.NewService(nil, false, nil))
	setDefault[MaintenanceService](&h.maintenance, idleMaintenance{})
	setDefault[StatusHeaderReader](&h.statusHeader, plainStatusHeader{})
	setDefault[RunService](&h.runs, idleRuns{})
	setDefault[NormalRunService](&h.normalRuns, idleNormalRuns{})
	setDefault[MatchRunService](&h.pvpRuns, idleMatchRuns{})
	setDefault[MatchRunService](&h.gvgRuns, idleMatchRuns{})
	setDefault[BankService](&h.bank, idleBank{})
	setDefault[BlackMarketService](&h.blackmarket, idleBlackMarket{})
	setDefault[SecretShopService](&h.secretshop, idleSecretShop{})
	setDefault[GuildService](&h.guild, idleGuild{})
	setDefault[PartyService](&h.parties, idleParties{})
	setDefault[ChallengeService](&h.challenges, idleChallenges{})
	setDefault[DungeonService](&h.dungeons, idleDungeons{})
	setDefault[SealingRoomService](&h.sealingRooms, idleSealingRooms{})
	setDefault[PvPService](&h.pvp, idlePvP{})
	setDefault[GvGService](&h.gvg, idleGvG{})
	setDefault[QuestStageLister](&h.questStages, idleStages{})
	setDefault[runhost.Spectating](&h.spectatedRooms, runhost.SpectatedRooms{})
	setDefault[ReplayArchive](&h.replay, idleReplay{})
	setDefault[fs.FS](&h.webClient, fstest.MapFS{})
	if h.assets == nil {
		library, err := assets.Open(nil)
		if err != nil {
			return nil, err
		}
		h.assets = library
	}
	if h.speech == nil {
		h.speech = newTestSpeechService(h, noNames{})
	} else if named, ok := h.speech.(speechNames); ok {
		h.speech = newTestSpeechService(h, named)
	}
	h.connect()
	if unlogged {
		for id, adapter := range h.sceneAdapters {
			adapter.placeLog = false
			h.sceneAdapters[id] = adapter
		}
	}
	return h, nil
}

// speechNames holds the speech slot until NewTestHandler builds the service.
type speechNames struct {
	SpeechService
	placelog.CharacterNameLookup
}

// WithSpeechNames supplies the characters whispers and invitations can address.
func WithSpeechNames(names placelog.CharacterNameLookup) Option {
	return WithSpeech(speechNames{CharacterNameLookup: names})
}

// WithTestSleepStatus adapts a Home GetSleepStatus double for PlayerContext admission tests.
func WithTestSleepStatus(homes interface {
	GetSleepStatus(context.Context, string) (home.SleepStatus, error)
}) func(*playercontext.Service) {
	return playercontext.WithSleepStatus(func(ctx context.Context, characterID string) (playercontext.SleepStatus, error) {
		status, err := homes.GetSleepStatus(ctx, characterID)
		if err != nil {
			return playercontext.SleepStatus{}, err
		}
		return playercontext.SleepStatus{
			Sleeping:         status.Sleeping,
			CanWake:          status.CanWake,
			RemainingSeconds: status.RemainingSeconds,
		}, nil
	})
}

func defaultScene(d playercontext.SceneDefinition) playercontext.SceneDefinition {
	if d.Actions == nil && d.SubjectActions == nil && d.OwnedSubjectActions == nil {
		d.Actions, d.SubjectActions, d.OwnedSubjectActions = playercontext.DefaultSceneActions(d.ID)
	}
	return d
}

func testNavigation(store playercontext.NavigationRepository, definitions ...playercontext.SceneDefinition) func(*playercontext.Service) {
	filled := make([]playercontext.SceneDefinition, len(definitions))
	for i, d := range definitions {
		filled[i] = defaultScene(d)
	}
	return playercontext.WithNavigation(store, filled...)
}

func allDefaultSceneActions(sceneID string) []string {
	a, s, o := playercontext.DefaultSceneActions(sceneID)
	return slices.Concat(a, s, o)
}

// StandingIn is a navigation option for an actor standing in scene, optionally
// admitting extra location-gated commands in that scene for command-focused tests.
func StandingIn(scene string, extra ...string) func(*playercontext.Service) {
	definitions := []playercontext.SceneDefinition{defaultScene(playercontext.SceneDefinition{ID: "town"})}
	if scene != "town" {
		definitions = append(definitions, defaultScene(playercontext.SceneDefinition{ID: scene, Parent: "town"}))
	}
	target := &definitions[len(definitions)-1]
	for _, id := range extra {
		if def, ok := playercontext.GetAction(id); ok && def.RequiredGates.Has(playercontext.GateLocationCheck) && def.ActivityKind == "" && def.Category != "navigation" && !slices.Contains(target.Actions, id) {
			target.Actions = append(target.Actions, id)
		}
	}
	return playercontext.WithNavigation(&gatewayNavigationStore{selection: playercontext.Selection{Destination: scene}}, definitions...)
}

func setDefault[T comparable](service *T, idle T) {
	var none T
	if *service == none {
		*service = idle
	}
}

type idleActivity struct{}

func (idleActivity) Begin(ctx context.Context, _ string) context.Context { return ctx }
func (idleActivity) Save(context.Context, string) error                  { return nil }

type idlePlaceLog struct{}

func (idlePlaceLog) Read(context.Context, placelog.Place, string) ([]placelog.Entry, error) {
	return nil, nil
}
func (idlePlaceLog) Append(context.Context, placelog.Place, ...placelog.Entry) error { return nil }

// unadorned characters wear no costume.
type unadorned struct{}

func (unadorned) GetActiveAppearance(context.Context, string) (string, error) { return "", nil }
func (unadorned) GetActiveAppearances(context.Context, []string) (map[string]string, error) {
	return nil, nil
}

type idlePlaceMembers struct{}

func (idlePlaceMembers) Refresh(context.Context, placelog.Place, placelog.Member, time.Time) error {
	return nil
}
func (idlePlaceMembers) Read(context.Context, placelog.Place, time.Time) ([]placelog.Member, error) {
	return nil, nil
}

type idleCasino struct{ CasinoService }

func (idleCasino) GetAccount(context.Context, string) (casino.Account, error) {
	return casino.Account{}, nil
}
func (idleCasino) GetRoomView(context.Context, string, string, string) (*casino.RoomView, error) {
	return &casino.RoomView{}, nil
}

type idleJobs struct{ JobService }

func (idleJobs) ListDefinitions() []corejob.Definition { return nil }

type idleHomes struct{ HomeService }

func (idleHomes) ListInbox(context.Context, string, int, int) (home.LetterListResult, error) {
	return home.LetterListResult{}, nil
}

type idleMaintenance struct{ MaintenanceService }

func (idleMaintenance) GetStatus(context.Context) (maintenance.Status, error) {
	return maintenance.Status{}, nil
}

type plainStatusHeader struct{}

func (plainStatusHeader) StatusHeader(_ context.Context, c corecharacter.Character) (character.StatusHeader, error) {
	return character.NewStatusHeader(c, character.HeldItems{}, nil), nil
}

type idleRuns struct{ RunService }

func (idleRuns) ObserveRun(context.Context, string, string) (*runhost.Observation, error) {
	return nil, nil
}

type idleNormalRuns struct{ NormalRunService }

func (idleNormalRuns) ListQuestRooms(context.Context) ([]runhost.QuestRoom, error) { return nil, nil }
func (idleNormalRuns) CrawlModes(context.Context, string) ([]string, error) {
	return []string{adventure.CrawlModeNormal}, nil
}

type idleMatchRuns struct{ MatchRunService }

func (idleMatchRuns) ListQuestRooms(context.Context) ([]runhost.QuestRoom, error) { return nil, nil }

type idleBank struct{ BankService }

func (idleBank) GetState(context.Context, string) (bank.State, error) { return bank.State{}, nil }

type idleBlackMarket struct{ BlackMarketService }

func (idleBlackMarket) GetStatus(context.Context, string) (*blackmarket.Status, error) {
	return nil, blackmarket.ErrAccessDenied
}

type idleSecretShop struct{ SecretShopService }

func (idleSecretShop) GetShopStatus(context.Context, string) (*secretshop.ShopStatus, error) {
	return nil, secretshop.ErrAccessDenied
}

type noNames struct{}

func (noNames) FindByName(context.Context, string) (corecharacter.Character, error) {
	return corecharacter.Character{}, corecharacter.ErrNotFound
}

type idleGuild struct{ GuildService }

func (idleGuild) GetByCharacter(context.Context, string) (guild.Guild, guild.Member, error) {
	return guild.Guild{}, guild.Member{}, guild.ErrCharacterNotInGuild
}

type idleParties struct{ PartyService }

func (idleParties) ListParties(context.Context, string, int, int) (pagination.Page[party.PartySummary], error) {
	return pagination.Page[party.PartySummary]{}, nil
}
func (idleParties) GetParty(context.Context, string) (party.PartyDetail, error) {
	return party.PartyDetail{}, party.ErrNotFound
}
func (idleParties) RenewLobby(context.Context, string, string, func(context.Context) error) error {
	return party.ErrNotFound
}

type idleChallenges struct{ ChallengeService }

func (idleChallenges) ListQuestRooms(context.Context) ([]runhost.QuestRoom, error) { return nil, nil }
func (idleChallenges) AvailableTiers(int) []challenge.ChallengeTier                { return nil }

type idleDungeons struct{ DungeonService }

func (idleDungeons) ListQuestRooms(context.Context) ([]runhost.QuestRoom, error) { return nil, nil }
func (idleDungeons) ListDungeons(context.Context, corecharacter.Character) ([]dungeon.Dungeon, error) {
	return nil, nil
}

type idleSealingRooms struct{ SealingRoomService }

func (idleSealingRooms) QuestRooms(context.Context) ([]boss.QuestRoom, error) { return nil, nil }

type idlePvP struct{ PvPService }

func (idlePvP) ListRooms(context.Context) ([]pvp.RoomSummary, error) { return nil, nil }
func (idlePvP) RenewRoom(context.Context, string, string, func(context.Context) error) error {
	return pvp.ErrRoomNotFound
}

type idleGvG struct{ GvGService }

func (idleGvG) ListRooms(context.Context) ([]gvg.RoomSummary, error) { return nil, nil }
func (idleGvG) RenewRoom(context.Context, string, string, func(context.Context) error) error {
	return gvg.ErrRoomNotFound
}

type testSpeakerLookup struct{ chars CharacterService }

func (l testSpeakerLookup) FindByID(ctx context.Context, id string) (corecharacter.Character, error) {
	return l.chars.Get(ctx, id)
}

func newTestSpeechService(h *Handler, names placelog.CharacterNameLookup) *placelog.SpeechService {
	renewNone := func(context.Context, string, string, func(context.Context) error) error {
		return errors.New("test handler has no room to renew")
	}
	casinoRenew := placelog.RoomRenewer(renewNone)
	if r, ok := h.casino.(interface {
		RenewRoom(context.Context, string, string, func(context.Context) error) error
	}); ok {
		casinoRenew = r.RenewRoom
	}
	var waiting []placelog.WaitingRoom
	if r, ok := h.parties.(interface {
		RenewLobby(context.Context, string, string, func(context.Context) error) error
	}); ok {
		waiting = append(waiting, placelog.WaitingRoom{Renew: r.RenewLobby, NotFound: party.ErrNotFound})
	}
	if r, ok := h.pvp.(interface {
		RenewRoom(context.Context, string, string, func(context.Context) error) error
	}); ok {
		waiting = append(waiting, placelog.WaitingRoom{Renew: r.RenewRoom, NotFound: pvp.ErrRoomNotFound})
	}
	if r, ok := h.gvg.(interface {
		RenewRoom(context.Context, string, string, func(context.Context) error) error
	}); ok {
		waiting = append(waiting, placelog.WaitingRoom{Renew: r.RenewRoom, NotFound: gvg.ErrRoomNotFound})
	}
	if len(waiting) == 0 {
		waiting = []placelog.WaitingRoom{{Renew: renewNone, NotFound: party.ErrNotFound}}
	}
	runSpeak := placelog.RunSpeaker(func(context.Context, placelog.RunSpeech) error {
		return errors.New("test handler has no run to speak in")
	})
	if r, ok := h.runs.(interface {
		Speak(context.Context, runhost.Speech) error
	}); ok {
		runSpeak = func(ctx context.Context, speech placelog.RunSpeech) error {
			return r.Speak(ctx, runhost.Speech{
				PlayerID: speech.PlayerID, ActorID: speech.ActorID, RoomID: speech.RoomID, Text: speech.Text, RecipientID: speech.RecipientID,
			})
		}
	}
	var recordRunInvite placelog.LobbySceneRecorder
	if r, ok := h.runs.(interface {
		RecordInvite(context.Context, runhost.Invite) error
	}); ok {
		recordRunInvite = func(ctx context.Context, actor corecharacter.Character, roomID string, readLog func(context.Context) ([]placelog.Entry, error)) error {
			lobby, err := readLog(ctx)
			if err != nil {
				return err
			}
			return r.RecordInvite(ctx, runhost.Invite{
				PlayerID: actor.PlayerID, ActorID: actor.ID, RunID: roomID, Lobby: lobby,
			})
		}
	}
	admit := func(kind string, denied error) placelog.InviteAdmission {
		return func(ctx context.Context, playerID, characterID, roomID string) error {
			current, err := h.playerContext.Query(ctx, characterID, playerID)
			if err != nil {
				return err
			}
			if room, ok := activityFact(current, kind); !ok || room.ID != roomID {
				return denied
			}
			return nil
		}
	}
	svc, err := placelog.NewSpeechService(placelog.SpeechConfig{
		Log:          h.placeLog,
		Members:      h.placeMembers,
		Speakers:     testSpeakerLookup{chars: h.characters},
		Names:        names,
		CasinoRenew:  casinoRenew,
		WaitingRooms: waiting,
		RunSpeak:     runSpeak,
		RecordWaitingRoomScene: func(context.Context, corecharacter.Character, string, func(context.Context) ([]placelog.Entry, error)) error {
			return nil
		},
		Invites: map[placelog.InviteKind]placelog.InviteRoute{
			placelog.InviteParty: {
				Lobby: placelog.QuestLobbyPlace,
				Admit: admit("party", party.ErrCharacterNotInParty),
			},
			placelog.InvitePvP: {
				Lobby: placelog.QuestLobbyPlace,
				Admit: admit("pvp", pvp.ErrCharacterNotInRoom),
			},
			placelog.InviteGvG: {
				Lobby: placelog.QuestLobbyPlace,
				Admit: admit("gvg", gvg.ErrCharacterNotInRoom),
			},
			placelog.InviteRun: {
				Lobby:  placelog.QuestLobbyPlace,
				Admit:  admit("adventure", runhost.ErrNotParticipant),
				Record: recordRunInvite,
			},
			placelog.InviteCasino: {
				Lobby: placelog.CasinoLobbyPlace,
				Admit: admit("casino", casino.ErrMemberNotFound),
			},
		},
	})
	if err != nil {
		panic(err)
	}
	return svc
}

type idleStages struct{ QuestStageLister }

func (idleStages) AvailableStages(corecharacter.Character) []adventure.Stage { return nil }
func (idleStages) FindByID(string) (adventure.Stage, error) {
	return adventure.Stage{}, adventure.ErrStageNotFound
}

type idleReplay struct{ ReplayArchive }
