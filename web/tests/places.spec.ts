import { expect, test } from "@playwright/test";
import { actionKey, commands, offer, play, town } from "./support";

test.describe("Town district", () => {
  test.use({ locale: "en-US" });

  test("＠たてる and ＠みせ choose a listed house style and keep the templated town", async ({ page }) => {
    const style = { house_style: { type: "string" }, town_id: { type: "string" } };
    const build = offer("house_build", "たてる", style, ["house_style", "town_id"], { town_id: "town1" });
    const store = offer("store_build", "みせ", style, ["house_style", "town_id"], { town_id: "town1" });
    const terms = { price: 500, cycle_days: 5 };
    const district = town({
      scene: {
        location_id: "town1",
        kind: "facility",
        title: "メケメケ村",
        data: { parent: "town", houses: [], stores: [], town: { id: "town1", name: "メケメケ村", max_houses: 10, house_styles: ["001", "002"], ...terms }, store_terms: { max_stores: 5, house_styles: ["003"], ...terms } },
      },
      available_actions: [build, store],
    });
    const calls = await play(page, district, { [actionKey]: { status: 200, json: { success: true, action: "house_build", result: {}, context: district } } });
    await expect(page.locator("#actions input")).toHaveCount(0);
    await expect(page.getByRole("group", { name: "たてる" }).getByRole("button")).toHaveText(["001", "002"]);
    await expect(page.getByRole("group", { name: "みせ" }).getByRole("button")).toHaveText(["003"]);
    await page.getByRole("group", { name: "たてる" }).getByRole("button", { name: "002" }).click();
    await expect.poll(() => commands(calls)).toEqual([{ action: "house_build", params: { house_style: "002", town_id: "town1" } }]);
  });
});
