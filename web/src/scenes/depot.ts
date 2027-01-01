import type { SceneAt } from "../api/client";
import { element, named } from "../dom";
import { t } from "../i18n";
import type { Entry, SceneView } from "./index";

export const depot: SceneView<SceneAt<"facility", "depot">> = {
  first: ["depot_withdraw", "depot_deposit", "depot_sell", "depot_send_item", "depot_send_money"],
  goods: { one: "depot_sell", many: "depot_sell_batch" },
  bound: ["depot_withdraw"],
  controls({ data }, { language, choices }) {
    const stored: Entry[] = data.items.map((item) => [named(item.name, item.quantity), { item_id: item.id }]);
    // Held gold is collected before any item, as the original's ＠ひきだす does.
    if (data.pending_remittances.length) stored.unshift([t(language, "play.collect"), {}]);
    let count = t(language, "play.depotCount", { count: data.item_count, capacity: data.capacity });
    if (data.ex_depot > 0) count += ` / ${t(language, "play.depotExpanded", { count: data.ex_depot })}`;
    if (data.next_expansion_cost !== null) count += ` / ${t(language, "play.depotCost", { price: data.next_expansion_cost })}`;
    return [element("p", count), choices("depot_withdraw", stored)];
  },
};
