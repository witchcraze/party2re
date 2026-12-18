import type { components } from "../api/schema.gen";
import { t } from "../i18n";
import type { SceneView } from "./index";

/** The weapon and armor shops' tables add 強さ and 重さ to a product (weapon.cgi:81, armor.cgi:79); an omitted value is 0. */
export const gearShop: SceneView = {
  rowDetail(row, language) {
    const { retail_price, power = 0, weight = 0 } = row as Partial<components["schemas"]["ShopProduct"]>;
    return retail_price === undefined ? undefined : t(language, "play.gear", { power, weight });
  },
};
