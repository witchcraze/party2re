package gemstore_test

import (
	"context"
	"errors"
	"reflect"
	"testing"

	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	coreitem "github.com/witchcraze/party2re/internal/core/item"
	"github.com/witchcraze/party2re/internal/gemstore"
	"github.com/witchcraze/party2re/internal/testutil/tradetest"
	"github.com/witchcraze/party2re/internal/testutil/txtest"
)

// gemStoreWith serves hero (box limit 5) and friend, whose items decoy definitions name after real gems and orbs.
func gemStoreWith(t *testing.T, boxes *mockGemBoxRepo, depots *mockDepotRepo, opts ...gemstore.Option) (*gemstore.Service, *mockCharacterRepo) {
	t.Helper()
	catalog, err := gemstore.DefaultCatalog()
	if err != nil {
		t.Fatal(err)
	}
	chars := newMockCharacterRepo()
	for _, id := range []string{"hero", "friend"} {
		chars.characters[id] = corecharacter.Character{ID: id, PlayerID: id, Name: id, Money: 1000}
	}
	svc, err := gemstore.NewService(catalog, chars, append([]gemstore.Option{tradetest.GemStore()}, append([]gemstore.Option{
		gemstore.WithTransactionProvider(txtest.Passthrough{}),
		testGemStoreRunner(t, chars, txtest.Passthrough{}),
		gemstore.WithGemBoxRepository(boxes),
		gemstore.WithDepotRepository(depots),
		gemstore.WithCharacterNames(chars),
		gemstore.WithItemDefinitionProvider(&mockItemProvider{items: map[string]coreitem.Definition{
			"decoy-gem": {ID: "decoy-gem", Name: "攻撃の宝珠Ⅰ"},
			"decoy-orb": {ID: "decoy-orb", Name: "光る宝珠"},
		}}),
	}, opts...)...)...)
	if err != nil {
		t.Fatal(err)
	}
	return svc, chars
}

func boxHolding(characterID string, definitionIDs ...string) *mockGemBoxRepo {
	repo := newMockGemBoxRepo()
	box := gemstore.GemBox{CharacterID: characterID}
	for i, id := range definitionIDs {
		box.Items = append(box.Items, coreitem.Instance{ID: string(rune('a' + i)), DefinitionID: id, Quantity: 1})
	}
	repo.boxes[characterID] = box
	return repo
}

func definitionIDs(box gemstore.GemBox) []string {
	var ids []string
	for _, item := range box.Items {
		ids = append(ids, item.DefinitionID)
	}
	return ids
}

func TestBuyGemAcceptsIDOrName(t *testing.T) {
	for input, want := range map[string]error{
		"gem_atk_1": nil, " 攻撃の宝珠Ⅰ ": nil,
		"decoy-gem": gemstore.ErrGemNotFound, "知らない宝珠": gemstore.ErrGemNotFound,
		"攻撃の宝珠Ⅱ": gemstore.ErrGemNotForSale,
	} {
		svc, chars := gemStoreWith(t, newMockGemBoxRepo(), newMockDepotRepo())
		res, err := svc.BuyGem(context.Background(), "hero", input)
		if !errors.Is(err, want) {
			t.Errorf("BuyGem(%q) err = %v, want %v", input, err, want)
		}
		if want == nil && (res.Gem.ID != "gem_atk_1" || res.ItemInstance.DefinitionID != "gem_atk_1") {
			t.Errorf("BuyGem(%q) = %+v", input, res)
		}
		if want != nil && chars.characters["hero"].Money != 1000 {
			t.Errorf("BuyGem(%q) charged a refused purchase", input)
		}
	}
}

// A stored definition is a gem only by ID: neither an item sharing a gem's label nor a stored label counts.
func TestStoredGemsResolveByIDOnly(t *testing.T) {
	ctx := context.Background()
	for _, stored := range []string{"decoy-gem", "攻撃の宝珠Ⅰ", "missing"} {
		boxes := boxHolding("hero", stored)
		before := boxes.boxes["hero"]
		svc, chars := gemStoreWith(t, boxes, newMockDepotRepo())
		notices := &gemNoticeRecorder{}
		svc.SetDeliveryNotifier(notices)
		if _, err := svc.SellGem(ctx, "hero", "a"); !errors.Is(err, gemstore.ErrGemNotFound) {
			t.Errorf("sell %q err = %v, want ErrGemNotFound", stored, err)
		}
		if _, err := svc.SendGem(ctx, "hero", "friend", "a"); !errors.Is(err, gemstore.ErrGemNotFound) {
			t.Errorf("send %q err = %v, want ErrGemNotFound", stored, err)
		}
		if !reflect.DeepEqual(boxes.boxes, map[string]gemstore.GemBox{"hero": before}) || chars.characters["hero"].Money != 1000 || notices.got != nil {
			t.Errorf("refused %q changed assets: boxes=%+v notices=%q", stored, boxes.boxes, notices.got)
		}
	}
}

func TestSortGemBoxPutsUnknownDefinitionsLast(t *testing.T) {
	svc, _ := gemStoreWith(t, boxHolding("hero", "攻撃の宝珠Ⅰ", "gem_heal_1", "decoy-gem", "gem_atk_1"), newMockDepotRepo())
	box, err := svc.SortGemBox(context.Background(), "hero")
	if want := []string{"gem_atk_1", "gem_heal_1", "decoy-gem", "攻撃の宝珠Ⅰ"}; err != nil || !reflect.DeepEqual(definitionIDs(box), want) {
		t.Fatalf("sorted = %q, %v; want %q", definitionIDs(box), err, want)
	}
}

func TestAppraiseItemKeepsAnItemOnlyLabelledLikeAnOrb(t *testing.T) {
	depots := depotHolding("hero", coreitem.Instance{ID: "decoy", DefinitionID: "decoy-orb", Quantity: 1})
	svc, _ := gemStoreWith(t, newMockGemBoxRepo(), depots)
	res, err := svc.AppraiseItem(context.Background(), "hero", "decoy")
	if err != nil || res.IsGem || res.IdentifiedName != "光る宝珠" || len(depots.depots["hero"].Items) != 1 {
		t.Fatalf("appraised a mislabelled item: %+v, %v", res, err)
	}
}

// okuru takes the gem out and appends it to the same box (gem_store.cgi:219-243).
func TestSendGemToOneself(t *testing.T) {
	ctx := context.Background()
	boxes := boxHolding("hero", "gem_atk_2", "gem_atk_1")
	svc, _ := gemStoreWith(t, boxes, newMockDepotRepo())
	notices := &gemNoticeRecorder{}
	svc.SetDeliveryNotifier(notices)
	want := []string{"gem_atk_1", "gem_atk_2"}
	res, err := svc.SendGem(ctx, "hero", "hero", "a")
	if err != nil || !reflect.DeepEqual(definitionIDs(boxes.boxes["hero"]), want) ||
		!reflect.DeepEqual(definitionIDs(res.SenderGemBox), want) || !reflect.DeepEqual(definitionIDs(res.RecipientGemBox), want) {
		t.Fatalf("self send: saved=%+v result=%+v err=%v", boxes.boxes, res, err)
	}
	if len(notices.got) != 1 {
		t.Fatalf("notices = %q, want one", notices.got)
	}

	full := boxHolding("hero", "gem_atk_1", "gem_atk_1", "gem_atk_1", "gem_atk_1", "gem_atk_2")
	before := full.boxes["hero"]
	svc, _ = gemStoreWith(t, full, newMockDepotRepo())
	svc.SetDeliveryNotifier(notices)
	if _, err := svc.SendGem(ctx, "hero", "hero", "a"); !errors.Is(err, gemstore.ErrRecipientGemBoxFull) {
		t.Fatalf("full self send err = %v, want ErrRecipientGemBoxFull", err)
	}
	if !reflect.DeepEqual(full.boxes["hero"], before) || len(notices.got) != 1 {
		t.Fatalf("refused self send changed the box: %+v", full.boxes["hero"])
	}
}
