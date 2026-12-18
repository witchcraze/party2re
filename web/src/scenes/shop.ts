import type { components } from "../api/schema.gen";
import { t } from "../i18n";
import type { SceneView } from "./index";

/** The weapon and armor shops' tables add 強さ and 重さ to a product (weapon.cgi:81, armor.cgi:79); an omitted value is 0. */
export const gearShop: SceneView = {
  rowDetail(row, priceField, language) {
    const { power = 0, weight = 0 } = row as components["schemas"]["ShopProduct"];
    return priceField !== "retail_price" ? undefined : t(language, "play.gear", { power, weight });
  },
};
