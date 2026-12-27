// What typed text means, without a page: every shape of command, the spellings that are equal, and the text that must not be said aloud.
import { expect, test } from "@playwright/test";
import { aim, readText, written, type Bound, type Offer, type Reading, type Slot } from "../src/command";

const row = (value: unknown, name: string, fact = "") => ({ value, name, text: `${name}${fact}` });
const listed = (name: string, rows: Slot["rows"], required = true): Slot => ({ name, label: name, kind: "listed", required, rows });
const typed = (name: string, kind: "number" | "who" | "words", required = true): Slot => ({ name, label: name, kind, required, rows: [] });
const offer = (action: string, names: string[], slots?: Slot[] | Offer["slots"], extra: Partial<Offer> = {}): Offer => ({
  action, label: action, names, fixed: {}, slots: Array.isArray(slots) ? () => slots : slots, ...extra,
});

const goods = [row("w1", "ヒノキの棒", " 20G"), row("w2", "竹の槍", " 60G"), row("w3", "竹の槍 改", " 90G")];
const held = [row("i1", "やくそう"), row("i2", "剣", " +1"), row("i3", "剣", " +2")];
const offers: Offer[] = [
  offer("enter", ["いどう", "Go to"], [listed("destination", [row("bank", "銀行"), row("shop", "武器屋")])]),
  offer("buy", ["かう", "Buy"], [listed("item", goods)]),
  offer("buy_many", ["まとめてかう"]),
  offer("sell", ["うる"], [listed("item", held)]),
  offer("list", ["しゅっぴん"], [listed("item", held), typed("price", "number")]),
  offer("deposit", ["あずける"], [typed("amount", "number")]),
  offer("send_item", ["おくる"], [listed("item", held), typed("to", "who")]),
  offer("send_money", ["おくる"], [typed("amount", "number"), typed("to", "who")]),
  offer("whisper", ["ささやき"], [typed("to", "who"), typed("text", "words")]),
  offer("look", ["しらべる"], []),
  offer("inspect", ["しらべる"], [typed("who", "who", false)]),
  offer("shot", ["すくしょ"], [typed("title", "words", false)]),
  offer("attack", ["こうげき"], [listed("target", [row("a", "スライムA"), row("b", "スライムB")], false)]),
  offer("join_arena", ["さんか"], [listed("room", [row("r1", "しあい")])]),
  offer("join_party", ["さんか"], [listed("party", [row("p1", "たんけん")])]),
  offer("solo", ["ダンジョン"]),
  offer("party", ["ダンジョン"]),
  offer("password", ["ぱすわーど"], undefined, { secret: true }),
  offer("tool", ["アラカルト"], (chosen) => [
    listed("tool", [row("herb", "薬草"), row("door", "とびら")]),
    ...(chosen.tool === "herb" ? [listed("on", [row("h", "まほこ")])] : []),
  ]),
];
/** A reading in one line: what runs with what, or what is asked. */
const say = (reading: Reading): string => {
  switch (reading.kind) {
    case "ready": return `${reading.offer.action} ${JSON.stringify(reading.params)}`;
    case "pick": return `${reading.of ?? "command"}? ${reading.picks.map((pick) => (reading.of ? pick.text : pick.bound.offer.label)).join("|")}`;
    case "missing": return `${reading.of}!`;
    case "form": return `form ${reading.offer.action} [${reading.keep}]`;
    default: return reading.kind;
  }
};

const cases: [text: string, means: string][] = [
  ["", "empty"], [" 　", "empty"],
  ["こんにちは", "speech"], ["値段は＠20Gかな", "speech"], ["a@b.example", "speech"], ["1 > 0", "speech"],
  // One listed input, in every equal spelling and by its label.
  ["＠かう>ヒノキの棒", 'buy {"item":"w1"}'], ["@かう＞ヒノキの棒", 'buy {"item":"w1"}'], ["　＠かう　ヒノキの棒　", 'buy {"item":"w1"}'], ["＠buy>ヒノキの棒", 'buy {"item":"w1"}'],
  ["＠go to>銀行", 'enter {"destination":"bank"}'], ["＠かう>ヒノキの棒 20G", 'buy {"item":"w1"}'],
  ["＠かう>竹の槍", 'buy {"item":"w2"}'], ["＠かう>竹の槍 改", 'buy {"item":"w3"}'], // the longer name wins
  // What is still open.
  ["＠", `command? ${offers.map((o) => o.label).join("|")}`], ["＠か", "command? buy|buy_many|join_arena|join_party"], ["＠かつ>ヒノキの棒", "command? "],
  ["＠かう", "item? ヒノキの棒 20G|竹の槍 60G|竹の槍 改 90G"], ["＠かう>竹", "item? 竹の槍 60G|竹の槍 改 90G"], ["＠かう>斧", "item? "], ["＠かう>ヒノキの棒 すぐに", "extra"],
  ["＠うる>剣", "item? 剣 +1|剣 +2"], // two things of one name
  ["＠あずける", "amount!"], ["＠あずける>たくさん", "amount!"], ["＠あずける>-5", "amount!"], ["＠あずける>１００", 'deposit {"amount":100}'], ["＠あずける>100 G", "extra"],
  // Two inputs.
  ["＠しゅっぴん>やくそう 50", 'list {"item":"i1","price":50}'], ["＠しゅっぴん>やくそう", "price!"],
  ["＠ささやき>まほこ ひみつ だよ", 'whisper {"to":"まほこ","text":"ひみつ だよ"}'], ["＠ささやき>まほこ", "text!"], ["＠ささやき", "to!"],
  ["ひみつ＠ささやき>まほこ", 'whisper {"to":"まほこ","text":"ひみつ"}'],
  // A later input can depend on an earlier one.
  ["＠アラカルト>薬草 まほこ", 'tool {"tool":"herb","on":"まほこ"}'.replace('"まほこ"', '"h"')], ["＠アラカルト>薬草", "on? まほこ"], ["＠アラカルト>とびら", 'tool {"tool":"door"}'],
  // Optional inputs are asked only after a >.
  ["＠こうげき", "attack {}"], ["＠こうげき>", "target? スライムA|スライムB"], ["＠こうげき>スライムB", 'attack {"target":"b"}'], ["＠すくしょ", "shot {}"], ["＠すくしょ>記念 写真", 'shot {"title":"記念 写真"}'],
  // Shared names.
  ["＠しらべる", "look {}"], ["＠しらべる>", "who!"], ["＠しらべる>まほこ", 'inspect {"who":"まほこ"}'],
  ["＠おくる", "command? send_item|send_money"], ["＠おくる>100 まほこ", 'send_money {"amount":100,"to":"まほこ"}'], ["＠おくる>やくそう まほこ", 'send_item {"item":"i1","to":"まほこ"}'], ["＠おくる>やく", "item? やくそう"], ["＠おくる>やくそう", "to!"],
  ["＠さんか", "room? しあい|たんけん"], ["＠さんか>たんけん", 'join_party {"party":"p1"}'], ["＠さんか>ない", "room? "],
  ["＠ダンジョン", "command? solo|party"], ["＠まとめてかう>やくそう", "form buy_many [＠まとめてかう>やくそう]"],
  // Not said aloud.
  ["これ＠かう>ヒノキの棒", "held"], ["次は＠こうげき", "held"], ["ひみつ＠ささやき>", "held"], ["ひみつ＠てがみ>まほこ", "held"], ["ひみつ＠ささやき>まほこ ね", 'held'],
  ["＠ぱすわーど>hunter2", "form password [＠ぱすわーど]"], ["＠ぱすわーど hunter2", "form password [＠ぱすわーど]"], ["＠ぱすわーどh", "form password [＠ぱすわーど]"],
];

for (const [text, means] of cases) test(`reads "${text}"`, () => expect(say(readText(text, offers))).toBe(means));

test("commands are listed by the name to type and what they do", () => {
  const reading = readText("＠おくる", [...offers.filter((o) => o.names[0] === "おくる"), offer("はなす", ["はなす"], [])]);
  expect(reading.kind === "pick" && reading.picks.map((pick) => pick.text)).toEqual(["＠おくる send_item", "＠おくる send_money"]);
  const all = readText("＠", [offer("はなす", ["はなす"], [])]);
  expect(all.kind === "pick" && all.picks.map((pick) => pick.text)).toEqual(["＠はなす"]);
});

test("a chosen row keeps its value until its text is edited", () => {
  const reading = readText("＠うる>剣", offers);
  if (reading.kind !== "pick") throw new Error(reading.kind);
  const second = reading.picks[1]!.bound;
  expect(second.text).toBe("＠うる>剣");
  expect(say(readText(second.text, offers, second))).toBe('sell {"item":"i3"}');
  expect(say(readText("＠うる>けん", offers, second))).toBe("item? ");
});

test("a password command chosen from the list keeps nothing typed after it either", () => {
  const reading = readText("＠ぱ", offers);
  if (reading.kind !== "pick") throw new Error(reading.kind);
  const chosen = reading.picks[0]!.bound;
  expect(chosen.text).toBe("＠ぱすわーど");
  for (const more of ["h", ">hunter2", " hunter2"]) expect(say(readText(chosen.text + more, offers, chosen))).toBe("form password [＠ぱすわーど]");
});

test("text added to a chosen row can name another one", () => {
  const pick = (text: string) => (readText(text, offers) as Extract<Reading, { kind: "pick" }>).picks[0]!.bound;
  const spear = pick("＠かう>竹");
  expect(say(readText(spear.text, offers, spear))).toBe('buy {"item":"w2"}');
  expect(say(readText(`${spear.text} 改`, offers, spear))).toBe('buy {"item":"w3"}');
  const priced = [offer("list", ["しゅっぴん"], [listed("item", goods), typed("price", "number")])];
  const first = (readText("＠しゅっぴん>竹", priced) as Extract<Reading, { kind: "pick" }>).picks[0]!.bound;
  expect(say(readText(`${first.text}60`, priced, first))).toBe('list {"item":"w2","price":60}');
  expect(say(readText(`${first.text}改 60`, priced, first))).toBe('list {"item":"w3","price":60}');
});

test("a chosen command keeps its place among others of its name, and each choice asks for the next", () => {
  const pick = (reading: Reading, n: number): Bound => (reading as Extract<Reading, { kind: "pick" }>).picks[n]!.bound;
  const money = pick(readText("＠おくる", offers), 1);
  expect(money.text).toBe("＠おくる>");
  expect(say(readText(`${money.text}5 まほこ`, offers, money))).toBe('send_money {"amount":5,"to":"まほこ"}');
  const item = pick(readText("＠おくる>やく", offers), 0);
  expect(item.text).toBe("＠おくる>やくそう ");
  expect(say(readText(item.text, offers, item))).toBe("to!");
  expect(say(readText(`${item.text}まほこ`, offers, item))).toBe('send_item {"item":"i1","to":"まほこ"}');
  expect(say(readText(pick(readText("＠ダンジョン", offers), 1).text, offers, pick(readText("＠ダンジョン", offers), 1)))).toMatch(/^form party/);
});

test("a pressed name becomes the target of the command in the box", () => {
  const press = (text: string, name: string, value?: unknown, bound?: Bound) => {
    const aimed = aim(text, offers, { name, value }, bound);
    return aimed && `${aimed.text} = ${say(readText(aimed.text, offers, aimed))}`;
  };
  expect(press("＠こうげき>", "スライムB", "b")).toBe('＠こうげき>スライムB = attack {"target":"b"}');
  expect(press("＠こうげき", "スライムB", "b")).toBe('＠こうげき>スライムB = attack {"target":"b"}');
  expect(press("＠こうげき>スライムA", "スライムB", "b")).toBe('＠こうげき>スライムB = attack {"target":"b"}'); // another target
  expect(press("＠ささやき", "まほこ")).toBe("＠ささやき>まほこ  = text!");
  expect(press("＠ささやき>ナイト ひみつ だよ", "まほこ")).toBe('＠ささやき>まほこ ひみつ だよ = whisper {"to":"まほこ","text":"ひみつ だよ"}');
  expect(press("＠おくる>やくそう ", "まほこ")).toBe('＠おくる>やくそう まほこ = send_item {"item":"i1","to":"まほこ"}');
  expect(press("＠しらべる", "まほこ")).toBe('＠しらべる>まほこ = inspect {"who":"まほこ"}');
  expect(press("＠かう", "まほこ")).toBeUndefined();
  expect(press("こんにちは", "まほこ")).toBeUndefined();
  expect(press("", "まほこ")).toBeUndefined();
  // A name that looks like syntax still reaches its owner.
  expect(press("＠ささやき", "a>b c")).toBe("＠ささやき>a>b c  = text!");
  const odd = aim("＠ささやき", offers, { name: "a>b" })!;
  expect(say(readText(`${odd.text}ひみつ`, offers, odd))).toBe('whisper {"to":"a>b","text":"ひみつ"}');
});

test("a listed thing writes its command, whatever its name contains", () => {
  const sell = offers.find((o) => o.action === "sell")!;
  const second = written(sell, { item: "i3" }, "剣 +2");
  expect(second.text).toBe("＠うる>剣");
  expect(say(readText(second.text, offers, second))).toBe('sell {"item":"i3"}');
  const room = written(offers.find((o) => o.action === "join_arena")!, { room: "r9" }, "a > b ＠c");
  expect(say(readText(room.text, offers, room))).toBe('join_arena {"room":"r9"}');
  expect(written(offers.find((o) => o.action === "look")!, {}, "").text).toBe("＠しらべる");
});

test("a row or button without an input to name writes the bare command, and an amount its digits", () => {
  const collect = offer("withdraw", ["ひきだす"], [listed("item", held, false)]);
  const bare = written(collect, {}, "うけとる");
  expect(bare.text).toBe("＠ひきだす");
  expect(say(readText(bare.text, [collect], bare))).toBe("withdraw {}");
  const amount = written(offers.find((o) => o.action === "deposit")!, { amount: 1000 }, "1000G");
  expect(amount.text).toBe("＠あずける>1000");
  expect(say(readText(amount.text, offers))).toBe('deposit {"amount":1000}'); // as typed by hand
  expect(written(offers.find((o) => o.action === "buy")!, { item: "w1", shop_type: "weapon" }, "").params).toEqual({ item: "w1" }); // only what the box asks for
});

test("words written before a whisper stay when another player is pressed", () => {
  const press = (text: string, name: string, bound?: Bound) => aim(text, offers, { name }, bound);
  const other = press("ひみつ だよ＠ささやき>ナイト", "まほこ")!;
  expect(other.text).toBe("ひみつ だよ＠ささやき>まほこ");
  expect(say(readText(other.text, offers, other))).toBe('whisper {"to":"まほこ","text":"ひみつ だよ"}');
  expect(press("ひみつ＠ささやき>", "まほこ")?.text).toBe("ひみつ＠ささやき>まほこ");
  const spaced = press("ひみつ＠ささやき>ナイト", "a b")!;
  expect(say(readText(spaced.text, offers, spaced))).toBe('whisper {"to":"a b","text":"ひみつ"}');
});

test("the target alone is replaced, however the command was written", () => {
  const press = (text: string, name: string, value?: unknown) => aim(text, offers, { name, value })?.text;
  expect(press("＠こうげき スライムA", "スライムB", "b")).toBe("＠こうげき>スライムB");
  expect(press("＠おくる>やくそう まほこ", "ナイト")).toBe("＠おくる>やくそう ナイト");
  expect(press("＠おくる>100 まほこ", "ナイト")).toBe("＠おくる>100 ナイト");
  const odd = aim("＠ささやき", offers, { name: "a>b c" })!;
  expect(say(readText(`${odd.text} `, offers, odd))).toBe("text!"); // a space is not yet a word
});
