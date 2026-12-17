package http

import (
	"errors"
	"io/fs"
	"net/netip"
	"time"

	"github.com/witchcraze/party2re/internal/logging"
	"github.com/witchcraze/party2re/internal/playercontext"
	"github.com/witchcraze/party2re/internal/runhost"
)

// Handler holds all HTTP handlers for the game API.
type Handler struct {
	playerContext  *playercontext.Service
	statusHeader   StatusHeaderReader
	sceneAdapters  map[string]sceneAdapter
	placeLog       PlaceLog
	placeMembers   PlaceMembers
	characterNames CharacterNameLookup
	actionCommands map[string]actionCommand
	players        PlayerService
	characters     CharacterService
	activity       ActivityRecorder
	presence       PresenceService
	population     RegistrationPopulation
	retention      time.Duration
	shareCards     ShareCardReader
	webClient      fs.FS
	publicBaseURL  string
	adventures     AdventureService
	recordEntry    AdventureRecordService
	homeImages     HomeImageService
	shops          ShopService
	medals         MedalService
	helpers        HelperService
	rescues        RescueService
	notifications  NotificationService
	homes          HomeService
	rankings       RankingService
	jobs           JobService
	customSkills   CustomSkillService
	chapel         ChapelService
	exile          ExileService
	collections    *collectionReader
	depot          DepotService
	lottery        LotteryService
	casino         CasinoService
	challenges     ChallengeService
	dungeons       DungeonService
	pvp            PvPService
	gvg            GvGService
	guild          GuildService
	eventplaza     EventPlazaService
	secretshop     SecretShopService
	tavern         TavernService
	alchemy        AlchemyService
	plantation     PlantationService
	blackmarket    BlackMarketService
	fleamarket     FleaMarketService
	gemstore       GemStoreService
	stores         StoreService
	oracle         OracleShopService
	god            GodService
	monster        MonsterService
	contest        ContestService
	parties        PartyService
	questStages    QuestStageLister
	questRuns      []QuestRunKind
	sealingRooms   SealingRoomService
	runs           RunService
	// spectatedRooms serves ＠けんがく (WithSpectating).
	spectatedRooms runhost.Spectating
	altar          AltarService
	bank           BankService
	blacksmith     BlacksmithService
	replay         ReplayArchive
	lobbyScenes    LobbySceneRecorder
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

// NewHandler constructs an HTTP Handler with the required application services.
func NewHandler(
	players PlayerService,
	characters CharacterService,
	adventures AdventureService,
	shops ShopService,
	opts ...Option,
) (*Handler, error) {
	if players == nil {
		return nil, errors.New("player service is nil")
	}
	if characters == nil {
		return nil, errors.New("character service is nil")
	}
	if adventures == nil {
		return nil, errors.New("adventure service is nil")
	}
	if shops == nil {
		return nil, errors.New("shop service is nil")
	}
	h := &Handler{
		players:        players,
		characters:     characters,
		adventures:     adventures,
		shops:          shops,
		allowedOrigins: make(map[string]struct{}),
		logger:         logging.Nop(),
	}
	for _, opt := range append([]Option{shopCommands(), homeProfileCommand(characters), namingCommands(characters)}, opts...) {
		if opt != nil {
			opt(h)
		}
	}
	h.registerSpeech()
	h.registerPresenceRefresh()
	h.registerScreenshot()
	h.wireRecoveredLeaveHooks()
	return h, nil
}
