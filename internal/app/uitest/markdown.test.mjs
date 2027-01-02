// The agent's Markdown and the colors of code, without a DOM.
import test from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import vm from "node:vm";
import path from "node:path";
import { fileURLToPath } from "node:url";

const ctx = {};
vm.runInNewContext(readFileSync(path.join(path.dirname(fileURLToPath(import.meta.url)), "..", "ui", "markdown.js"), "utf8"), ctx);
const VR = ctx.VR;
const json = x => JSON.parse(JSON.stringify(x));
test("a checklist's boxes know their lines, and are ticked there", () => {
  const text = "# Plan\r\n\r\n- [ ] unit\r\n  - [x] deep\n> - [ ] quoted\n\n```\n- [ ] code\n```\n1. [ ] last\n- [] no\n- [ ]\n", marks = n => typeof n === "string" ? [] : [...(n[0] === "mark" ? [[n[1].at, n[1].done]] : []), ...n.slice(2).flatMap(marks)];
  const tree = VR.checklist(text);
  assert.deepStrictEqual(json(tree.flatMap(marks)), [[2, false], [3, true], [4, false], [9, false]]);
  assert.ok(!/[\uE000\uE001]/.test(JSON.stringify(tree)), "no sign of the numbers is left");
  const without = n => typeof n === "string" ? n : [n[0], n[0] === "mark" ? { done: n[1].done } : n[1], ...n.slice(2).map(without)];
  assert.deepStrictEqual(json(tree.map(without)), json(VR.markdown(text)));
  assert.equal(VR.tickAt(text, 2, true), text.replace("- [ ] unit", "- [x] unit"));
  assert.equal(VR.tickAt(text, 3, false), text.replace("[x] deep", "[ ] deep"));
  assert.equal(VR.tickAt(text, 9, true), text.replace("1. [ ]", "1. [x]"));
  assert.equal(VR.tickAt(text, 0, true), null);
  assert.deepStrictEqual(json(VR.ticked(text)), { done: 1, all: 4 });
});
const is = (text, want) => assert.deepStrictEqual(JSON.parse(JSON.stringify(VR.markdown(text))), want, text);
const p = (...kids) => ["p", {}, ...kids];
const link = (page, ...kids) => ["a", { page }, ...(kids.length ? kids : [page])];

test("the words of a line", () => {
  is("a **b** `c` *d* _e_ ~~f~~ __g__", [p("a ", ["b", {}, "b"], " ", ["code", {}, "c"], " ", ["em", {}, "d"], " ", ["em", {}, "e"], " ", ["s", {}, "f"], " ", ["b", {}, "g"])]);
  is("**bold with `code`**", [p(["b", {}, "bold with ", ["code", {}, "code"]])]);
  is("snake_case_name and 2 * 3 * 4 and __init__x", [p("snake_case_name and 2 * 3 * 4 and __init__x")]);
  is("`**not bold**` and \\*neither\\*", [p(["code", {}, "**not bold**"], " and *neither*")]);
  is("``a ` b``", [p(["code", {}, "a ` b"])]);
  is("an **unfinished", [p("an **unfinished")]);
  is("two\nlines", [p("two\nlines")]);
});

test("links open only web pages", () => {
  is("[docs](https://a.b/c_(d)) here", [p(link("https://a.b/c_(d)", "docs"), " here")]);
  is("See https://a.b/c?d=e_f_g. Then", [p("See ", link("https://a.b/c?d=e_f_g"), ". Then")]);
  is("(<https://a.b>)", [p("(", link("https://a.b"), ")")]);
  is("[total.js](src/total.js) [x](javascript:alert(1)) [y](file:///etc/passwd)", [p("total.js x y")]);
  is("[https://a.b](https://c.d)", [p(link("https://c.d", "https://a.b"))]);
});

test("a file to show", () => {
  const show = (file, name) => ["show", { file }, name];
  is("![Sales](chart.svg)", [p(show("chart.svg", "Sales"))]);
  is("Look: ![a **b**](C:\\Users\\Jo Doe\\x_y_z (1).png) here", [p("Look: ", show("C:\\Users\\Jo Doe\\x_y_z (1).png", "a **b**"), " here")]);
  is('![](</home/jo/my page.html> "Title")', [p(show("/home/jo/my page.html", "my page.html"))]);
  is("![badge](https://a.b/c.png) [![in](a.png)](https://a.b)", [p(link("https://a.b/c.png", "badge"), " ", link("https://a.b", "in"))]);
  is("`![x](y.png)` ![unfinished](y.p", [p(["code", {}, "![x](y.png)"], " ![unfinished](y.p")]);
  is("- ![x](a.png)", [["ul", {}, ["li", {}, show("a.png", "x")]]]);
});

test("blocks", () => {
  is("# One\ntext\n\n---\n> a\n> b", [["h3", {}, "One"], p("text"), ["hr", {}], ["blockquote", {}, p("a\nb")]]);
  is("```JS\nlet a;\n\n**x**\n```\nafter", [["src", { lang: "js", text: "let a;\n\n**x**" }], p("after")]);
  is("```\nstill being written", [["src", { lang: "", text: "still being written" }]]);
  is("````md\n```\nin\n```\n````", [["src", { lang: "md", text: "```\nin\n```" }]]);
});

test("lists, in lists too", () => {
  is("- a\n- b\n  - c\n  - d\n- e", [["ul", {}, ["li", {}, "a"], ["li", {}, "b", ["ul", {}, ["li", {}, "c"], ["li", {}, "d"]]], ["li", {}, "e"]]]);
  is("3. a\n4. b", [["ol", { start: 3 }, ["li", {}, "a"], ["li", {}, "b"]]]);
  is("1. a\n   ```go\n   x := 1\n   ```\n2. b", [["ol", {}, ["li", {}, "a", ["src", { lang: "go", text: "x := 1" }]], ["li", {}, "b"]]]);
  is("1. a\n\n2. b\n\nafter", [["ol", {}, ["li", {}, "a"], ["li", {}, "b"]], p("after")]);
  is("- [ ] a\n- [x] b", [["ul", {}, ["li", { class: "todo" }, ["mark", { done: false }], "a"], ["li", { class: "todo" }, ["mark", { done: true }], "b"]]]);
  is("text\n- a", [p("text"), ["ul", {}, ["li", {}, "a"]]]);
});

test("tables", () => {
  is("| a | b |\n|---|--:|\n| 1 | `x|y` |\n| 2 |\n\nafter", [["table", {}, ["thead", {}, ["tr", {}, ["th", {}, "a"], ["th", { class: "r" }, "b"]]],
    ["tbody", {}, ["tr", {}, ["td", {}, "1"], ["td", { class: "r" }, ["code", {}, "x|y"]]], ["tr", {}, ["td", {}, "2"], ["td", { class: "r" }]]]], p("after")]);
  is("a | b\nno table", [p("a | b\nno table")]);
});

test("every text ends, and none is lost", () => {
  const signs = ["*", "**", "_", "`", "```", "\n", "\n\n", "- ", "1. ", "  ", "|", "|-|", "[", "](", ")", "> ", "# ", "a", "é", "~~", "<https://a.b>", "\\", "\t"];
  let seed = 7;
  const next = n => { seed = (seed * 1103515245 + 12345) % 2147483648; return seed % n; };
  for (let i = 0; i < 4000; i++) {
    const text = Array.from({ length: 1 + next(24) }, () => signs[next(signs.length)]).join("");
    const flat = n => typeof n === "string" ? n : n[0] === "src" ? n[1].text : n.slice(2).map(flat).join("");
    const got = VR.markdown(text).map(flat).join("");
    // The letters that stay: those of a language's name or a link's address are elsewhere.
    if (!/```|\]\(/.test(text)) assert.equal((got.match(/é/g) || []).length, (text.match(/é/g) || []).length, JSON.stringify(text));
  }
  const long = "**a ".repeat(3000) + "_b ".repeat(3000) + "[c".repeat(3000), t0 = Date.now();
  VR.markdown(long);
  assert.ok(Date.now() - t0 < 2000, "a long unfinished text is quick");
});

test("code in colors", () => {
  const got = (code, lang) => JSON.parse(JSON.stringify(VR.paint(code, lang)));
  assert.deepEqual(got('const a = total("x", 12); // sum', "js"), [["k", "const"], " a = ", ["f", "total"], "(", ["s", '"x"'], ", ", ["n", "12"], "); ", ["c", "// sum"]]);
  assert.deepEqual(got("if [ $# -gt 0 ]; then # go", "bash"), [["k", "if"], " [ $# -gt ", ["n", "0"], " ]; ", ["k", "then"], " ", ["c", "# go"]]);
  assert.deepEqual(got('{"a": "b", "c": true}', "json"), ["{", ["f", '"a"'], ": ", ["s", '"b"'], ", ", ["f", '"c"'], ": ", ["k", "true"], "}"]);
  assert.deepEqual(got("+a\n-b\n c", "diff"), [["add", "+a"], "\n", ["del", "-b"], "\n", " c"]);
  assert.deepEqual(got("SELECT 1", "sql"), [["k", "SELECT"], " ", ["n", "1"]]);
  assert.deepEqual(got("plain words", ""), ["plain words"]);
  for (const [code, lang] of [["func main() { s := `a\nb` }", "go"], ["let c = 'a'; fn f<'a>(x: &'a str) {}", "rust"], ['x = """a\nb"""  # c', "py"], ["/* open", "css"], ['"open', "js"]])
    assert.equal(VR.paint(code, lang).map(x => typeof x === "string" ? x : x[1]).join(""), code, "nothing is lost in " + lang);
  assert.equal(VR.langOf("a/b/Total.test.TS"), "ts");
  assert.equal(VR.langOf("Dockerfile"), "dockerfile");
});
