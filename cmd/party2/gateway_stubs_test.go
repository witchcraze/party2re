package main

import (
	"context"
	"maps"
	"slices"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	apihttp "github.com/witchcraze/party2re/internal/api/http"
	"github.com/witchcraze/party2re/internal/assets"
	"github.com/witchcraze/party2re/internal/character"
	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	"github.com/witchcraze/party2re/internal/core/item"
	corejob "github.com/witchcraze/party2re/internal/core/job"
	"github.com/witchcraze/party2re/internal/maintenance"
	"github.com/witchcraze/party2re/internal/placelog"
	"github.com/witchcraze/party2re/internal/playercontext"
	"github.com/witchcraze/party2re/internal/ratelimit"
	"github.com/witchcraze/party2re/internal/runhost"
	"github.com/witchcraze/party2re/internal/testutil/contexttest"
	"github.com/witchcraze/party2re/internal/theme"
)

// gatewayStubs supplies every service the Gateway requires, by Handler field.
// Those a request passes through are idle; the others panic when used.
func gatewayStubs() map[string]apihttp.Option {
	return map[string]apihttp.Option{
		"limiter":        apihttp.WithRateLimiter(unlimited{}),
		"webClient":      apihttp.WithWebClient(fstest.MapFS{}),
		"assets":         apihttp.WithAssets(&assets.Library{}),
		"placeLog":       apihttp.WithPlaceLog(idlePlaceLog{}),
		"speech":         apihttp.WithSpeech(struct{ apihttp.SpeechService }{}),
		"placeMembers":   apihttp.WithPlaceMembers(idlePlaceMembers{}),
		"appearances":    apihttp.WithAppearances(idlePlaceMembers{}),
		"playerContext":  apihttp.WithPlayerContext(contexttest.NewService(nil, nil, inTown())),
		"statusHeader":   apihttp.WithStatusHeader(idleStatusHeader{}),
		"activity":       apihttp.WithActivity(idleActivity{}),
		"presence":       apihttp.WithPresence(struct{ apihttp.PresenceService }{}),
		"population":     apihttp.WithRegistration(struct{ apihttp.RegistrationPopulation }{}, 0),
		"helpers":        apihttp.WithHelper(struct{ apihttp.HelperService }{}),
		"rescues":        apihttp.WithRescue(struct{ apihttp.RescueService }{}),
		"exile":          apihttp.WithExile(struct{ apihttp.ExileService }{}),
		"medals":         apihttp.WithMedal(struct{ apihttp.MedalService }{}),
		"rankings":       apihttp.WithRanking(struct{ apihttp.RankingService }{}),
		"jobs":           apihttp.WithJob(idleJobs{}),
		"chapel":         apihttp.WithChapel(struct{ apihttp.ChapelService }{}),
		"collections":    apihttp.WithCollection(struct{ apihttp.CollectionService }{}, struct{ item.DefinitionProvider }{}),
		"depot":          apihttp.WithDepot(struct{ apihttp.DepotService }{}),
		"bank":           apihttp.WithBank(struct{ apihttp.BankService }{}),
		"lottery":        apihttp.WithLottery(struct{ apihttp.LotteryService }{}),
		"casino":         apihttp.WithCasino(idleCasino{}),
		"challenges":     apihttp.WithChallenge(struct{ apihttp.ChallengeService }{}),
		"dungeons":       apihttp.WithDungeon(struct{ apihttp.DungeonService }{}),
		"pvp":            apihttp.WithPvP(struct{ apihttp.PvPService }{}),
		"gvg":            apihttp.WithGvG(struct{ apihttp.GvGService }{}),
		"replay":         apihttp.WithReplay(struct{ apihttp.ReplayArchive }{}),
		"shareCards":     apihttp.WithShareCards(struct{ apihttp.ShareCardReader }{}, ""),
		"inspector":      apihttp.WithPlayerInspect(struct{ apihttp.PlayerInspector }{}),
		"notifications":  apihttp.WithNotification(struct{ apihttp.NotificationService }{}),
		"homes":          apihttp.WithHome(idleHomes{}),
		"customSkills":   apihttp.WithCustomSkill(struct{ apihttp.CustomSkillService }{}),
		"homeImages":     apihttp.WithHomeImage(struct{ apihttp.HomeImageService }{}),
		"themes":         apihttp.WithThemes(theme.NewService(nil, false, nil)),
		"eventplaza":     apihttp.WithEventPlaza(struct{ apihttp.EventPlazaService }{}),
		"secretshop":     apihttp.WithSecretShop(struct{ apihttp.SecretShopService }{}),
		"tavern":         apihttp.WithTavern(struct{ apihttp.TavernService }{}),
		"alchemy":        apihttp.WithAlchemy(struct{ apihttp.AlchemyService }{}),
		"plantation":     apihttp.WithPlantation(struct{ apihttp.PlantationService }{}),
		"blackmarket":    apihttp.WithBlackMarket(struct{ apihttp.BlackMarketService }{}),
		"fleamarket":     apihttp.WithFleaMarket(struct{ apihttp.FleaMarketService }{}),
		"gemstore":       apihttp.WithGemStore(struct{ apihttp.GemStoreService }{}),
		"stores":         apihttp.WithStore(struct{ apihttp.StoreService }{}),
		"oracle":         apihttp.WithOracleShop(struct{ apihttp.OracleShopService }{}),
		"god":            apihttp.WithGod(struct{ apihttp.GodService }{}),
		"monster":        apihttp.WithMonster(struct{ apihttp.MonsterService }{}),
		"contest":        apihttp.WithContest(struct{ apihttp.ContestService }{}),
		"guild":          apihttp.WithGuild(struct{ apihttp.GuildService }{}),
		"parties":        apihttp.WithParty(struct{ apihttp.PartyService }{}),
		"questStages":    apihttp.WithQuestStages(struct{ apihttp.QuestStageLister }{}),
		"normalRuns":     apihttp.WithNormalRuns(struct{ apihttp.NormalRunService }{}),
		"runs":           apihttp.WithRunHosts(runhost.Hosts{}),
		"sealingRooms":   apihttp.WithSealingRooms(struct{ apihttp.SealingRoomService }{}),
		"spectatedRooms": apihttp.WithSpectating(struct{ runhost.Spectating }{}),
		"pvpRuns":        apihttp.WithPvPRuns(struct{ apihttp.MatchRunService }{}),
		"gvgRuns":        apihttp.WithGvGRuns(struct{ apihttp.MatchRunService }{}),
		"altar":          apihttp.WithAltar(struct{ apihttp.AltarService }{}),
		"wishingWell":    apihttp.WithWishingWell(struct{ apihttp.WishingWellService }{}),
		"blacksmith":     apihttp.WithBlacksmith(struct{ apihttp.BlacksmithService }{}),
		"maintenance":    apihttp.WithMaintenance(idleMaintenance{}),
	}
}

// newStubGateway builds a Gateway around the services a test replaces.
func newStubGateway(t *testing.T, players apihttp.PlayerService, characters apihttp.CharacterService, services map[string]apihttp.Option) *apihttp.Handler {
	t.Helper()
	stubs := gatewayStubs()
	maps.Copy(stubs, services)
	h, err := buildStubGateway(players, characters, stubs)
	if err != nil {
		t.Fatal(err)
	}
	return h
}

func buildStubGateway(players apihttp.PlayerService, characters apihttp.CharacterService, services map[string]apihttp.Option) (*apihttp.Handler, error) {
	return apihttp.NewHandler(players, characters, struct{ apihttp.AdventureService }{}, struct{ apihttp.ShopService }{}, slices.Collect(maps.Values(services))...)
}

func TestGatewayRequiresEveryService(t *testing.T) {
	players, characters := depotGatewayPlayer{}, gvgGatewayChars{}
	newStubGateway(t, players, characters, nil)
	for name := range gatewayStubs() {
		services := gatewayStubs()
		delete(services, name)
		_, err := buildStubGateway(players, characters, services)
		if err == nil || !slices.Contains(strings.FieldsFunc(err.Error(), func(r rune) bool { return r == ' ' || r == ',' }), name) {
			t.Errorf("without %s: %v", name, err)
		}
	}
	// Their options also bind replay methods, which must not run on a nil service.
	for name, option := range map[string]apihttp.Option{
		"normalRuns": apihttp.WithNormalRuns(nil), "challenges": apihttp.WithChallenge(nil), "dungeons": apihttp.WithDungeon(nil),
		"pvpRuns": apihttp.WithPvPRuns(nil), "gvgRuns": apihttp.WithGvGRuns(nil),
	} {
		services := gatewayStubs()
		services[name] = option
		if _, err := buildStubGateway(players, characters, services); err == nil || !strings.HasSuffix(err.Error(), ": "+name) {
			t.Errorf("nil %s: %v", name, err)
		}
	}
}

type unlimited struct{}

func (unlimited) Allow(context.Context, string, int64, time.Duration) (ratelimit.Result, error) {
	return ratelimit.Result{Allowed: true}, nil
}

// inTown is a navigation option for a character standing in town.
func inTown() func(*playercontext.Service) {
	return playercontext.WithNavigation(townSelection{}, playercontext.SceneDefinition{ID: "town"})
}

type townSelection struct {
	playercontext.NavigationRepository
}

func (townSelection) Load(context.Context, string) (playercontext.Selection, error) {
	return playercontext.Selection{Destination: "town"}, nil
}

type idlePlaceLog struct{}

func (idlePlaceLog) Read(context.Context, placelog.Place, string) ([]placelog.Entry, error) {
	return nil, nil
}
func (idlePlaceLog) Append(context.Context, placelog.Place, ...placelog.Entry) error { return nil }

type idlePlaceMembers struct{}

func (idlePlaceMembers) Refresh(context.Context, placelog.Place, placelog.Member, time.Time) error {
	return nil
}
func (idlePlaceMembers) Read(context.Context, placelog.Place, time.Time) ([]placelog.Member, error) {
	return nil, nil
}

type idleStatusHeader struct{}

func (idleStatusHeader) StatusHeader(_ context.Context, c corecharacter.Character) (character.StatusHeader, error) {
	return character.NewStatusHeader(c, character.HeldItems{}, nil), nil
}

type idleActivity struct{}

func (idleActivity) Begin(ctx context.Context, _ string) context.Context { return ctx }
func (idleActivity) Save(context.Context, string) error                  { return nil }

type idleJobs struct{ apihttp.JobService }

func (idleJobs) ListDefinitions() []corejob.Definition { return nil }

type idleCasino struct{ apihttp.CasinoService }

type idleHomes struct{ apihttp.HomeService }

type idleMaintenance struct{ apihttp.MaintenanceService }

func (idleMaintenance) GetStatus(context.Context) (maintenance.Status, error) {
	return maintenance.Status{}, nil
}

func (idlePlaceMembers) GetActiveAppearance(context.Context, string) (string, error) { return "", nil }
func (idlePlaceMembers) GetActiveAppearances(context.Context, []string) (map[string]string, error) {
	return nil, nil
}
