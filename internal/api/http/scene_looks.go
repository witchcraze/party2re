package http

// facilityLook is a facility's pictures by asset ID: its $bgimg and its character.
type facilityLook struct{ background, npc string }

// facilityLooks follows each place's $bgimg, which is not always the one named
// after it: the blacksmith has the alchemist's, and the towns have stages'. The
// original's own data for the characters is lost, so their pictures are chosen to
// fit how they speak. A place without an entry has no picture (lib/sleep.cgi:13);
// homes, guild rooms and stores show their owner's wallpaper.
var facilityLooks = map[string]facilityLook{
	"town":        {"bg_park", "chr_006"},
	"alchemy":     {"bg_alchemy", "chr_010"},
	"altar":       {"bg_reborn", "chr_062"},
	"auction":     {"bg_auction", "chr_034"},
	"bank":        {"bg_bank", "chr_027"},
	"blackmarket": {"bg_black_market", "chr_025"},
	"blacksmith":  {"bg_alchemy", "chr_005"},
	"casino":      {"bg_casino", "chr_060"},
	"chapel":      {"bg_chapel", "chr_017"},
	"contest":     {"bg_photo", "chr_018"},
	"depot":       {"bg_depot", "chr_037"},
	"eventplaza":  {"bg_event", "chr_024"},
	"exile":       {"bg_exile", "chr_015"},
	"farm":        {"bg_farm", "chr_013"},
	"fleamarket":  {"bg_free", "chr_008"},
	"gemstore":    {"bg_gem_store", "chr_035"},
	"god":         {"bg_god", "chr_052"},
	"helper":      {"bg_helper", "chr_026"},
	"job":         {"bg_job_change", "chr_016"},
	"join_guild":  {"bg_join_guild", "chr_012"},
	"lottery":     {"bg_lot", "mon_002"}, // the ticket seller calls him a slime
	"medal":       {"bg_medal", "chr_002"},
	"naming_hall": {"bg_name_change", "chr_061"},
	"oracle":      {"bg_goods", "chr_021"},
	"plantation":  {"bg_plantation", "chr_036"},
	"quest":       {background: "bg_quest"},
	"secretshop":  {"bg_item", "chr_019"},
	"takarakuji":  {"bg_takarakuzi", "mon_012"},
	"tavern":      {"bg_bar", "chr_009"},
	"u_god":       {"bg_u_god", "chr_052"},
	"wishingwell": {"bg_sp_change", "chr_011"},

	"shop_weapon":    {"bg_weapon", "chr_005"},
	"shop_armor":     {"bg_armor", "chr_020"},
	"shop_item":      {"bg_item", "chr_004"},
	"shop_accessory": {"bg_accessory", "chr_001"},

	"town1": {background: "bg_stage8"},
	"town2": {background: "bg_park"},
	"town3": {background: "bg_stage16"},
	"town4": {background: "bg_quest"},
}
