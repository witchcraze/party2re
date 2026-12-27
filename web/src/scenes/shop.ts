import type { components } from "../api/schema.gen";
import { t } from "../i18n";
import type { SceneView } from "./index";

/** The weapon and armor shops' tables add 強さ and 重さ to a product (weapon.cgi:81, armor.cgi:79); an omitted value is 0. */
const gear = (row: unknown): [term: "record.power" | "record.weight", value: number][] => {
  const { power = 0, weight = 0 } = row as components["schemas"]["ShopProduct"];
  return [["record.power", power], ["record.weight", weight]];
};
const buying = { one: "shop_purchase", many: "shop_batch_purchase" };
/** One list to buy from; choosing a product alone shows nothing the list lacks. */
export const shop: SceneView = { goods: buying };
export const gearShop: SceneView = {
  goods: { ...buying, columns: gear },
  rowDetail(row, priceField, language) {
    const [[, power], [, weight]] = gear(row) as [[string, number], [string, number]];
    return priceField !== "retail_price" ? undefined : t(language, "play.gear", { power, weight });
  },
};
