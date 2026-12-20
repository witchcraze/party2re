# Legacy CGI to Go Navigation Catalog

This catalog maps legacy Party2 scripts (`party2/` relative paths) to Go packages and owning design/architecture/OpenAPI documents across **7 Domain Clusters (CL-01 to CL-07)**. It is a navigation index, not an exhaustive coverage or behavioral-parity certificate; closed Issues are history, not parity evidence.

## 1. Critical Misnomer & File-Name Traps

| Trap | Legacy reality | Go owner |
| --- | --- | --- |
| `lib/farm.cgi` (Monster Ranch) | モンスター牧場 (@モンジィ)。作物・畑の要素は一切存在しない | `internal/monster/` |
| `lib/plantation.cgi` (Seed Cultivation) | 種菜園 (@ロータス) | `internal/plantation/` |
| `lib/reborn.cgi` | 復活の祭壇。Lv1 転生は非存在（Lv99→150 限界突破は `lib/god.cgi`） | `internal/altar/` |
| `lib/sleep.cgi` / `lib/home.cgi` | 自宅での無料睡眠。有料の宿屋は非存在 | `internal/home/` |
| `lib/free.cgi` | フリーマーケット（ファイル名は `fleamarket.cgi` ではない） | `internal/fleamarket/` |
| `lib/secret.cgi` | 秘密の店（`lib/item.cgi` の `＠ひみつのみせ` からのみ遷移） | `internal/secretshop/` |

## 2. Domain Cluster Catalog

### CL-01: Meta & Player Identity

- **Primary Domain Packages**: `internal/player/`, `internal/character/`, `internal/rescue/`, `internal/maintenance/`, `internal/id/`

| Legacy Script | Role | Go Domain | Owning Docs & OpenAPI | Trap (not in docs/code) |
| :--- | :--- | :--- | :--- | :--- |
| `index.cgi`, `_side_menu.cgi` | メインポータル・ナビゲーション | `web/`<br/>`internal/character/`<br/>`internal/player/` | [Public presence](../design/player-and-character.md#212-public-presence-and-login-message)<br/>[api/paths/system.json](../api/paths/system.json)<br/>[api/paths/contest.json](../api/paths/contest.json) | 画面は `web/` の入口ページ、表示内容は公開 API から取得 |
| `login.cgi` | 認証・セッション発行・日次処理 | `internal/player/` | [Reload-sleep policy](../design/player-and-character.md#27-request-throttling-and-reload-sleep-penalty-reconciliation-approved-departure)<br/>[PAT contract](../architecture/interfaces.md#personal-access-tokens-and-dual-authentication)<br/>[api/paths/auth.json](../api/paths/auth.json) | |
| `new_entry.cgi` | アカウント・キャラクター新規登録 | `internal/player/`<br/>`internal/character/` | [Registration](../design/player-and-character.md#29-character-creation-and-joining-news)<br/>[Referral delivery](../design/player-and-character.md#210-registration-referral-delivery)<br/>[api/paths/auth.json](../api/paths/auth.json) | |
| `player.cgi`, `player_old.cgi` | プレイヤーの軌跡 | `internal/character/` | [Trajectory](../design/player-and-character.md#214-trajectory-軌跡)<br/>[api/paths/character.json](../api/paths/character.json) | |
| `my.cgi` | 外部キャラクターカード | `internal/character/`<br/>`internal/api/http/` | [Card decision](../design/player-and-character.md#213-external-character-and-home-cards)<br/>[Delivery](../architecture/client-agent-api.md#external-share-and-embed-boundary)<br/>[api/paths/character.json](../api/paths/character.json) | |
| `my2.cgi` | 外部自宅カード | `internal/character/`<br/>`internal/home/`<br/>`internal/api/http/` | [Card decision](../design/player-and-character.md#213-external-character-and-home-cards)<br/>[Delivery](../architecture/client-agent-api.md#external-share-and-embed-boundary)<br/>[api/paths/home.json](../api/paths/home.json) | |
| `profile.cgi`, `lib/profile.cgi` | 公開プロフィール表示・編集 | `internal/character/` | [design/player-and-character.md](../design/player-and-character.md#216-profile-avatar--image-departures)<br/>[design/home.md](../design/home.md)<br/>[api/paths/character.json](../api/paths/character.json) | |
| `delete.cgi` | キャラクター/アカウント削除 | `internal/player/`<br/>`internal/character/` | [design/player-and-character.md](../design/player-and-character.md)<br/>[design/player-deletion.md](../design/player-deletion.md)<br/>[api/paths/player.json](../api/paths/player.json) | |
| `rescue.cgi` | 救済・スタック復帰 | `internal/rescue/` | [Rescue契約](../design/rescue-and-helper.md#emergency-rescue) | |
| `admin.cgi`, `maintenance.cgi` | 管理者操作・メンテナンス制御 | `internal/maintenance/`<br/>`internal/player/` | [design/admin.md](../design/admin.md)<br/>[api/paths/admin.json](../api/paths/admin.json)<br/>[api/paths/system.json](../api/paths/system.json) | |
| `link.cgi` | プロフィール内URLの確認ページ | Client Presentation | — | 呼び出し元は `lib/profile.cgi` のみ。リンク集ではない |

### CL-02: Living, Housing & Towns

- **Primary Domain Packages**: `internal/home/`, `internal/depot/`, `internal/town/`, `internal/store/`
- **Audit units**:
  - **CL-02A (Home & Mail)**: `lib/home.cgi`（表示・設定・手紙・ペット・配送通知）→ `internal/home/`, [design/home.md](../design/home.md), [api/paths/home.json](../api/paths/home.json)
  - **CL-02B (Sleep & Recovery)**: `lib/home.cgi`（`ねる`）・`lib/sleep.cgi` → `internal/home/`, `internal/core/timer/`, [design/home.md](../design/home.md), [design/action-preconditions.md](../design/action-preconditions.md)
  - **CL-02C (Depot & Transfers)**: `lib/depot.cgi` → `internal/depot/`, [design/depot.md](../design/depot.md), [design/items-and-equipment.md](../design/items-and-equipment.md)
  - **CL-02D (Towns & Construction)**: `lib/town1.cgi`〜`town4.cgi`・`lib/_town.cgi` → `internal/town/`, `internal/home/`, `internal/store/`, [design/home.md](../design/home.md), [design/store.md](../design/store.md)
  - **CL-02E (Home Item Use)**: `lib/home.cgi`（`つかう`）・`lib/_data.cgi` → `internal/home/`, [Home dispatch contract](../design/home.md#legacy-dispatch-and-consumption-contract), [design/blacksmith.md](../design/blacksmith.md)

| Legacy Script | Role | Go Domain | Owning Docs & OpenAPI | Trap (not in docs/code) |
| :--- | :--- | :--- | :--- | :--- |
| `lib/home.cgi` | 自宅拠点 (@自宅ペット) | `internal/home/` | [design/home.md](../design/home.md)<br/>[api/paths/home.json](../api/paths/home.json)<br/>[api/paths/character.json](../api/paths/character.json) | |
| `lib/sleep.cgi` | 睡眠 (無料全快・日次リセット) | `internal/home/` | [design/home.md](../design/home.md)<br/>[api/paths/character.json](../api/paths/character.json) | 有料宿屋は非存在 |
| `lib/park.cgi` | 交流広場 (@町娘) = town hub | `internal/api/http/` | [architecture/place-log.md](../architecture/place-log.md) | 10G 回復は非存在 |
| `lib/depot.cgi` | 預かり所 (@ニキータ) | `internal/depot/` | [design/depot.md](../design/depot.md) | |
| `lib/town1.cgi`..`town4.cgi`, `lib/_town.cgi` | 町1〜町4の探索・建設 | `internal/town/`<br/>`internal/home/`<br/>`internal/store/` | [design/home.md](../design/home.md)<br/>[design/store.md](../design/store.md) | |

### CL-03: Economy, Shops & Trading

- **Primary Domain Packages**: `internal/shop/`, `internal/blacksmith/`, `internal/secretshop/`, `internal/blackmarket/`, `internal/gemstore/`, `internal/tavern/`, `internal/bank/`, `internal/fleamarket/`, `internal/store/`, `internal/depot/`, `internal/economy/`

| Legacy Script | Role | Go Domain | Owning Docs & OpenAPI | Trap (not in docs/code) |
| :--- | :--- | :--- | :--- | :--- |
| `lib/weapon.cgi` | 武器屋 (@ブッキー) | `internal/shop/` | [design/shops.md](../design/shops.md)<br/>[design/items-and-equipment.md](../design/items-and-equipment.md) | |
| `lib/armor.cgi` | 防具屋 (@アマノ) | `internal/shop/` | [design/shops.md](../design/shops.md) | |
| `lib/item.cgi` | 道具屋 (@アイテムコ) | `internal/shop/` | [design/shops.md](../design/shops.md) | |
| `lib/accessory.cgi` | 装飾品屋 (@ミラ) | `internal/shop/` | [design/shops.md](../design/shops.md) | |
| `lib/blacksmith.cgi` | 鍛冶屋 (@ブッキー) | `internal/blacksmith/` | [design/blacksmith.md](../design/blacksmith.md) | |
| `lib/secret.cgi` | 秘密の店 (@ヒミツジ) | `internal/secretshop/` | [design/shops.md](../design/shops.md) | |
| `lib/black_market.cgi` | 闇市場 (@闇商人) | `internal/blackmarket/` | [design/black-market.md](../design/black-market.md) | |
| `lib/gem_store.cgi` | 宝石店 (@ジェマ) | `internal/gemstore/` | [design/gemstore.md](../design/gemstore.md) | |
| `lib/store.cgi`, `lib/goods.cgi` | プレイヤーストア・オラクル屋 | `internal/store/`<br/>`internal/api/http/` | [design/store.md](../design/store.md) | |
| `lib/bar.cgi` | ルイーダの酒場 (@ルイーダ) | `internal/tavern/`<br/>`internal/api/http/` | [design/tavern.md](../design/tavern.md) | |
| `lib/bank.cgi` | ゴールド銀行 (@タクシード) | `internal/bank/` | [design/bank.md](../design/bank.md) | 架空の日次利息は非存在 |
| `lib/auction.cgi` | オークション (@ワイルド) | `internal/depot/`<br/>`internal/character/` | [design/depot.md](../design/depot.md#5-mailing-items-and-money-おくる)<br/>[design/player-and-character.md](../design/player-and-character.md#215-player-inspection-しらべる) | 入札・競売システムは原典に非存在 |
| `lib/free.cgi` | フリーマーケット | `internal/fleamarket/` | [design/fleamarket.md](../design/fleamarket.md) | |

### CL-04: Progression, Faith & Limits

- **Primary Domain Packages**: `internal/job/`, `internal/wishingwell/`, `internal/customskill/`, `internal/character/`, `internal/altar/`, `internal/chapel/`, `internal/god/`, `internal/medal/`, `internal/exile/`, `internal/core/progression/`

| Legacy Script | Role | Go Domain | Owning Docs & OpenAPI | Trap (not in docs/code) |
| :--- | :--- | :--- | :--- | :--- |
| `lib/job_change.cgi` | 転職の神殿 (@神官) | `internal/job/`<br/>`internal/api/http/` | [design/jobs-and-skills.md](../design/jobs-and-skills.md) | |
| `lib/job_master.cgi` | 職業極め所 | `internal/job/` | [design/jobs-and-skills.md](../design/jobs-and-skills.md)<br/>[design/home.md](../design/home.md#observation-visibility-and-navigation) | |
| `lib/sp_change.cgi` | 願いの泉 (@女神) | `internal/wishingwell/` | [design/jobs-and-skills.md](../design/jobs-and-skills.md)<br/>[api/paths/character.json](../api/paths/character.json) | |
| `lib/custom_skill.cgi` | 特技設定 (@マニャ) | `internal/customskill/` | [design/home.md](../design/home.md#observation-visibility-and-navigation) | |
| `lib/name_change.cgi` | 命名の館 (@命名師) | `internal/character/`<br/>`internal/api/http/` | [design/player-and-character.md](../design/player-and-character.md#211-character-name-uniqueness)<br/>[Passwords](../design/player-and-character.md#217-passwords) | |
| `lib/custom_image.cgi`, `lib/upload_image.cgi` | 画像設定所 | `internal/character/` | [design/player-and-character.md](../design/player-and-character.md#216-profile-avatar--image-departures)<br/>[api/paths/character.json](../api/paths/character.json) | |
| `lib/reborn.cgi` | 復活の祭壇 (@巫女) | `internal/altar/`<br/>`internal/core/progression/` | [design/altar-of-rebirth.md](../design/altar-of-rebirth.md)<br/>[design/progression.md](../design/progression.md)<br/>[api/paths/character.json](../api/paths/character.json) | Lv1 転生は非存在（限界突破は `lib/god.cgi`） |
| `lib/chapel.cgi` | 礼拝堂 (@シスター) | `internal/chapel/` | [design/chapel.md](../design/chapel.md) | |
| `lib/god.cgi` | 天界 (@神) | `internal/god/` | [design/god.md](../design/god.md)<br/>[api/paths/character.json](../api/paths/character.json) | |
| `lib/u_god.cgi` | 裏天界 (@裏神) | `internal/god/` | [design/god.md](../design/god.md)<br/>[api/paths/character.json](../api/paths/character.json) | |
| `lib/medal.cgi` | メダル伯爵の城 (@メダル伯爵) | `internal/medal/`<br/>`internal/api/http/` | [design/medal.md](../design/medal.md) | |
| `lib/exile.cgi` | 荒らし追放騎士団 (@追放騎士) | `internal/exile/` | [design/exile.md](../design/exile.md) | |

### CL-05: Production, Cultivation & Monsters

- **Primary Domain Packages**: `internal/alchemy/`, `internal/monster/`, `internal/plantation/`

| Legacy Script | Role | Go Domain | Owning Docs & OpenAPI | Trap (not in docs/code) |
| :--- | :--- | :--- | :--- | :--- |
| `lib/alchemy.cgi`, `lib/_alchemy_recipe.cgi` | 錬金堂 (@トロデ) | `internal/alchemy/` | [design/alchemy.md](../design/alchemy.md)<br/>[api/openapi.json](../api/openapi.json) | |
| `lib/farm.cgi` | モンスター牧場 (@モンジィ) | `internal/monster/`<br/>`internal/api/http/` | [design/monster.md](../design/monster.md) | 作物・畑の要素は非存在 |
| `lib/plantation.cgi` | 種菜園 (@ロータス) | `internal/plantation/`<br/>`internal/api/http/` | [design/depot.md](../design/depot.md#delivery-capacity-by-caller)<br/>[api/openapi.json](../api/openapi.json) | |

### CL-06: Combat, Adventure & Dungeons

- **Primary Domain Packages**: `internal/adventure/`, `internal/boss/`, `internal/core/battle/`, `internal/core/skill/`, `internal/pvp/`, `internal/gvg/`, `internal/dungeon/`, `internal/challenge/`, `internal/party/`, `internal/runhost/`, `internal/helperquest/`

| Legacy Script | Role | Go Domain | Owning Docs & OpenAPI | Trap (not in docs/code) |
| :--- | :--- | :--- | :--- | :--- |
| `lib/vs_monster.cgi`, `lib/adventure_record.cgi` | 冒険・階層探索 | `internal/adventure/`<br/>`internal/runhost/` | [design/adventure.md](../design/adventure.md) | |
| `lib/vs_king.cgi`, `lib/_win_vs_king.cgi` | 封印の魔王 | `internal/boss/` | [design/boss.md](../design/boss.md) | |
| `lib/_battle.cgi` | コア戦闘エンジン | `internal/core/battle/` | [design/battle.md](../design/battle.md) | |
| `lib/_skill.cgi` | スキル発動エンジン | `internal/core/skill/` | [design/jobs-and-skills.md](../design/jobs-and-skills.md) | |
| `lib/vs_player.cgi` | 闘技場 (PvP) | `internal/pvp/` | [design/pvp.md](../design/pvp.md) | |
| `lib/vs_guild.cgi` | ギルド戦 (GvG) | `internal/gvg/` | [design/gvg.md](../design/gvg.md) | |
| `lib/vs_dungeon.cgi` | ダンジョン探索 | `internal/dungeon/` | [design/dungeon.md](../design/dungeon.md) | |
| `lib/vs_challenge.cgi`, `challenge.cgi` | 連戦チャレンジ | `internal/challenge/` | [design/challenge.md](../design/challenge.md)<br/>[api/paths/challenge.json](../api/paths/challenge.json) | |
| `lib/quest.cgi`, `party.cgi` | 冒険に出る・パーティ共闘 | `internal/party/`<br/>`internal/api/http/` | [architecture/transient-run-state.md](../architecture/transient-run-state.md#authority-and-ownership)<br/>[client-agent-api.md](../architecture/client-agent-api.md#entry-and-continuation) | |
| `lib/helper.cgi` | 手助けクエスト (@ミモザ) | `internal/helperquest/`<br/>`internal/api/http/` | [design/rescue-and-helper.md](../design/rescue-and-helper.md) | |

### CL-07: Social, Entertainment & Gambling

- **Primary Domain Packages**: `internal/guild/`, `internal/contest/`, `internal/eventplaza/`, `internal/lottery/`, `internal/casino/`, `internal/collection/`, `internal/notification/`, `internal/ranking/`, `internal/replay/`

| Legacy Script | Role | Go Domain | Owning Docs & OpenAPI | Trap (not in docs/code) |
| :--- | :--- | :--- | :--- | :--- |
| `lib/guild.cgi`, `lib/join_guild.cgi`, `guild_list.cgi` | ギルド協会・ギルドの部屋・勢力 | `internal/guild/`<br/>`internal/api/http/` | [design/guild.md](../design/guild.md) | |
| `lib/photo.cgi`, `contest.cgi`, `screen_shot.cgi` | 写真館・コンテスト | `internal/contest/`<br/>`internal/api/http/` | [design/photo-contest.md](../design/photo-contest.md)<br/>[api/paths/contest.json](../api/paths/contest.json) | |
| `lib/event.cgi`, `lib/_win_vs_king.cgi` | イベント広場・封印祝賀会 | `internal/eventplaza/`<br/>`internal/api/http/` | [design/eventplaza.md](../design/eventplaza.md) | |
| `lib/takarakuzi.cgi` | 宝くじ (@クラゲ) | `internal/lottery/`<br/>`internal/api/http/` | [design/lottery.md](../design/lottery.md)<br/>[design/depot.md](../design/depot.md#delivery-capacity-by-caller) | |
| `lib/lot.cgi` | 福引 (@フクスケ) | `internal/lottery/`<br/>`internal/api/http/` | [design/depot.md](../design/depot.md#delivery-capacity-by-caller) | |
| `lib/casino.cgi`, `casino.cgi`, `lib/_casino.cgi` | カジノラウンジ | `internal/casino/` | [design/casino.md](../design/casino.md) | |
| `lib/casino_slot.cgi` | スロットマシン | `internal/casino/` | [design/casino.md](../design/casino.md) | |
| `lib/casino_highlow.cgi` | ハイローゲーム | `internal/casino/` | [design/casino.md](../design/casino.md) | |
| `lib/casino_indian.cgi` | インディアンポーカー | `internal/casino/` | [design/casino.md](../design/casino.md) | |
| `lib/casino_doppel.cgi` | ドッペルゲンガー | `internal/casino/` | [design/casino.md](../design/casino.md) | |
| `lib/collection.cgi`, `lib/_add_collection.cgi`, `lib/_add_monster_book.cgi` | 図鑑コレクション | `internal/collection/` | [design/collection.md](../design/collection.md)<br/>[design/home.md](../design/home.md#observation-visibility-and-navigation) | `view_monster.cgi` は管理者用のステージ敵一覧で、図鑑ではない |
| `news.cgi` | 新聞ログ | `internal/notification/` | [design/notifications.md](../design/notifications.md)<br/>[api/paths/news.json](../api/paths/news.json) | |
| `ranking.cgi`, `week_ranking.cgi`, `job_ranking.cgi`, `legend.cgi` | サーバー各種ランキング・殿堂入り | `internal/ranking/` | [design/ranking.md](../design/ranking.md)<br/>[api/paths/ranking.json](../api/paths/ranking.json)<br/>[api/paths/legends.json](../api/paths/legends.json) | |
| `replay.cgi`, `party.cgi`, `lib/system.cgi` | 個人リプレイ再生 | `internal/replay/`<br/>`internal/api/http/` | [design/replay.md](../design/replay.md) | |

## 3. Data & Master Files Catalog (`party2/stage/`, `challenge/`, `map/`)

| Script / Directory | Contents | Target Implementation in Go & Owning Docs |
| :--- | :--- | :--- |
| `party2/stage/0.cgi` .. `27.cgi` | 通常冒険ステージ・敵・宝テーブル | `internal/stagedata/`, `internal/adventure/data/stages.json`<br/>[design/adventure.md](../design/adventure.md#stage-admission) |
| `party2/stage/king1.cgi` .. `king99.cgi` | 封印魔王ステージ・耐性テーブル | `internal/boss/catalog.go`<br/>[design/boss.md](../design/boss.md) |
| `party2/challenge/0.cgi` .. `8.cgi` | 連戦チャレンジステージ | `internal/challenge/data/challenge_tiers.json`<br/>[design/challenge.md](../design/challenge.md) |
| `party2/map/0` .. `17` | ダンジョンマップ・イベント | `internal/dungeon/catalog.go`, `internal/dungeon/native_map*.go`<br/>[native contract](../design/dungeon.md#native-map-contract), [restoration units](../design/dungeon.md#map-events-and-restoration-units) |
