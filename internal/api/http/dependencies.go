package http

import (
	"fmt"
	"io/fs"
	"net/netip"
	"reflect"
	"strings"

	"github.com/witchcraze/party2re/internal/assets"
	"github.com/witchcraze/party2re/internal/battle"
	"github.com/witchcraze/party2re/internal/core/item"
	"github.com/witchcraze/party2re/internal/logging"
	"github.com/witchcraze/party2re/internal/playercontext"
	"github.com/witchcraze/party2re/internal/runhost"
)

// Handler holds all HTTP handlers for the game API.
type Handler struct {
	playerContext   *playercontext.Service
	statusHeader    StatusHeaderReader
	sceneAdapters   map[string]sceneAdapter
	placeLog        PlaceLog
	placeMembers    PlaceMembers
	appearances     battle.AppearanceProvider
	speech          SpeechService
	actionCommands  map[string]actionCommand
	players         PlayerService
	characters      CharacterService
	activity        ActivityRecorder
	presence        PresenceService
	population      RegistrationPopulation
	retentionDays   int64
	shareCards      ShareCardReader
	webClient       fs.FS
	assets          *assets.Library
	publicBaseURL   string
	adventures      AdventureService
	homeImages      HomeImageService
	themes          ThemeService
	shops           ShopService
	medals          MedalService
	helpers         HelperService
	rescues         RescueService
	notifications   NotificationService
	homes           HomeService
	rankings        RankingService
	jobs            JobService
	customSkills    CustomSkillService
	chapel          ChapelService
	exile           ExileService
	collections     CollectionService
	collectionItems item.DefinitionProvider
	wishingWell     WishingWellService
	inspector       PlayerInspector
	depot           DepotService
	lottery         LotteryService
	casino          CasinoService
	challenges      ChallengeService
	dungeons        DungeonService
	pvp             PvPService
	gvg             GvGService
	guild           GuildService
	eventplaza      EventPlazaService
	secretshop      SecretShopService
	tavern          TavernService
	alchemy         AlchemyService
	plantation      PlantationService
	blackmarket     BlackMarketService
	fleamarket      FleaMarketService
	gemstore        GemStoreService
	stores          StoreService
	oracle          OracleShopService
	god             GodService
	monster         MonsterService
	contest         ContestService
	parties         PartyService
	questStages     QuestStageLister
	sealingRooms    SealingRoomService
	runs            RunService
	normalRuns      NormalRunService
	pvpRuns         MatchRunService
	gvgRuns         MatchRunService
	// spectatedRooms serves ＠けんがく (WithSpectating).
	spectatedRooms runhost.Spectating
	altar          AltarService
	bank           BankService
	blacksmith     BlacksmithService
	replay         ReplayArchive
	maintenance    MaintenanceService
	limiter        RateLimiter
	rateLimitCfg   RateLimitConfig
	allowedOrigins map[string]struct{}
	trustedProxies []netip.Prefix
	adminAPIKey    string
	logger         logging.Logger
}

// Option configures optional parameters for the Handler.
type Option func(*Handler)

// NewHandler constructs an HTTP Handler. Every service of Handler is required:
// construction fails and names those that no argument or option supplied.
func NewHandler(
	players PlayerService,
	characters CharacterService,
	adventures AdventureService,
	shops ShopService,
	opts ...Option,
) (*Handler, error) {
	h := newHandler(players, characters, adventures, shops, opts...)
	if missing := h.missingServices(); len(missing) > 0 {
		return nil, fmt.Errorf("http handler requires services: %s", strings.Join(missing, ", "))
	}
	h.connect()
	for _, def := range playercontext.DefaultCatalog {
		if _, ok := h.actionCommands[def.ID]; !ok {
			return nil, fmt.Errorf("http handler has no command for action %q", def.ID)
		}
	}
	return h, nil
}

func newHandler(players PlayerService, characters CharacterService, adventures AdventureService, shops ShopService, opts ...Option) *Handler {
	h := &Handler{
		players:        players,
		characters:     characters,
		adventures:     adventures,
		shops:          shops,
		actionCommands: make(map[string]actionCommand),
		allowedOrigins: make(map[string]struct{}),
		logger:         logging.Nop(),
	}
	for _, opt := range append([]Option{shopCommands(), homeProfileCommand(characters), namingCommands(characters)}, opts...) {
		if opt != nil {
			opt(h)
		}
	}
	return h
}

// missingServices names the Handler's service fields left nil, including those
// holding a nil pointer.
func (h *Handler) missingServices() []string {
	var missing []string
	v := reflect.ValueOf(h).Elem()
	for i := range v.NumField() {
		f := v.Field(i)
		if f.Kind() == reflect.Interface {
			f = f.Elem()
		}
		if !f.IsValid() || f.Kind() == reflect.Pointer && f.IsNil() {
			missing = append(missing, v.Type().Field(i).Name)
		}
	}
	return missing
}

// connect registers what needs the complete set of services.
func (h *Handler) connect() {
	h.registerNavigation(h.playerContext)
	h.registerHiddenEntries(h.playerContext)
	h.registerNPC()
	h.registerScenes(h.playerContext)
	h.registerSpeech()
	h.registerPresenceRefresh()
	h.registerScreenshot()
}
