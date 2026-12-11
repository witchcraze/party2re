package guild

import (
	"context"
	"time"

	corecharacter "github.com/witchcraze/party2re/internal/core/character"
)

// GuildReader defines read and pessimistic row locking operations on guilds, memberships, and fee-paying characters.
type GuildReader interface {
	GetGuild(ctx context.Context, guildID string) (Guild, []Member, error)
	GetGuildForUpdate(ctx context.Context, guildID string) (Guild, []Member, error)
	GetGuildByCharacter(ctx context.Context, characterID string) (Guild, Member, error)
	ListGuilds(ctx context.Context, offset, limit int) ([]Guild, error)
	IsColorTaken(ctx context.Context, color string, excludeGuildID string) (bool, error)
	ListInactiveGuilds(ctx context.Context, cutoff time.Time, limit int) ([]Guild, error)
	LockCharacterForUpdate(ctx context.Context, characterID string) error
	ListDecorations(ctx context.Context, guildID string) ([]Decoration, error)
	GetListing(ctx context.Context) (Listing, error)
}

// GuildMemberWriter defines mutation operations on guild memberships and role titles.
type GuildMemberWriter interface {
	AddMember(ctx context.Context, member Member) (Member, error)
	RemoveMember(ctx context.Context, guildID string, characterID string) error
	TransferLeadership(ctx context.Context, guildID string, oldLeaderCharID string, newLeaderCharID string) error
	AssignCustomRole(ctx context.Context, guildID string, targetCharID string, title string) error
	ApproveMember(ctx context.Context, guildID string, characterID string, title string) error
}

// GuildStateWriter defines mutation operations on guild entities, customization, and points.
type GuildStateWriter interface {
	CreateGuild(ctx context.Context, g Guild, creator Member, fee int) (Guild, Member, corecharacter.Character, error)
	UpdateNotice(ctx context.Context, guildID string, notice string) error
	UpdateColor(ctx context.Context, guildID string, color string) error
	AddPoints(ctx context.Context, guildID string, points int64) error
	AddGuildPoints(ctx context.Context, characterID string, points int) error
	UpdateBgimg(ctx context.Context, guildID string, bgimg string) error
	UpdateWallpaper(ctx context.Context, guildID string, wallpaper string, fee int, leaderID string) (corecharacter.Character, error)
	UpdateMark(ctx context.Context, guildID string, mark string, fee int, leaderID string) (corecharacter.Character, error)
	TouchActive(ctx context.Context, guildID string) error
	DisbandGuild(ctx context.Context, guildID string) error
}

// GuildPointsWriter defines point decay and batch point manipulation on guilds.
type GuildPointsWriter interface {
	// DecayGuildPoints atomically decays points and publishes the listing once per scheduled JST date. Manual runs pass an empty date.
	DecayGuildPoints(ctx context.Context, factor float64, scheduledDate string) error
}

// GuildWriter composes member, guild state, and points mutation interfaces.
type GuildWriter interface {
	GuildMemberWriter
	GuildStateWriter
	GuildPointsWriter
	AddDecoration(ctx context.Context, guildID string, decoration Decoration) error
}

// Repository composes read and write operations for guild persistence.
type Repository interface {
	GuildReader
	GuildWriter
}
