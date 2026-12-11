package battle

import coreinventory "github.com/witchcraze/party2re/internal/core/inventory"

// HeldVitalityMaxima applies the category-4 return to the battle line
// (quest.cgi:1187–1189). The flat cap also lowers a maximum above 999.
func HeldVitalityMaxima(inv coreinventory.Inventory, hp, mp int) (int, int) {
	held := ""
	if id := inv.HeldToolID(); id != nil {
		held = *id
	}
	switch held {
	case "item-113":
		hp = min(hp+100, 999)
	case "item-114":
		mp = min(mp+100, 999)
	}
	return hp, mp
}
