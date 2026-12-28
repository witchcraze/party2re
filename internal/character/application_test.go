package character

import (
	"context"
	"errors"
	"maps"
	"slices"
	"strings"
	"testing"

	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	coreinventory "github.com/witchcraze/party2re/internal/core/inventory"
	corejob "github.com/witchcraze/party2re/internal/core/job"
	"github.com/witchcraze/party2re/internal/economy"
	"github.com/witchcraze/party2re/internal/testutil/txtest"
	"github.com/witchcraze/party2re/internal/validation"
)

type noopInvRepo struct{}

func (noopInvRepo) FindByCharacterIDForUpdate(_ context.Context, characterID string) (coreinventory.Inventory, error) {
	return coreinventory.Inventory{CharacterID: characterID}, nil
}

func (noopInvRepo) Save(_ context.Context, _ coreinventory.Inventory) error {
	return nil
}

func newTestEconomy(t *testing.T, repo *mockRepository, tx economy.TransactionProvider) *economy.Service {
	t.Helper()
	return txtest.NewEconomy(t, repo, noopInvRepo{}, tx)
}

type mockRepository struct {
	characters       map[string]corecharacter.Character
	profiles         map[string]Profile
	err              error
	getProfileErr    error
	saveProfileCalls int
	deletionLog      []string
}

func newMockRepository() *mockRepository {
	return &mockRepository{
		characters: make(map[string]corecharacter.Character),
		profiles:   make(map[string]Profile),
	}
}

func (*mockRepository) RecordFirstSave(context.Context, string) error { return nil }

func (r *mockRepository) Save(_ context.Context, value corecharacter.Character) error {
	if r.err != nil {
		return r.err
	}
	r.characters[value.ID] = value
	return nil
}

func (r *mockRepository) FindByID(_ context.Context, id string) (corecharacter.Character, error) {
	if r.err != nil {
		return corecharacter.Character{}, r.err
	}
	c, ok := r.characters[id]
	if !ok {
		return corecharacter.Character{}, ErrNotFound
	}
	return c, nil
}

func (r *mockRepository) FindByIDForUpdate(_ context.Context, id string) (corecharacter.Character, error) {
	return r.FindByID(context.Background(), id)
}

func (r *mockRepository) FindByName(_ context.Context, name string) (corecharacter.Character, error) {
	if r.err != nil {
		return corecharacter.Character{}, r.err
	}
	for _, c := range r.characters {
		if c.Name == name {
			return c, nil
		}
	}
	return corecharacter.Character{}, ErrNotFound
}

func (r *mockRepository) FindPresentationsByIDs(ctx context.Context, ids []string) (map[string]Presentation, error) {
	if r.err != nil {
		return nil, r.err
	}
	rows := make(map[string]Presentation, len(ids))
	for _, id := range ids {
		if c, ok := r.characters[id]; ok {
			p := r.profiles[id]
			rows[id] = Presentation{CharacterID: id, Color: c.Color, AvatarURL: p.AvatarURL, AuraEffect: p.AuraEffect}
		}
	}
	return rows, nil
}

func (r *mockRepository) FindByPlayerID(_ context.Context, playerID string) (corecharacter.Character, error) {
	if r.err != nil {
		return corecharacter.Character{}, r.err
	}
	for _, c := range r.characters {
		if c.PlayerID == playerID {
			return c, nil
		}
	}
	return corecharacter.Character{}, ErrNotFound
}

type foreignOwnerRepository struct {
	Repository
	char corecharacter.Character
}

func (r foreignOwnerRepository) FindByPlayerID(context.Context, string) (corecharacter.Character, error) {
	return r.char, nil
}

func (r *mockRepository) Update(_ context.Context, value corecharacter.Character) error {
	if r.err != nil {
		return r.err
	}
	r.characters[value.ID] = value
	return nil
}

func (r *mockRepository) GetProfile(ctx context.Context, characterID string) (Profile, error) {
	if err := ctx.Err(); err != nil {
		return Profile{}, err
	}
	if r.getProfileErr != nil {
		return Profile{}, r.getProfileErr
	}
	if r.err != nil {
		return Profile{}, r.err
	}
	p, ok := r.profiles[characterID]
	if !ok {
		return Profile{}, ErrNotFound
	}
	return p, nil
}

func (r *mockRepository) SaveProfile(_ context.Context, profile Profile) error {
	r.saveProfileCalls++
	if r.err != nil {
		return r.err
	}
	r.profiles[profile.CharacterID] = profile
	return nil
}

func (r *mockRepository) DeleteSharedRows(_ context.Context, id string) error {
	r.deletionLog = append(r.deletionLog, "shared:"+id)
	return r.err
}

func (r *mockRepository) LockDeletionLetters(_ context.Context, ids ...string) error {
	r.deletionLog = append(r.deletionLog, "letters:"+strings.Join(ids, ","))
	return r.err
}

func (r *mockRepository) DeleteIf(ctx context.Context, id string, confirm func(context.Context) error) error {
	if confirm != nil {
		if err := confirm(ctx); err != nil {
			return err
		}
	}
	r.deletionLog = append(r.deletionLog, "delete:"+id)
	if r.err != nil {
		return r.err
	}
	if _, ok := r.characters[id]; !ok {
		return ErrNotFound
	}
	delete(r.characters, id)
	delete(r.profiles, id)
	return nil
}

type mockGuildChecker struct {
	inGuild bool
	err     error
}

func (m *mockGuildChecker) IsInGuild(_ context.Context, _ string) (bool, error) {
	return m.inGuild, m.err
}

type mockFleaChecker struct {
	hasListings bool
	err         error
}

func (m *mockFleaChecker) HasActiveListings(_ context.Context, _ string) (bool, error) {
	return m.hasListings, m.err
}

type mockNewsPublisher struct {
	published []string
	err       error
}

func (m *mockNewsPublisher) PublishNews(_ context.Context, _, line string) error {
	m.published = append(m.published, line)
	return m.err
}

func TestService_CreateAndGet(t *testing.T) {
	repo := newMockRepository()
	service, err := NewService(repo, WithStubs, WithTransactionProvider(txtest.Passthrough{}), WithTransactionRunner(txtest.UnusedRunner{}))
	if err != nil {
		t.Fatal(err)
	}

	// 1. Missing or invalid job/gender rejection via CreateWithOptions
	if _, err := service.CreateWithOptions(context.Background(), "player-1", "Hero", CreationOptions{}); err == nil {
		t.Fatal("expected error when creating character with missing job and gender, got nil")
	}
	if _, err := service.CreateWithOptions(context.Background(), "player-1", "Hero", CreationOptions{JobID: "starter", Gender: "m"}); err == nil {
		t.Fatal("expected error when creating character with fictional starter job, got nil")
	}
	if _, err := service.CreateWithOptions(context.Background(), "player-1", "Hero", CreationOptions{JobID: "job-01", Gender: "unspecified"}); err == nil {
		t.Fatal("expected error when creating character with fictional unspecified gender, got nil")
	}

	// 2. Successful creation via Create using authentic defaults (job-01, m)
	defaultChar, err := service.Create(context.Background(), "player-default", "DefHero")
	if err != nil {
		t.Fatalf("Create() error = %v", err)
	}
	if defaultChar.JobID != "job-01" || defaultChar.Gender != "m" {
		t.Fatalf("expected job-01 and m, got %+v", defaultChar)
	}

	// 2. Successful creation with valid starter job and gender
	char, err := service.CreateWithOptions(context.Background(), "player-1", "Hero", CreationOptions{
		JobID:  "job-01",
		Gender: "m",
	})
	if err != nil {
		t.Fatalf("CreateWithOptions() error = %v", err)
	}
	if char.Name != "Hero" || char.PlayerID != "player-1" || char.JobID != "job-01" || char.Gender != "m" {
		t.Fatalf("unexpected char: %+v", char)
	}

	// 3. Name boundary validation on creation (0, 1, 8, 9 runes, ASCII & Japanese, whitespace, prohibited chars)
	validCreateNames := []string{
		"A",
		"あ",
		"12345678",
		"あいうえおかきく",
		"Hero\\1",
		"Hero/1",
	}
	for _, n := range validCreateNames {
		c, err := service.CreateWithOptions(context.Background(), "player-valid", n, CreationOptions{JobID: "job-01", Gender: "m"})
		if err != nil {
			t.Errorf("CreateWithOptions() with valid name %q unexpected error = %v", n, err)
		}
		if c.Name != n {
			t.Errorf("CreateWithOptions() name = %q, want %q", c.Name, n)
		}
	}

	strippedChar, err := service.CreateWithOptions(context.Background(), "player-strip", "He\u0301ro\n", CreationOptions{JobID: "job-01", Gender: "m"})
	if err != nil || strippedChar.Name != "Hero" {
		t.Errorf("CreateWithOptions() decode_pt strip = %q, %v; want %q, nil", strippedChar.Name, err, "Hero")
	}

	invalidCreateNames := []string{
		"",
		"123456789",
		"あいうえおかきくけ",
		"   ",
		" Hero",
		"Hero ",
		" Hero ",
		"　Hero",
		"Hero　",
		"Hero Bob",
		"アリ　ボブ",
		"Hero,1",
		"@Hero",
		"＠Hero",
		"Hero;1",
		"Hero\"1",
		"Hero'1",
		"Hero&1",
		"<Hero>",
		"0", // False in Perl (new_entry.cgi:106)
	}
	for _, n := range invalidCreateNames {
		if _, err := service.CreateWithOptions(context.Background(), "player-inv", n, CreationOptions{JobID: "job-01", Gender: "m"}); !errors.Is(err, ErrInvalidName) {
			t.Errorf("CreateWithOptions() with invalid name %q expected ErrInvalidName, got %v", n, err)
		}
	}

	fetched, err := service.Get(context.Background(), char.ID)
	if err != nil {
		t.Fatalf("Get() error = %v", err)
	}
	if fetched.ID != char.ID {
		t.Fatalf("fetched ID mismatch: %s != %s", fetched.ID, char.ID)
	}

	owned, err := service.GetForPlayer(context.Background(), "player-1")
	if err != nil || owned.ID != char.ID {
		t.Fatalf("GetForPlayer() = (%+v, %v), want %s", owned, err, char.ID)
	}
	if _, err := service.GetForPlayer(context.Background(), "   "); !errors.Is(err, ErrInvalidPlayer) {
		t.Fatalf("GetForPlayer(blank) = %v, want ErrInvalidPlayer", err)
	}
	if _, err := service.GetForPlayer(context.Background(), "missing-player"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("GetForPlayer(missing) = %v, want ErrNotFound", err)
	}
	foreignSvc, err := NewService(foreignOwnerRepository{Repository: repo, char: char}, WithStubs, WithTransactionProvider(txtest.Passthrough{}), WithTransactionRunner(txtest.UnusedRunner{}))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := foreignSvc.GetForPlayer(context.Background(), "player-other"); !errors.Is(err, ErrForbidden) {
		t.Fatalf("GetForPlayer(foreign) = %v, want ErrForbidden", err)
	}
	if _, err := foreignSvc.DeleteByPlayerID(context.Background(), "player-other", nil); !errors.Is(err, ErrForbidden) {
		t.Fatalf("DeleteByPlayerID(foreign) = %v, want ErrForbidden", err)
	}
	repo.err = errors.New("storage down")
	if _, err := service.GetForPlayer(context.Background(), "player-1"); !errors.Is(err, repo.err) {
		t.Fatalf("GetForPlayer(storage err) = %v, want %v", err, repo.err)
	}
	repo.err = nil
}

func TestService_ChangeName(t *testing.T) {
	repo := newMockRepository()
	news := &mockNewsPublisher{}
	guildChecker := &mockGuildChecker{}
	fleaChecker := &mockFleaChecker{}
	inExile := false

	service, err := NewService(repo, WithStubs,
		WithNewsPublisher(news.PublishNews),
		WithGuildChecker(guildChecker),
		WithFleaMarketChecker(fleaChecker),
		WithExileChecker(exileCheckerFunc(func(context.Context, string) (bool, error) { return inExile, nil })),
		WithTransactionProvider(txtest.Passthrough{}),
		WithTransactionRunner(newTestEconomy(t, repo, txtest.Passthrough{})),
	)
	if err != nil {
		t.Fatal(err)
	}

	// 1. Setup rich character
	char, _ := service.CreateWithOptions(context.Background(), "player-1", "OldHero", CreationOptions{JobID: "job-01", Gender: "m"})
	char.Money = 600000
	_ = repo.Update(context.Background(), char)

	// 2. Successful name change
	news.published = nil
	renamed, err := service.ChangeName(context.Background(), char.ID, "NewHero")
	if err != nil {
		t.Fatalf("ChangeName() failed: %v", err)
	}
	if renamed.Name != "NewHero" {
		t.Fatalf("expected name NewHero, got %s", renamed.Name)
	}
	if renamed.Money != 100000 {
		t.Fatalf("expected remaining money 100000, got %d", renamed.Money)
	}
	if want := []string{"冒険者 OldHero が新しい名『NewHero』を授かりました"}; !slices.Equal(news.published, want) {
		t.Fatalf("news = %q, want %q", news.published, want)
	}
	news.err = errors.New("news unavailable")
	renamed.Money = 600000
	_ = repo.Update(context.Background(), renamed)
	if _, err := service.ChangeName(context.Background(), char.ID, "FailHero"); !errors.Is(err, news.err) {
		t.Fatalf("news failure must fail the rename, got %v", err)
	}
	news.err = nil
	renamed.Money = 100000
	_ = repo.Update(context.Background(), renamed)

	// 3. Same name rejection
	if _, err := service.ChangeName(context.Background(), char.ID, "NewHero"); !errors.Is(err, ErrSameName) {
		t.Fatalf("expected ErrSameName, got %v", err)
	}

	// 4. Insufficient gold (< 500,000 G)
	renamed.Money = 499999
	_ = repo.Update(context.Background(), renamed)
	if _, err := service.ChangeName(context.Background(), char.ID, "AnothHro"); !errors.Is(err, ErrInsufficientGold) {
		t.Fatalf("expected ErrInsufficientGold, got %v", err)
	}

	// 5. Reset gold & test taken name
	renamed.Money = 600000
	_ = repo.Update(context.Background(), renamed)
	_, _ = service.CreateWithOptions(context.Background(), "player-2", "TaknHero", CreationOptions{JobID: "job-01", Gender: "m"})
	if _, err := service.ChangeName(context.Background(), char.ID, "TaknHero"); !errors.Is(err, ErrNameAlreadyTaken) {
		t.Fatalf("expected ErrNameAlreadyTaken, got %v", err)
	}

	// 6. Guild membership block
	guildChecker.inGuild = true
	if _, err := service.ChangeName(context.Background(), char.ID, "ValName"); !errors.Is(err, ErrInGuildDisallowed) {
		t.Fatalf("expected ErrInGuildDisallowed, got %v", err)
	}
	guildChecker.inGuild = false

	// 7. Active flea market listing block
	fleaChecker.hasListings = true
	if _, err := service.ChangeName(context.Background(), char.ID, "ValName"); !errors.Is(err, ErrActiveMarketDisallowed) {
		t.Fatalf("expected ErrActiveMarketDisallowed, got %v", err)
	}
	fleaChecker.hasListings = false

	// 7b. Exile vote involvement block (legacy is_join_exile)
	inExile = true
	if _, err := service.ChangeName(context.Background(), char.ID, "ValName"); !errors.Is(err, ErrExileInvolvedDisallowed) {
		t.Fatalf("expected ErrExileInvolvedDisallowed, got %v", err)
	}
	inExile = false

	// 8. Invalid name formats
	invalidNames := []string{
		"",
		"   ",
		"123456789",
		"あいうえおかきくけ",
		" Hero",
		"Hero ",
		"  Hero  ",
		"　Hero",
		"Hero　",
		"Hero\u3000Name",        // Japanese space
		"Hero Name",             // Space
		"Hero,Name",             // Comma
		"Hero;Name",             // Semicolon
		"Hero\"Name",            // Quote
		"Hero'Name",             // Single quote
		"Hero&Name",             // Ampersand
		"Hero<Name",             // Less than
		"Hero>Name",             // Greater than
		"Hero\\Name",            // Backslash
		"Hero/Name",             // Slash
		"Hero@Name",             // At
		"Hero＠Name",             // Fullwidth at
		strings.Repeat("A", 33), // Too long
		"0",                     // False in Perl
	}
	for _, inv := range invalidNames {
		if _, err := service.ChangeName(context.Background(), char.ID, inv); !errors.Is(err, ErrInvalidName) {
			t.Errorf("expected ErrInvalidName for %q, got %v", inv, err)
		}
	}

	// 9. Valid name boundary checks (1 and 8 runes, ASCII and Japanese)
	validRenameCases := []string{"A", "あ", "12345678", "あいうえおかきく"}
	for _, validName := range validRenameCases {
		renamed.Money = 600000
		_ = repo.Update(context.Background(), renamed)
		res, err := service.ChangeName(context.Background(), char.ID, validName)
		if err != nil {
			t.Errorf("ChangeName() to valid boundary %q failed: %v", validName, err)
		}
		if res.Name != validName {
			t.Errorf("ChangeName() result name = %q, want %q", res.Name, validName)
		}
		renamed = res
	}
}

func TestService_ChangeGender(t *testing.T) {
	repo := newMockRepository()
	service, _ := NewService(repo, WithStubs, WithTransactionProvider(txtest.Passthrough{}), WithTransactionRunner(newTestEconomy(t, repo, txtest.Passthrough{})))

	char, _ := service.CreateWithOptions(context.Background(), "player-1", "Hero", CreationOptions{
		JobID:  "job-01",
		Gender: "m",
	})
	char.Money = 20000
	_ = repo.Update(context.Background(), char)

	// 1. Successful change to female on gender-free job (job-01)
	updated, err := service.ChangeGender(context.Background(), char.ID, "f")
	if err != nil {
		t.Fatalf("ChangeGender() failed: %v", err)
	}
	if updated.Gender != "f" {
		t.Fatalf("expected gender f, got %s", updated.Gender)
	}
	if updated.Money != 10000 {
		t.Fatalf("expected money 10000, got %d", updated.Money)
	}

	// 2. Same gender rejection (f -> f)
	if _, err := service.ChangeGender(context.Background(), char.ID, "f"); !errors.Is(err, ErrSameGender) {
		t.Fatalf("expected ErrSameGender, got %v", err)
	}
	// Check money unchanged
	current, _ := repo.FindByID(context.Background(), char.ID)
	if current.Money != 10000 {
		t.Fatalf("expected money 10000 after ErrSameGender, got %d", current.Money)
	}

	// 3. Insufficient gold (< 10,000 G)
	updated.Money = 9999
	_ = repo.Update(context.Background(), updated)
	if _, err := service.ChangeGender(context.Background(), char.ID, "m"); !errors.Is(err, ErrInsufficientGold) {
		t.Fatalf("expected ErrInsufficientGold, got %v", err)
	}
	current, _ = repo.FindByID(context.Background(), char.ID)
	if current.Money != 9999 || current.Gender != "f" {
		t.Fatalf("expected money 9999 and gender f after ErrInsufficientGold, got money=%d gender=%s", current.Money, current.Gender)
	}

	// 4. Invalid gender
	updated.Money = 20000
	_ = repo.Update(context.Background(), updated)
	if _, err := service.ChangeGender(context.Background(), char.ID, "invalid-gender"); !errors.Is(err, ErrInvalidGender) {
		t.Fatalf("expected ErrInvalidGender, got %v", err)
	}
	current, _ = repo.FindByID(context.Background(), char.ID)
	if current.Money != 20000 || current.Gender != "f" {
		t.Fatalf("expected money 20000 and gender f after ErrInvalidGender, got money=%d gender=%s", current.Money, current.Gender)
	}

	// 5. Job gender restrictions: job-13 (吟遊詩人, male-only)
	job13Char, err := service.Create(context.Background(), "player-1", "Bard")
	if err != nil {
		t.Fatalf("failed to create Bard: %v", err)
	}
	job13Char.JobID = "job-13"
	job13Char.Gender = "m"
	job13Char.Money = 30000
	_ = repo.Update(context.Background(), job13Char)

	if _, err := service.ChangeGender(context.Background(), job13Char.ID, "f"); !errors.Is(err, ErrGenderIncompatibleWithJob) {
		t.Fatalf("expected ErrGenderIncompatibleWithJob for job-13 to f, got %v", err)
	}
	saved13, _ := repo.FindByID(context.Background(), job13Char.ID)
	if saved13.Money != 30000 || saved13.Gender != "m" {
		t.Fatalf("expected money 30000 and gender m preserved for job-13, got money=%d gender=%s", saved13.Money, saved13.Gender)
	}

	// 6. Job gender restrictions: job-14 (踊り子, female-only)
	job14Char, err := service.Create(context.Background(), "player-1", "Dancer")
	if err != nil {
		t.Fatalf("failed to create Dancer: %v", err)
	}
	job14Char.JobID = "job-14"
	job14Char.Gender = "f"
	job14Char.Money = 30000
	_ = repo.Update(context.Background(), job14Char)

	if _, err := service.ChangeGender(context.Background(), job14Char.ID, "m"); !errors.Is(err, ErrGenderIncompatibleWithJob) {
		t.Fatalf("expected ErrGenderIncompatibleWithJob for job-14 to m, got %v", err)
	}
	saved14, _ := repo.FindByID(context.Background(), job14Char.ID)
	if saved14.Money != 30000 || saved14.Gender != "f" {
		t.Fatalf("expected money 30000 and gender f preserved for job-14, got money=%d gender=%s", saved14.Money, saved14.Gender)
	}

	// 7. Job gender restrictions: job-15 (黒魔術師, male-only)
	job15Char, err := service.Create(context.Background(), "player-1", "BlkMage")
	if err != nil {
		t.Fatalf("failed to create BlkMage: %v", err)
	}
	job15Char.JobID = "job-15"
	job15Char.Gender = "m"
	job15Char.Money = 30000
	_ = repo.Update(context.Background(), job15Char)

	if _, err := service.ChangeGender(context.Background(), job15Char.ID, "f"); !errors.Is(err, ErrGenderIncompatibleWithJob) {
		t.Fatalf("expected ErrGenderIncompatibleWithJob for job-15 to f, got %v", err)
	}
	saved15, _ := repo.FindByID(context.Background(), job15Char.ID)
	if saved15.Money != 30000 || saved15.Gender != "m" {
		t.Fatalf("expected money 30000 and gender m preserved for job-15, got money=%d gender=%s", saved15.Money, saved15.Gender)
	}

	// 8. Job gender restrictions: job-16 (白魔術師, female-only)
	job16Char, err := service.Create(context.Background(), "player-1", "WhtMage")
	if err != nil {
		t.Fatalf("failed to create WhtMage: %v", err)
	}
	job16Char.JobID = "job-16"
	job16Char.Gender = "f"
	job16Char.Money = 30000
	_ = repo.Update(context.Background(), job16Char)

	if _, err := service.ChangeGender(context.Background(), job16Char.ID, "m"); !errors.Is(err, ErrGenderIncompatibleWithJob) {
		t.Fatalf("expected ErrGenderIncompatibleWithJob for job-16 to m, got %v", err)
	}
	saved16, _ := repo.FindByID(context.Background(), job16Char.ID)
	if saved16.Money != 30000 || saved16.Gender != "f" {
		t.Fatalf("expected money 30000 and gender f preserved for job-16, got money=%d gender=%s", saved16.Money, saved16.Gender)
	}

	// 9. Job-14 same gender rejection occurs before job check
	if _, err := service.ChangeGender(context.Background(), job14Char.ID, "f"); !errors.Is(err, ErrSameGender) {
		t.Fatalf("expected ErrSameGender for job-14 to f, got %v", err)
	}

	// 10. Job-14 insufficient gold rejection occurs before job check
	job14Char.Money = 5000
	_ = repo.Update(context.Background(), job14Char)
	if _, err := service.ChangeGender(context.Background(), job14Char.ID, "m"); !errors.Is(err, ErrInsufficientGold) {
		t.Fatalf("expected ErrInsufficientGold for job-14 with 5000G to m, got %v", err)
	}

	// 11. Custom WithJobDefinitionProvider option test
	customCatalog, _ := corejob.NewCatalog([]corejob.Definition{
		{ID: "custom-job", Name: "CustomJob", RequiredGender: "f"},
	})
	customService, _ := NewService(repo, WithStubs, WithJobDefinitionProvider(customCatalog), WithTransactionProvider(txtest.Passthrough{}), WithTransactionRunner(newTestEconomy(t, repo, txtest.Passthrough{})))
	customChar, _ := customService.Create(context.Background(), "player-1", "CustChar")
	customChar.JobID = "custom-job"
	customChar.Gender = "f"
	customChar.Money = 30000
	_ = repo.Update(context.Background(), customChar)

	if _, err := customService.ChangeGender(context.Background(), customChar.ID, "m"); !errors.Is(err, ErrGenderIncompatibleWithJob) {
		t.Fatalf("expected ErrGenderIncompatibleWithJob from custom job provider, got %v", err)
	}

	// 12. Repository / transaction update failure
	repo.err = errors.New("database update error")
	if _, err := service.ChangeGender(context.Background(), char.ID, "m"); err == nil {
		t.Fatal("expected error on repo failure, got nil")
	}
	repo.err = nil

	// Verify state unchanged after failed transaction
	afterTxFail, _ := repo.FindByID(context.Background(), char.ID)
	if afterTxFail.Money != 20000 || afterTxFail.Gender != "f" {
		t.Fatalf("expected money 20000 and gender f preserved after tx failure, got money=%d gender=%s", afterTxFail.Money, afterTxFail.Gender)
	}
}

type mockCostumeResetter struct {
	active   map[string]string
	calls    []string
	restored []string
	err      error
}

func (m *mockCostumeResetter) ResetCostume(ctx context.Context, characterID string) error {
	m.calls = append(m.calls, characterID)
	if m.err != nil {
		return m.err
	}
	prev, had := m.active[characterID]
	delete(m.active, characterID)
	if had {
		economy.OnRollback(ctx, func(context.Context) error {
			m.active[characterID] = prev
			m.restored = append(m.restored, characterID)
			return nil
		})
	}
	return nil
}

func TestService_ChangeGender_ResetsCostumeAndRollsBack(t *testing.T) {
	ctx := context.Background()
	repo := newMockRepository()
	memories := &fakeMemories{t: t}
	tx := &mockTransactionProvider{fn: func(ctx context.Context, fn func(context.Context) error) error {
		return fn(context.WithValue(ctx, memoryTxKey{}, true))
	}}
	costumes := &mockCostumeResetter{active: map[string]string{}}
	service, err := NewService(repo, WithStubs,
		WithTransactionProvider(tx),
		WithTransactionRunner(newTestEconomy(t, repo, tx)),
		WithMemoryRepository(memories),
	)
	if err != nil {
		t.Fatal(err)
	}
	service.SetCostumeResetter(costumes)

	char, err := service.CreateWithOptions(ctx, "player-1", "Hero", CreationOptions{JobID: "job-01", Gender: "m"})
	if err != nil {
		t.Fatal(err)
	}

	// 1. Validation failures skip ResetCostume and leave active costume intact.
	costumes.active[char.ID] = "costume-44"
	char.Money = GenderChangeCost - 1
	repo.characters[char.ID] = char
	if _, err := service.ChangeGender(ctx, char.ID, "f"); !errors.Is(err, ErrInsufficientGold) {
		t.Fatalf("overdraft ChangeGender = %v, want ErrInsufficientGold", err)
	}
	if _, err := service.ChangeGender(ctx, char.ID, "m"); !errors.Is(err, ErrSameGender) {
		t.Fatalf("same-gender ChangeGender = %v, want ErrSameGender", err)
	}
	if len(costumes.calls) != 0 || costumes.active[char.ID] != "costume-44" {
		t.Fatalf("validation failures touched costume: calls=%v active=%q", costumes.calls, costumes.active[char.ID])
	}

	// 2. Persistence failure after ResetCostume invokes economy.OnRollback and restores costume.
	char.Money = GenderChangeCost
	repo.characters[char.ID] = char
	memories.err = errors.New("memory write failed")
	if _, err := service.ChangeGender(ctx, char.ID, "f"); !errors.Is(err, memories.err) {
		t.Fatalf("memory failure ChangeGender = %v, want %v", err, memories.err)
	}
	if costumes.active[char.ID] != "costume-44" || len(costumes.restored) != 1 {
		t.Fatalf("costume not restored on rollback: active=%q restored=%v", costumes.active[char.ID], costumes.restored)
	}
	if got := repo.characters[char.ID]; got.Gender != "m" || got.Money != GenderChangeCost {
		t.Fatalf("character mutated on rollback: %+v", got)
	}
	memories.err = nil

	// 3. Exact balance succeeds, deducts to 0 G, and clears active costume.
	updated, err := service.ChangeGender(ctx, char.ID, "f")
	if err != nil {
		t.Fatalf("exact-balance ChangeGender failed: %v", err)
	}
	if updated.Gender != "f" || updated.Money != 0 {
		t.Fatalf("updated = gender:%s money:%d, want f/0", updated.Gender, updated.Money)
	}
	if _, stillActive := costumes.active[char.ID]; stillActive {
		t.Fatalf("costume still active after successful ChangeGender: %q", costumes.active[char.ID])
	}
}

func TestService_ChangeName_ExactBalanceAndNilRunner(t *testing.T) {
	ctx := context.Background()
	repo := newMockRepository()
	if _, err := NewService(repo, WithStubs, WithTransactionProvider(txtest.Passthrough{})); err == nil {
		t.Fatal("NewService without runner succeeded, want error")
	}

	svc, err := NewService(repo, WithStubs,
		WithTransactionProvider(txtest.Passthrough{}),
		WithTransactionRunner(newTestEconomy(t, repo, txtest.Passthrough{})),
	)
	if err != nil {
		t.Fatal(err)
	}
	char, err := svc.CreateWithOptions(ctx, "player-1", "Exact", CreationOptions{JobID: "job-01", Gender: "m"})
	if err != nil {
		t.Fatal(err)
	}
	char.Money = NameChangeCost
	repo.characters[char.ID] = char
	renamed, err := svc.ChangeName(ctx, char.ID, "Exact2")
	if err != nil {
		t.Fatalf("exact-balance ChangeName failed: %v", err)
	}
	if renamed.Name != "Exact2" || renamed.Money != 0 {
		t.Fatalf("renamed = %s/%d, want Exact2/0", renamed.Name, renamed.Money)
	}
}

// UpdateProfile replaces the legacy profile fields as the legacy form does,
// keeping avatar and aura written elsewhere.
func TestService_ProfileOperations(t *testing.T) {
	ctx := context.Background()
	repo := newMockRepository()
	service, _ := NewService(repo, WithStubs, WithTransactionProvider(txtest.Passthrough{}), WithTransactionRunner(txtest.UnusedRunner{}))
	char, _ := service.CreateWithOptions(ctx, "player-1", "Hero", CreationOptions{JobID: "job-01", Gender: "m"})
	repo.profiles[char.ID] = Profile{CharacterID: char.ID, AvatarURL: "https://i.imgur.com/abc12.gif", AuraEffect: 3, BioData: map[string]string{"hobby": "Fishing", "goal": "old"}}

	updated, err := service.UpdateProfile(ctx, char.ID, map[string]string{"hobby": "Reading", "like_food": "Apple"})
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"hobby": "Reading", "like_food": "Apple"}
	stored := repo.profiles[char.ID]
	if !maps.Equal(updated.BioData, want) || !maps.Equal(stored.BioData, want) || stored.AvatarURL != "https://i.imgur.com/abc12.gif" || stored.AuraEffect != 3 {
		t.Fatalf("returned %+v stored %+v", updated, stored)
	}
	view, err := service.GetProfile(ctx, char.ID)
	if err != nil || view.Character.ID != char.ID || !maps.Equal(view.Profile.BioData, want) {
		t.Fatalf("GetProfile = %+v, %v", view, err)
	}
}

// Rejected updates never save, and a failed profile read keeps the stored profile.
func TestService_UpdateProfile_RejectionsMakeZeroSaveCalls(t *testing.T) {
	ctx := context.Background()
	repo := newMockRepository()
	service, _ := NewService(repo, WithStubs, WithTransactionProvider(txtest.Passthrough{}), WithTransactionRunner(txtest.UnusedRunner{}))
	char, _ := service.Create(ctx, "player-1", "Hero")
	if _, err := service.UpdateProfile(ctx, char.ID, map[string]string{"hobby": "saved"}); err != nil {
		t.Fatal(err)
	}
	storageErr := errors.New("database connection lost")
	for _, tc := range []struct {
		name    string
		bio     map[string]string
		readErr error
		want    error
	}{
		{"unknown field", map[string]string{"comment": "x"}, nil, ErrUnknownBioField},
		{"161 runes", map[string]string{"hobby": strings.Repeat("あ", 161)}, nil, ErrBioValueTooLong},
		{"semicolon", map[string]string{"hobby": "a;b"}, nil, ErrBioValueInvalid},
		{"less-than", map[string]string{"hobby": "a<b"}, nil, ErrBioValueInvalid},
		{"greater-than", map[string]string{"hobby": "a>b"}, nil, ErrBioValueInvalid},
		{"ampersand", map[string]string{"hobby": "a&b"}, nil, ErrBioValueInvalid},
		{"comma", map[string]string{"hobby": "a,b"}, nil, ErrBioValueInvalid},
		{"double-quote", map[string]string{"hobby": `a"b`}, nil, ErrBioValueInvalid},
		{"newline", map[string]string{"hobby": "a\nb"}, nil, validation.ErrControlCharacter},
		// #1098: bounds and safety apply to the stored value, edges included.
		{"161 spaces", map[string]string{"hobby": strings.Repeat(" ", 161)}, nil, ErrBioValueTooLong},
		{"160 runes plus edge space", map[string]string{"hobby": strings.Repeat("あ", 160) + " "}, nil, ErrBioValueTooLong},
		{"edge space plus 160 runes", map[string]string{"hobby": " " + strings.Repeat("あ", 160)}, nil, ErrBioValueTooLong},
		{"edge newline", map[string]string{"hobby": "a\n"}, nil, validation.ErrControlCharacter},
		{"whitespace-only newline", map[string]string{"hobby": " \n "}, nil, validation.ErrControlCharacter},
		{"edge control character", map[string]string{"hobby": "\x07a"}, nil, validation.ErrControlCharacter},
		{"profile read failure", map[string]string{"hobby": "new"}, storageErr, storageErr},
	} {
		repo.saveProfileCalls, repo.getProfileErr = 0, tc.readErr
		if _, err := service.UpdateProfile(ctx, char.ID, tc.bio); !errors.Is(err, tc.want) || repo.saveProfileCalls != 0 || repo.profiles[char.ID].BioData["hobby"] != "saved" {
			t.Fatalf("%s: err=%v saves=%d stored=%v", tc.name, err, repo.saveProfileCalls, repo.profiles[char.ID].BioData)
		}
	}
	repo.getProfileErr = nil
	for _, v := range []string{"", " ", "it's fine", strings.Repeat(" ", 160), strings.Repeat("あ", 160), " " + strings.Repeat("あ", 158) + " "} {
		if _, err := service.UpdateProfile(ctx, char.ID, map[string]string{"hobby": v}); err != nil || repo.profiles[char.ID].BioData["hobby"] != v {
			t.Fatalf("%q: %v", v, err)
		}
	}
	for _, field := range ProfileFields {
		for _, ch := range []string{";", "<", ">", "&", ",", `"`} {
			if err := ValidateBioData(map[string]string{field: "a" + ch + "b"}); !errors.Is(err, ErrBioValueInvalid) {
				t.Fatalf("field %s with %q: got %v, want ErrBioValueInvalid", field, ch, err)
			}
		}
		if err := ValidateBioData(map[string]string{field: "a'b"}); err != nil {
			t.Fatalf("field %s with apostrophe: got %v, want nil", field, err)
		}
	}
}

func TestService_Delete(t *testing.T) {
	ctx := context.Background()

	t.Run("successfully deletes character and invokes cleanup hooks", func(t *testing.T) {
		repo := newMockRepository()
		var hookRan bool
		hook := CleanupHookFunc(func(ctx context.Context, characterIDs ...string) error {
			hookRan = len(characterIDs) == 1
			return nil
		})

		service, _ := NewService(repo, WithStubs, WithCleanupHook(hook), WithTransactionProvider(txtest.Passthrough{}), WithTransactionRunner(txtest.UnusedRunner{}))
		char, err := service.CreateWithOptions(ctx, "player-123", "Hero", CreationOptions{JobID: "job-01", Gender: "m"})
		if err != nil {
			t.Fatalf("CreateWithOptions() error = %v", err)
		}

		if _, err := service.DeleteByPlayerID(ctx, "player-123", nil); err != nil {
			t.Fatalf("Delete() error = %v", err)
		}

		if !hookRan {
			t.Errorf("expected cleanup hook to run")
		}

		if _, err := service.Get(ctx, char.ID); !errors.Is(err, ErrNotFound) {
			t.Errorf("expected ErrNotFound after deletion, got %v", err)
		}
	})

	t.Run("hook failure aborts deletion", func(t *testing.T) {
		repo := newMockRepository()
		hookErr := errors.New("guild cleanup failed")
		service, _ := NewService(repo, WithStubs, WithCleanupHook(CleanupHookFunc(func(context.Context, ...string) error { return hookErr })), WithTransactionProvider(txtest.Passthrough{}), WithTransactionRunner(txtest.UnusedRunner{}))
		char, _ := service.CreateWithOptions(ctx, "player-123", "Hero", CreationOptions{JobID: "job-01", Gender: "m"})

		if _, err := service.DeleteByPlayerID(ctx, "player-123", nil); !errors.Is(err, hookErr) {
			t.Fatalf("Delete() error = %v, want hook error", err)
		}
		if _, err := service.Get(ctx, char.ID); err != nil {
			t.Fatalf("character must survive a failed hook: %v", err)
		}
	})

	t.Run("player deletion releases shared rows, runs hooks, locks letters, then deletes character", func(t *testing.T) {
		repo := newMockRepository()
		var hooked []string
		service, _ := NewService(repo, WithStubs, WithCleanupHook(CleanupHookFunc(func(_ context.Context, ids ...string) error {
			hooked = ids
			repo.deletionLog = append(repo.deletionLog, "hook")
			return nil
		})), WithTransactionProvider(txtest.Passthrough{}), WithTransactionRunner(txtest.UnusedRunner{}))
		a, _ := service.CreateWithOptions(ctx, "player-123", "HeroA", CreationOptions{JobID: "job-01", Gender: "m"})

		if _, err := service.DeleteByPlayerID(ctx, "player-123", nil); err != nil {
			t.Fatalf("DeleteByPlayerID() error = %v", err)
		}
		want := []string{"shared:" + a.ID, "hook", "letters:" + a.ID, "delete:" + a.ID}
		if !slices.Equal(repo.deletionLog, want) || !slices.Equal(hooked, []string{a.ID}) {
			t.Fatalf("deletion order = %v (hook %v), want %v", repo.deletionLog, hooked, want)
		}
	})

	t.Run("player deletion succeeds when account has no character and propagates storage errors", func(t *testing.T) {
		repo := newMockRepository()
		service, _ := NewService(repo, WithStubs, WithTransactionProvider(txtest.Passthrough{}), WithTransactionRunner(txtest.UnusedRunner{}))
		if _, err := service.DeleteByPlayerID(ctx, "non-playable", nil); err != nil {
			t.Fatalf("DeleteByPlayerID(missing) = %v, want nil", err)
		}
		if len(repo.deletionLog) != 0 {
			t.Fatalf("unexpected deletion operations for missing character: %v", repo.deletionLog)
		}
		repo.err = errors.New("storage down")
		if _, err := service.DeleteByPlayerID(ctx, "non-playable", nil); !errors.Is(err, repo.err) {
			t.Fatalf("DeleteByPlayerID(storage err) = %v, want %v", err, repo.err)
		}
	})

	t.Run("expiry requires the current character", func(t *testing.T) {
		service, _ := NewService(newMockRepository(), WithStubs, WithTransactionProvider(txtest.Passthrough{}), WithTransactionRunner(txtest.UnusedRunner{}))
		_, err := service.DeleteByPlayerID(ctx, "missing", func(context.Context, string) error {
			t.Fatal("confirmed expiry without a character")
			return nil
		})
		if !errors.Is(err, ErrNotFound) {
			t.Fatalf("expiry = %v", err)
		}
	})
}

func TestService_GetProfile_ReadErrors(t *testing.T) {
	repo := newMockRepository()
	service, _ := NewService(repo, WithStubs, WithTransactionProvider(txtest.Passthrough{}), WithTransactionRunner(txtest.UnusedRunner{}))
	char, _ := service.Create(context.Background(), "player-1", "Hero")

	// A genuinely absent profile is the default profile.
	if view, err := service.GetProfile(context.Background(), char.ID); err != nil || view.Profile.CharacterID != char.ID {
		t.Fatalf("absent profile: %+v %v", view.Profile, err)
	}
	storageErr := errors.New("database connection lost")
	repo.getProfileErr = storageErr
	if _, err := service.GetProfile(context.Background(), char.ID); !errors.Is(err, storageErr) {
		t.Fatalf("expected storageErr, got %v", err)
	}
	repo.getProfileErr = nil
	canceledCtx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := service.GetProfile(canceledCtx, char.ID); !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled, got %v", err)
	}
}

type mockTransactionProvider struct {
	runInTxCalls int
	fn           func(ctx context.Context, fn func(ctx context.Context) error) error
}

func (m *mockTransactionProvider) RunInTx(ctx context.Context, fn func(ctx context.Context) error) error {
	m.runInTxCalls++
	if m.fn != nil {
		return m.fn(ctx, fn)
	}
	return fn(ctx)
}

func TestService_UpdateProfile_InvokesTransactionProvider(t *testing.T) {
	repo := newMockRepository()
	txProv := &mockTransactionProvider{}
	service, err := NewService(repo, WithStubs, WithTransactionProvider(txProv), WithTransactionRunner(txtest.UnusedRunner{}))
	if err != nil {
		t.Fatal(err)
	}

	char, err := service.Create(context.Background(), "player-1", "TxHero")
	if err != nil {
		t.Fatal(err)
	}

	_, err = service.UpdateProfile(context.Background(), char.ID, map[string]string{"hobby": "tx"})
	if err != nil {
		t.Fatalf("UpdateProfile failed: %v", err)
	}
	if txProv.runInTxCalls == 0 {
		t.Fatalf("expected RunInTx to be called, got %d", txProv.runInTxCalls)
	}
}

func TestService_CreateWithOptions_InvokesTransactionProvider(t *testing.T) {
	repo := newMockRepository()
	txProv := &mockTransactionProvider{}
	service, err := NewService(repo, WithStubs, WithTransactionProvider(txProv), WithTransactionRunner(txtest.UnusedRunner{}))
	if err != nil {
		t.Fatal(err)
	}

	char, err := service.CreateWithOptions(context.Background(), "player-1", "Hero", CreationOptions{
		JobID:  "job-01",
		Gender: "m",
	})
	if err != nil {
		t.Fatalf("CreateWithOptions failed: %v", err)
	}
	if char.Name != "Hero" {
		t.Errorf("char.Name = %q, want Hero", char.Name)
	}
	if txProv.runInTxCalls != 1 {
		t.Fatalf("expected RunInTx to be called exactly once, got %d", txProv.runInTxCalls)
	}
}

func TestService_CreateWithOptions_PropagatesSaveError(t *testing.T) {
	repo := newMockRepository()
	saveErr := errors.New("simulated database failure")
	repo.err = saveErr

	txProv := &mockTransactionProvider{}
	service, err := NewService(repo, WithStubs, WithTransactionProvider(txProv), WithTransactionRunner(txtest.UnusedRunner{}))
	if err != nil {
		t.Fatal(err)
	}

	_, err = service.CreateWithOptions(context.Background(), "player-1", "Hero", CreationOptions{
		JobID:  "job-01",
		Gender: "m",
	})
	if !errors.Is(err, saveErr) {
		t.Fatalf("expected error %v, got %v", saveErr, err)
	}
	if txProv.runInTxCalls != 1 {
		t.Fatalf("expected RunInTx to be called once, got %d", txProv.runInTxCalls)
	}
}

func TestService_UpdateProfile_NonexistentCharacterReturnsNotFound(t *testing.T) {
	repo := newMockRepository()
	service, err := NewService(repo, WithStubs, WithTransactionProvider(txtest.Passthrough{}), WithTransactionRunner(txtest.UnusedRunner{}))
	if err != nil {
		t.Fatal(err)
	}

	_, err = service.UpdateProfile(context.Background(), "nonexistent-id", map[string]string{"hobby": "x"})
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound for nonexistent character, got %v", err)
	}
	if repo.saveProfileCalls != 0 {
		t.Errorf("expected 0 SaveProfile calls for nonexistent character, got %d", repo.saveProfileCalls)
	}
}

func TestService_ReadExistingLongerNames(t *testing.T) {
	repo := newMockRepository()
	service, err := NewService(repo, WithStubs, WithTransactionProvider(txtest.Passthrough{}), WithTransactionRunner(txtest.UnusedRunner{}))
	if err != nil {
		t.Fatal(err)
	}

	// Pre-existing character with 32-character name directly in storage
	longName := strings.Repeat("あ", 32)
	preExisting := corecharacter.Character{
		ID:       "pre-existing-id",
		PlayerID: "player-long",
		Name:     longName,
		JobID:    "job-01",
		Gender:   "m",
	}
	repo.characters[preExisting.ID] = preExisting

	// 1. Get preserves long name without error or truncation
	fetched, err := service.Get(context.Background(), preExisting.ID)
	if err != nil {
		t.Fatalf("Get() failed for pre-existing long name: %v", err)
	}
	if fetched.Name != longName {
		t.Fatalf("Get() name = %q, want %q", fetched.Name, longName)
	}

	// 2. GetForPlayer preserves long name without error or truncation
	owned, err := service.GetForPlayer(context.Background(), "player-long")
	if err != nil {
		t.Fatalf("GetForPlayer() failed for pre-existing long name: %v", err)
	}
	if owned.Name != longName {
		t.Fatalf("GetForPlayer() returned %+v, want name %q", owned, longName)
	}
}

// Avatars match exactly (#1921): only "" or the canonical URL.
func TestValidateAvatarURL(t *testing.T) {
	const saved = "https://i.imgur.com/abc12.gif"
	for _, ok := range []string{"", saved} {
		if err := ValidateAvatarURL(ok); err != nil {
			t.Fatalf("%q: %v", ok, err)
		}
	}
	for _, bad := range []string{"   ", "\t", " " + saved, saved + " ", saved + "\n", "ftp://example.com/a.png"} {
		if err := ValidateAvatarURL(bad); !errors.Is(err, ErrInvalidAvatarURL) {
			t.Fatalf("%q: got %v", bad, err)
		}
	}
}

// SetPersonality distinguishes an absent profile (created) from a read failure
// (propagated without saving or announcing).
func TestService_SetPersonality(t *testing.T) {
	ctx := context.Background()
	repo := newMockRepository()
	news := 0
	service, _ := NewService(repo, WithStubs, WithNewsPublisher(func(context.Context, string, string) error {
		news++
		return nil
	}), WithTransactionProvider(txtest.Passthrough{}), WithTransactionRunner(txtest.UnusedRunner{}))
	char, _ := service.Create(ctx, "player-1", "Hero")
	news = 0

	if err := service.SetPersonality(ctx, char.ID, "ムッツリスケベ"); err != nil {
		t.Fatal(err)
	}
	if got := repo.profiles[char.ID].BioData[PersonalityBioKey]; got != "ムッツリスケベ" || news != 1 {
		t.Fatalf("absent profile: personality=%q news=%d", got, news)
	}

	storageErr := errors.New("database connection lost")
	repo.getProfileErr = storageErr
	repo.saveProfileCalls = 0
	if err := service.SetPersonality(ctx, char.ID, "other"); !errors.Is(err, storageErr) || repo.saveProfileCalls != 0 || news != 1 {
		t.Fatalf("read failure: err=%v saves=%d news=%d", err, repo.saveProfileCalls, news)
	}
}

type exileCheckerFunc func(context.Context, string) (bool, error)

func (f exileCheckerFunc) IsInvolved(ctx context.Context, id string) (bool, error) { return f(ctx, id) }

type batchPresentationMockRepo struct {
	*mockRepository
	batchCalls int
	lastIDs    []string
	batchErr   error
}

func (r *batchPresentationMockRepo) FindPresentationsByIDs(ctx context.Context, ids []string) (map[string]Presentation, error) {
	r.batchCalls++
	r.lastIDs = append([]string(nil), ids...)
	if r.batchErr != nil {
		return nil, r.batchErr
	}
	out := make(map[string]Presentation, len(ids))
	for _, id := range ids {
		c, ok := r.characters[id]
		if !ok {
			continue
		}
		p := r.profiles[id]
		out[id] = Presentation{
			CharacterID: c.ID,
			Color:       c.Color,
			AvatarURL:   p.AvatarURL,
			AuraEffect:  p.AuraEffect,
		}
	}
	return out, nil
}

func TestService_GetPresentations(t *testing.T) {
	ctx := context.Background()
	base := newMockRepository()
	repo := &batchPresentationMockRepo{mockRepository: base}
	service, err := NewService(repo, WithStubs, WithTransactionProvider(txtest.Passthrough{}), WithTransactionRunner(txtest.UnusedRunner{}))
	if err != nil {
		t.Fatal(err)
	}
	c1, _ := service.Create(ctx, "p1", "Alice")
	c2, _ := service.Create(ctx, "p2", "Bob")
	c1.Color = "#112233"
	c2.Color = "#445566"
	base.characters[c1.ID] = c1
	base.characters[c2.ID] = c2
	base.profiles[c1.ID] = Profile{CharacterID: c1.ID, AvatarURL: "https://i.imgur.com/AbCdE.gif", AuraEffect: 3}

	// Empty input makes zero repository calls.
	empty, err := service.GetPresentations(ctx, nil)
	if err != nil || len(empty) != 0 || repo.batchCalls != 0 {
		t.Fatalf("empty = (%+v, %v), batchCalls=%d", empty, err, repo.batchCalls)
	}

	// Deduplicated single batch call returns both stored profile and default fallback.
	got, err := service.GetPresentations(ctx, []string{c1.ID, c2.ID, c1.ID})
	if err != nil {
		t.Fatalf("GetPresentations: %v", err)
	}
	if repo.batchCalls != 1 || len(repo.lastIDs) != 2 {
		t.Fatalf("batchCalls=%d lastIDs=%v", repo.batchCalls, repo.lastIDs)
	}
	want1 := Presentation{CharacterID: c1.ID, Color: "#112233", AvatarURL: "https://i.imgur.com/AbCdE.gif", AuraEffect: 3}
	want2 := Presentation{CharacterID: c2.ID, Color: "#445566"}
	if got[c1.ID] != want1 || got[c2.ID] != want2 {
		t.Fatalf("got = %+v", got)
	}

	// Missing character or empty ID propagates ErrNotFound.
	if _, err := service.GetPresentations(ctx, []string{c1.ID, "missing"}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing character: err = %v, want ErrNotFound", err)
	}
	if _, err := service.GetPresentations(ctx, []string{""}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("empty ID: err = %v, want ErrNotFound", err)
	}

	// Repository error propagates.
	storageErr := errors.New("db unavailable")
	repo.batchErr = storageErr
	if _, err := service.GetPresentations(ctx, []string{c1.ID}); !errors.Is(err, storageErr) {
		t.Fatalf("batchErr = %v, want %v", err, storageErr)
	}
	repo.batchErr = nil

	// Uncomparable value-type repository wrapper (like main.normalCharacterWriter) works without panicking.
	type uncomparableWrapper struct {
		*batchPresentationMockRepo
		hook func()
	}
	wrapSvc, err := NewService(uncomparableWrapper{batchPresentationMockRepo: repo}, WithStubs, WithTransactionProvider(txtest.Passthrough{}), WithTransactionRunner(txtest.UnusedRunner{}))
	if err != nil {
		t.Fatal(err)
	}
	if wrapGot, err := wrapSvc.GetPresentations(ctx, []string{c1.ID}); err != nil || wrapGot[c1.ID] != want1 {
		t.Fatalf("uncomparable wrapper = (%+v, %v)", wrapGot, err)
	}
}

func TestNewServiceRequiresDependencies(t *testing.T) {
	base := []Option{WithStubs, WithTransactionProvider(txtest.Passthrough{}), WithTransactionRunner(txtest.UnusedRunner{})}
	for name, drop := range map[string]Option{
		"":              func(*Service) {},
		"transactions":  WithTransactionProvider(nil),
		"economy":       WithTransactionRunner(nil),
		"guilds":        WithGuildChecker(nil),
		"flea market":   WithFleaMarketChecker(nil),
		"exile":         WithExileChecker(nil),
		"cleanup":       WithCleanupHook(nil),
		"jobs":          WithJobDefinitionProvider(nil),
		"referral":      WithReferralDelivery(nil),
		"memories":      WithMemoryRepository(nil),
		"image unlocks": WithImageUnlocks(nil),
		"players":       WithPlayerReader(nil),
	} {
		_, err := NewService(newMockRepository(), append(base[:len(base):len(base)], drop)...)
		if want := name != ""; errors.Is(err, ErrMissingDependency) != want || !want && err != nil {
			t.Errorf("without %q: err = %v", name, err)
		}
	}
	if _, err := NewService(nil, base...); !errors.Is(err, ErrMissingDependency) {
		t.Errorf("without repository: err = %v", err)
	}
}
