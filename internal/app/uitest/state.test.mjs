// The state test: replays the recorded events into state.js and compares the
// conversation it built with the one opencode reports for the same session.
import test from "node:test";
import assert from "node:assert/strict";
import { readdirSync, readFileSync } from "node:fs";
import vm from "node:vm";
import path from "node:path";
import { fileURLToPath } from "node:url";

const here = path.dirname(fileURLToPath(import.meta.url));
const data = f => readFileSync(path.join(here, "..", "testdata", f), "utf8");

// state.js has no DOM; it runs in a bare context and leaves VR behind.
const ctx = {};
vm.runInNewContext(readFileSync(path.join(here, "..", "ui", "state.js"), "utf8"), ctx);
const VR = ctx.VR;

test("every script of the interface parses", () => {
  const ui = path.join(here, "..", "ui"), files = readdirSync(ui).filter(f => f.endsWith(".js"));
  assert.ok(files.length > 5);
  for (const f of files) new vm.Script(readFileSync(path.join(ui, f), "utf8"), { filename: f });
});

const events = data("events.jsonl").trim().split("\n").map(l => JSON.parse(l));
const fetched = JSON.parse(data("messages.json")).data;

// Replay every event into a task that knows nothing yet.
const replay = () => {
  const state = VR.newState();
  const sid = events.find(e => e.data && e.data.sessionID).data.sessionID;
  state.tasks[sid] = { id: sid, msgs: [], asks: [], syncedAt: 0 };
  for (const e of events) VR.applyEvent(state, e);
  return { state, sid, task: state.tasks[sid] };
};

const textOf = parts => parts.filter(p => p.type === "text").map(p => p.text).join("");
const toolOf = p => p.state;
// Values built inside the VM context have another realm's prototypes, so compare
// them through JSON, which lands everything back in this realm.
const same = (a, b, msg) => assert.deepStrictEqual(JSON.parse(JSON.stringify(a)), JSON.parse(JSON.stringify(b)), msg);

test("replayed events build the same conversation opencode reports", () => {
  const { task } = replay();
  // messages.json is newest first; the replay arrives oldest first.
  const expected = fetched.filter(m => m.type !== "idle").reverse(); // user first
  assert.equal(task.msgs.length, expected.length);
  for (const [i, want] of expected.entries()) {
    const got = task.msgs[i];
    assert.equal(got.id, want.id, "message " + i + " id");
    if (want.type === "user") {
      assert.equal(got.kind, "user");
      assert.equal(got.text, want.text);
      continue;
    }
    assert.equal(got.kind, "assistant");
    const gotParts = got.content.filter(p => p.type === "reasoning" || p.type === "text");
    const wantParts = want.content.filter(p => p.type === "reasoning" || p.type === "text");
    same(gotParts.map(p => p.type), wantParts.map(p => p.type), "message " + i + " part order");
    for (const [j, p] of gotParts.entries()) assert.equal(p.text, wantParts[j].text, "message " + i + " part " + j);
    const gotTools = got.content.filter(p => p.type === "tool");
    const wantTools = want.content.filter(p => p.type === "tool");
    assert.equal(gotTools.length, wantTools.length, "message " + i + " tool count");
    for (const [j, t] of gotTools.entries()) {
      const w = toolOf(wantTools[j]);
      assert.equal(t.name, wantTools[j].name, "message " + i + " tool " + j + " name");
      assert.equal(t.state.status, w.status, "message " + i + " tool " + j + " status");
      same(t.state.input, w.input, "message " + i + " tool " + j + " input");
      assert.equal(textOf(t.state.content), textOf(w.content), "message " + i + " tool " + j + " output");
    }
  }
});

test("the edit tool's patch carries the diff and is parsed into numbered lines", () => {
  const { task } = replay();
  const edit = task.msgs.flatMap(m => m.content || []).find(p => p.type === "tool" && p.name === "edit");
  const file = edit.state.metadata.files[0];
  assert.ok(file.patch.length, "the patch is there");
  const lines = VR.parsePatch(file.patch); // the "Index:" header style
  assert.ok(lines.length, "it parses into lines");
  assert.ok(lines.every(l => ["+", "-", " "].includes(l.k)), "every line is +, - or context");
  // Old and new numbers climb through the hunks.
  let oldSeen = [], newSeen = [];
  for (const l of lines) {
    if (l.old != null) oldSeen.push(l.old);
    if (l.now != null) newSeen.push(l.now);
  }
  assert.deepEqual(oldSeen, oldSeen.slice().sort((a, b) => a - b), "old numbers ascend");
  assert.deepEqual(newSeen, newSeen.slice().sort((a, b) => a - b), "new numbers ascend");
  const plus = lines.filter(l => l.k === "+"), minus = lines.filter(l => l.k === "-");
  assert.equal(plus.length, file.additions, "added lines count matches metadata");
  assert.equal(minus.length, file.deletions, "removed lines count matches metadata");
});

test("a git-style patch (diff --git) parses the same way", () => {
  const diff = JSON.parse(data("vcsdiff.json"));
  const entries = diff.data || diff;
  const file = (Array.isArray(entries) ? entries : Object.values(entries))[0];
  if (!file || !file.patch) return; // nothing to check; the test stays green
  const lines = VR.parsePatch(file.patch);
  assert.ok(lines.every(l => l.k === "+" || l.k === "-" || l.k === " "));
  assert.ok(!lines.some(l => /^(diff --git|index |[A-Za-z]+:|@@)/.test(l.text)), "headers are not lines");
});

test("an unknown event changes nothing", () => {
  const { state, sid, task } = replay();
  const before = JSON.stringify(state);
  VR.applyEvent(state, { type: "session.whatever.new", created: Date.now(), data: { sessionID: sid, anything: [1, 2] } });
  assert.equal(JSON.stringify(state), before, "state untouched");
  // An event for a session we don't know is dropped too.
  VR.applyEvent(state, { type: "session.text.delta", created: Date.now(), data: { sessionID: "ses_unknown", delta: "hi" } });
  assert.equal(JSON.stringify(state), before);
  assert.equal(task.msgs.length, 5); // 1 user + 4 assistant
});

test("tool titles name the file relative to the project folder", () => {
  const dir = "C:\\code\\shop";
  const read = { name: "read", state: { status: "completed", input: { path: "C:\\code\\shop\\src\\sum.js" } } };
  same(VR.toolTitle(dir, read), { verb: "Read", what: "src/sum.js" });
  const shell = { name: "bash", state: { status: "running", input: { command: "node -e \"console.log(1)\"" } } };
  same(VR.toolTitle(dir, shell), { verb: "Running", what: "node -e \"console.log(1)\"" });
});

test("a question of a subagent waits on the task on top, next to the task's own", () => {
  const { state, sid, task } = replay();
  const send = (type, d) => VR.applyEvent(state, { type, data: d });
  send("session.created", { sessionID: "child", parentID: sid });
  send("permission.asked", { id: "p1", sessionID: sid, action: "shell", resources: ["ls"] });
  send("permission.asked", { id: "p2", sessionID: "child", action: "shell", resources: ["pwd"] });
  assert.equal(task.asks.map(a => a.id).join(), "p1,p2");
  send("permission.replied", { sessionID: "child", requestID: "p2", decision: "once" });
  assert.equal(task.asks.map(a => a.id).join(), "p1");
});

test("a question of the agent waits until it is answered or skipped", () => {
  const { state, sid, task } = replay();
  const send = (type, data) => VR.applyEvent(state, { type, data });
  const form = { id: "frm_1", sessionID: sid, title: "Questions", metadata: { kind: "question", tool: { messageID: "m", id: "c1" } }, fields: [{ key: "q0", title: "Color", description: "Which color?", type: "string", options: [{ value: "Red", label: "Red" }], custom: true }] };
  send("form.created", { form });
  send("form.created", { form });
  assert.equal(task.asks.length, 1);
  assert.equal(VR.statusOf(task), "needs-you");
  same([task.asks[0].resources[0], task.asks[0].source.id], ["Which color?", "c1"]);
  send("form.replied", { id: "frm_1", sessionID: sid, answer: { q0: "Red" } });
  assert.equal(task.asks.length, 0);
  send("session.created", { sessionID: "child", parentID: sid });
  send("form.created", { form: { ...form, id: "frm_2", sessionID: "child" } });
  assert.equal(task.asks.length, 1, "a subagent's is its task's");
  send("form.cancelled", { id: "frm_2", sessionID: "child" });
  assert.equal(task.asks.length, 0);
});

test("the questions of a form, and what can answer them", () => {
  const req = { fields: [{ key: "a", type: "boolean" }, { key: "b", type: "string", when: [{ key: "a", op: "eq", value: true }] }, { key: "c", type: "string", hidden: true }] };
  same(VR.fieldsOf(req, {}).map(f => f.key), ["a"]);
  same(VR.fieldsOf(req, { a: true }).map(f => f.key), ["a", "b"]);
  same(VR.choicesOf({ type: "boolean" }).map(c => c.value), [true, false]);
  const options = [{ value: "x", label: "x" }];
  same([{ type: "string" }, { type: "string", options }, { type: "string", options, custom: true }, { type: "multiselect", options, custom: true }, { type: "boolean" }, { type: "external", url: "u" }].map(VR.canWrite), [true, false, true, true, false, false]);
  same(["12", "1,5", "no", ""].map(t => VR.written({ type: "number" }, t) ?? null), [12, 1.5, null, null]);
  same(["12", "1.5"].map(t => VR.written({ type: "integer" }, t) ?? null), [12, null]);
  same([VR.written({ type: "string" }, "Green"), VR.written({ type: "multiselect" }, "Green")], ["Green", ["Green"]]);
});

test("a question that was answered says what was chosen", () => {
  const tool = { name: "question", state: { status: "completed", input: { questions: [{ question: "Which color?" }, { question: "Which parts?" }] }, content: [], metadata: { answers: [["Red"], ["Top", "Base"]] } } };
  same(VR.toolTitle("/p", tool), { verb: "Asked", what: "Which color? and 1 more" });
  same(VR.toolResult("/p", tool).out, ["Which color?", "  Red", "", "Which parts?", "  Top, Base"]);
  tool.state.metadata = { answers: [["Red"]] };
  assert.equal(VR.toolResult("/p", tool).detail, "Red");
});

test("what a call gave is worked out once, until the call changes", () => {
  const call = { type: "tool", id: "c", name: "shell", state: { status: "running", input: { command: "go test" }, content: [{ text: "3 passed" }] } };
  const first = VR.toolBrief("/p", call), whole = VR.toolResult("/p", call);
  assert.equal(VR.toolBrief("/p", call), first);
  assert.equal(VR.toolResult("/p", call), whole);
  assert.equal(first.detail, "");
  call.state.status = "completed"; // as an event does it
  const done = VR.toolBrief("/p", call);
  assert.equal(done.detail, "3 passed");
  assert.notEqual(done.n, first.n);
  call.state.content = [{ text: "4 passed" }];
  assert.equal(VR.toolBrief("/p", call).detail, "4 passed");
  assert.notEqual(VR.toolBrief("/elsewhere", call).n, VR.toolBrief("/p", call).n);
});

test("both versions are said, and which one to update", () => {
  const S = { hosts: { version: "v0.10.4" } }, says = (version, older) => VR.versionSays(S, { version, older });
  same([says("", ""), says("v0.10.4", ""), says("v0.10.2", "there"), says("v0.11.0", "here")],
    ["", "Vramless 0.10.4", "Vramless 0.10.2, older than here. Update it there", "Vramless 0.11.0, newer than 0.10.4 here. Update this one"]);
});

test("the side panel is between its first size and a third of the window", () => {
  same([[300, 1920], [560, 1920], [900, 1920], [560, 1100]].map(([w, win]) => VR.fitPanel(w, win)), [420, 560, 640, 420]);
  same([{ wide: null, prefs: {} }, { wide: null, prefs: { panel: 560 } }, { wide: 500, prefs: { panel: 560 } }].map(VR.panelWide), [420, 560, 500]);
});

test("checks are summed up, the ones to look at first", () => {
  const c = (name, state, how, more) => ({ name, state, how, ...more });
  const some = [c("b", "pass"), c("a", "pass", "", { workflow: "ci" }), c("s", "pass", "skipped"), c("q", "pending", "queued"), c("r", "pending", "running"), c("f", "fail")], of = (...l) => { const { is, title, sub } = VR.checksOf(l); return [is, title, sub]; };
  same(of(...some), ["fail", "1 check didn't pass", "1 failed, 1 running, 1 waiting, 2 passed, 1 skipped"]);
  same(VR.checksOf(some).list.map(x => x.name), ["f", "r", "q", "b", "a", "s"]);
  same(of(some[0], some[3]), ["running", "Checks are running", "1 waiting, 1 passed"]);
  same(of(some[0], some[1]), ["pass", "All checks passed", "2 passed"]);
  const at = Date.parse("2026-12-28T10:02:05Z"), started = "2026-12-28T10:00:00Z";
  same([c("r", "pending", "running", { started }), c("r", "pending", "running"), c("p", "pass", "", { started, done: "2026-12-28T10:00:48Z" }), c("p", "pass"), c("q", "pending", "queued"), c("x", "fail", "", { started, done: "2026-12-28T11:04:00Z" })].map(x => VR.checkSays(x, at)),
    ["2m 5s", "Running", "48s", "Passed", "Waiting", "1h 4m"]);
});

test("a pull request is read again while something moves, and keeps what is being saved", () => {
  const now = Date.parse("2026-12-28T10:10:00Z"), p = (more) => ({ repo: "a/b", n: 1, state: "open", updated: "2026-12-28T10:00:00Z", checks: [], title: "T", body: "B", ...more });
  same([p(), p({ updated: "2026-12-28T10:09:00Z" }), p({ checks: [{ state: "pending" }] }), p({ state: "merged", checks: [{ state: "pending" }] }), null].map(x => VR.pullMoves(x, now)), [false, true, true, false, false]);
  same(VR.withEdits({ edits: { "a/b#1": { title: "T", body: "new" } } }, [p(), p({ n: 2 })]).map(x => x.body), ["new", "B"]);
});

test("an address says where it works", () => {
  const ways = [{ address: "192.168.1.20", anywhere: false }, { address: "100.101.102.103", anywhere: true }];
  same(VR.waysOf({ ways }).map(w => [w.name, w.all]), [["At home", ["192.168.1.20"]], ["Anywhere, with Tailscale", ["100.101.102.103"]]]);
  same(VR.waysOf({ ways: ways.slice(0, 1) }).map(w => w.name), ["At home"]);
  same(VR.waysOf({}), []);
});

test("a task from before may ask once its old rule is gone", () => {
  const rules = VR.rulesOf("commands");
  assert.equal(VR.mayAsk(rules), null);
  same(VR.mayAsk([...rules, { action: "question", resource: "*", effect: "deny" }]), rules);
});

test("a deleted line that looks like a header is still a line", () => {
  const lines = VR.parsePatch("--- a/x.sql\n+++ b/x.sql\n@@ -1,2 +1,2 @@\n--- old\n+++ new\n same\r\n");
  assert.equal(lines.map(l => l.k + l.text).join("|"), "--- old|+++ new| same");
});

test("the permissions shown are the session's own", () => {
  for (const a of VR.ACCESS) assert.equal(VR.accessOf(a.rules), a.id);
  assert.equal(VR.accessOf([]), null);
});

test("a model that fails leaves its message", () => {
  const { state, sid, task } = replay();
  VR.applyEvent(state, { type: "session.execution.failed", data: { sessionID: sid, error: { type: "x", message: "no such model" } } });
  assert.equal(task.error.message, "no such model");
  assert.equal(task.running, false);
});

// ---- what the screens read from the state

const setup = { gpu: true, region: "us-west-2", model: "qwen-1m", fallback: "ergo", hybrid: "off",
  regions: [{ id: "us-west-2", city: "Oregon" }], tiers: [{ id: "budget", name: "Budget" }],
  models: [{ id: "qwen-1m", served: "qwen4-35b", tier: "budget", family: "Qwen4", brand: "qwen", types: ["g6", "gr6"] }],
  frontier: [{ id: "ergo", served: "vramless/ergo", name: "Ergo" }] };
const gpuModel = { providerID: "vramless", id: "qwen4-35b" };
const stateWith = extra => Object.assign(VR.newState(), { setup, gpu: { state: "off" }, models: [{ providerID: "local", id: "m", name: "Mine" }] }, extra);

test("who answers follows the GPU and the frontier model", () => {
  const who = (extra, m) => { const a = VR.answers(stateWith(extra), m); return [a.text, a.logo, !!a.own, ...(a.now ? [a.now] : [])]; };
  same(who({}, gpuModel), ["Qwen4", "qwen", true, "Ergo"], "the chosen model, and who answers for now");
  same(who({ gpu: { state: "ready" } }, gpuModel), ["Qwen4", "qwen", true]);
  same(who({ setup: { ...setup, fallback: "off" } }, gpuModel), ["Qwen4", "qwen", true]);
  same(who({ setup: { ...setup, gpu: false } }, gpuModel), ["Ergo", "amazon", false], "without a GPU nothing is started");
  same(who({}, { providerID: "vramless", id: "vramless/ergo" }), ["Ergo", "amazon", false]);
  same(who({}, { providerID: "local", id: "m" }), ["Mine", null, false]);
});

test("every frontier model of the catalog has its maker's logo", () => {
  const brands = { "ergo Amazon Ergo 1.0": "amazon", "kimi-k3.1 Kimi K3.1": "kimi", "deepseek-v3.2 DeepSeek V3.2": "deepseek", "minimax-m2.5 MiniMax M2.5": "minimax", "haiku Claude Haiku 5.5": "claude", "sonnet Claude Sonnet 5.5": "claude" };
  for (const [name, brand] of Object.entries(brands)) assert.equal(VR.brand(name), brand);
  assert.equal(VR.brand("amazon-bedrock/anthropic.claude-haiku"), "claude", "Bedrock's name comes last");
  assert.equal(VR.brand("grok-code"), "xai");
  same(["gpt-6.2-sol", "GPT-6.1 Terra", "gemini-4-neon", "mistral-large-4", "claude-agent/opus"].map(VR.brand), ["openai", "openai", "gemini", "mistral", "claude"]);
  assert.equal(VR.brand("big-pickle"), null);
  for (const brand of Object.keys(VR.BRANDS)) assert.ok(readFileSync(path.join(here, "..", "ui", "logos", brand + ".svg"), "utf8").startsWith("<svg"));
});

test("Build and Plan have a model each, and the one shown is the one that answers", () => {
  const ergo = { providerID: "vramless", id: "vramless/ergo" }, other = { providerID: "local", id: "m" }, models = [gpuModel, ergo, { ...other, name: "Mine" }];
  const at = (hybrid, prefs, more) => { const s = stateWith({ setup: { ...setup, hybrid }, models, ...more }); Object.assign(s.prefs, prefs); return s; };
  const both = s => ["build", "plan"].map(a => VR.newModelFor(s, a).id);
  same(both(at("off", { model: gpuModel })), ["qwen4-35b", "qwen4-35b"]);
  same(both(at("ergo", { model: gpuModel })), ["qwen4-35b", "vramless/ergo"], "the hybrid mode's model plans");
  same(both(at("ergo", { model: ergo })), ["vramless/ergo", "vramless/ergo"], "a frontier model chosen for Build builds");
  same(both(at("ergo", { model: other })), ["m", "m"], "only the GPU's model has another one plan");
  same(both(at("ergo", { model: gpuModel, plan: other, plan_at: "ergo" })), ["qwen4-35b", "m"], "one chosen for Plan plans");
  same(both(at("off", { model: gpuModel, plan: other })), ["qwen4-35b", "m"]);
  same(both(at("ergo", { model: gpuModel, plan: gpuModel })), ["qwen4-35b", "vramless/ergo"], "one chosen before the hybrid mode was turned on doesn't");
  same(both(at("off", { model: gpuModel, plan: ergo, plan_at: "ergo" })), ["qwen4-35b", "qwen4-35b"], "nor one chosen before it was turned off");
  same(both(at("ergo", { model: gpuModel, plan: { providerID: "gone", id: "x" }, plan_at: "ergo" })), ["qwen4-35b", "vramless/ergo"]);
  same(both(at("ergo", { model: gpuModel }, { models: [gpuModel] })), ["qwen4-35b", "qwen4-35b"], "opencode doesn't have the hybrid mode's model");
  // In a task: what it had in the mode it goes back to, and a model that nothing replaced stays.
  const s = at("ergo", { model: gpuModel }), to = (t, agent) => VR.switchModel(s, t, agent).id;
  assert.equal(to({ model: gpuModel }, "plan"), "vramless/ergo");
  assert.equal(to({ model: ergo }, "build"), "qwen4-35b", "after a restart, when what it had isn't known");
  assert.equal(to({ model: ergo, models: { build: other } }, "build"), "m");
  assert.equal(to({ model: other }, "plan"), "m");
  assert.equal(to({ model: other }, "build"), "m");
});

test("a change of who plans reaches the tasks that are in Plan already", () => {
  const ergo = { providerID: "vramless", id: "vramless/ergo" }, other = { providerID: "local", id: "m" }, models = [gpuModel, ergo, { ...other, name: "Mine" }];
  const at = (hybrid, more) => { const s = stateWith({ setup: { ...setup, hybrid }, models, ...more }); s.prefs.model = gpuModel; return s; };
  const to = (s, t) => { const m = VR.replan(s, { agent: "plan", model: gpuModel, ...t }); return m && m.id; }, under = planner => ({ metadata: { vramless: { planner } } });
  assert.equal(to(at("ergo")), "vramless/ergo", "hybrid mode was turned on after the task began");
  assert.equal(to(at("ergo"), under("ergo")), null, "the GPU's model was chosen for Plan with hybrid mode on");
  assert.equal(to(at("off"), { ...under("ergo"), model: ergo }), "qwen4-35b", "hybrid mode was turned off");
  assert.equal(to(at("off")), null);
  assert.equal(to(at("ergo"), { agent: "build" }), null);
  assert.equal(to(at("ergo"), { running: true }), null, "not in the middle of an answer");
  assert.equal(to(at("ergo", { models: [gpuModel] })), null, "opencode doesn't have it yet");
  assert.equal(to(at("ergo"), { model: other }), null, "only the GPU's model has another one plan");
  // The model it had in Plan before the change doesn't come back.
  const back = t => VR.switchModel(at("ergo"), { model: gpuModel, models: { plan: gpuModel }, ...t }, "plan").id;
  assert.equal(back({}), "vramless/ergo");
  assert.equal(back(under("ergo")), "qwen4-35b");
});

test("a task's row has the logo of the model that answered last", () => {
  const ergo = { providerID: "vramless", id: "vramless/ergo" }, s = stateWith({ setup: { ...setup, hybrid: "ergo" }, models: [gpuModel, ergo] });
  const said = model => ({ kind: "assistant", model, time: {} }), logo = t => (VR.lastModel(s, { msgs: [], ...t }) || {}).logo;
  assert.equal(logo({ model: gpuModel }), "qwen", "its messages aren't read yet");
  assert.equal(logo({ model: gpuModel, msgs: [said(gpuModel), said(ergo), { kind: "user" }] }), "amazon");
  assert.equal(logo({ model: ergo, msgs: [said(gpuModel)] }), "amazon", "who answered isn't known");
  assert.equal(logo({ model: { providerID: "local", id: "mine" } }), undefined);
  assert.equal(logo({}), undefined);
  same([{ state: "open" }, { state: "open", draft: true }, { state: "merged" }, { state: "closed" }].map(VR.prIcon), ["git-pull", "git-draft", "git-merge", "git-closed"]);
});

test("a task belongs to its project's folder or to a copy of it", () => {
  const s = stateWith({ projects: ["C:\\code\\shop", "C:\\code\\shop-2"], gits: { "C:\\code\\shop": { copies: "C:\\v\\worktrees\\shop-aa" }, "C:\\v\\worktrees\\shop-aa\\fix": { branch: "task/fix", copy: true, add: 3, del: 1 } } });
  const at = directory => ({ location: { directory }, metadata: {}, msgs: [], asks: [] });
  assert.equal(VR.projectOf(s, at("c:/code/shop")), "C:\\code\\shop");
  assert.equal(VR.projectOf(s, at("C:\\v\\worktrees\\shop-aa\\fix")), "C:\\code\\shop");
  assert.equal(VR.projectOf(s, at("C:\\v\\worktrees\\shop-aab\\fix")), null);
  assert.equal(VR.projectOf(s, at("C:\\code\\shop\\sub")), null);
  s.github = { prs: [{ n: 7, folder: "C:\\code\\shop", branch: "task/fix" }, { n: 8, folder: "C:\\code\\shop", branch: "main" }], issues: [] };
  assert.equal(VR.pullOf(s, at("C:\\v\\worktrees\\shop-aa\\fix")).n, 7);
  assert.equal(VR.pullOf(s, at("C:\\code\\shop")), null, "tasks that share a folder don't all get its branch's pull request");
  assert.equal(VR.pullOf(s, { ...at("C:\\code\\shop"), metadata: { vramless: { pr: 8 } } }).n, 8);
  // The folder's branch has one, which its tasks share: the box of the open task shows it, their rows don't.
  s.gits["C:\\code\\shop"] = { ...s.gits["C:\\code\\shop"], branch: "fix/tax", default: "main" };
  s.github.prs.push({ n: 9, folder: "C:\\code\\shop", branch: "fix/tax", state: "closed" }, { n: 10, folder: "C:\\code\\shop", branch: "fix/tax", state: "open" });
  assert.equal(VR.pullOf(s, at("C:\\code\\shop")), null);
  assert.equal(VR.branchPull(s, at("C:\\code\\shop")).n, 10);
  assert.equal(VR.against(s, at("C:\\code\\shop")), "vs main");
  s.gits["C:\\code\\shop"].branch = "main";
  assert.equal(VR.branchPull(s, at("C:\\code\\shop")), null, "the default branch has no pull request of its own");
  assert.equal(VR.against(s, at("C:\\code\\shop")), "not committed");
  assert.equal(VR.branchPull(s, at("C:\\v\\worktrees\\shop-aa\\fix")).n, 7);
  const ran = command => ({ content: [{ type: "tool", name: "shell", state: { status: "completed", input: { command } } }] }), used = (...msgs) => VR.usedGitHub({ msgs });
  assert.ok(used({ kind: "user" }, ran('git add -A && git commit -m "x" && git push -u origin fix/tax')));
  assert.ok(used({ kind: "user" }, ran("gh pr create --fill")));
  assert.ok(!used(ran("gh pr create --fill"), { kind: "user" }, ran("npm test")), "an earlier turn");
  same(VR.deltaOf(s, at("C:\\v\\worktrees\\shop-aa\\fix")), { a: 3, d: 1 });
  assert.equal(VR.shortPath("C:\\Users\\me\\code", "C:\\Users\\me"), "~/code");
});

test("tools say what they did, in opencode's own shapes", () => {
  const t = (name, input, text, metadata, status = "completed") => ({ name, state: { status, input, content: [{ text }], metadata } }), dir = "C:\\code\\shop";
  const line = x => { const { verb, what } = VR.toolTitle(dir, x); return `${verb} ${what} ${VR.toolResult(dir, x).detail || ""}`.trim(); };
  assert.equal(line(t("read", { path: "C:\\code\\shop\\a.js" }, "Read file C:\\code\\shop\\a.js, lines 1-2\n1: one\n2:   two")), "Read a.js 2 lines");
  const grep = t("grep", { pattern: "foo" }, "Found 3 matches\nC:\\code\\shop\\src\\a.ts:\n  Line 2: foo(1)\n\n  Line 3:   foo(2)\n\n\nC:\\code\\shop\\b.ts:\n  Line 1: foo(3)\n", { matches: 3 });
  assert.equal(line(grep), "Searched for foo 3 results in 2 files");
  same(VR.toolResult(dir, grep).out, ["src/a.ts:2  foo(1)", "src/a.ts:3  foo(2)", "b.ts:1  foo(3)"]);
  assert.equal(line(t("write", { path: "C:\\code\\shop\\n.js", content: "a\nb\n" }, "Created file successfully: n.js", {})), "Added n.js");
  same(VR.toolDelta(t("write", { content: "a\nb\n" }, "Created file successfully: n.js", {})), { a: 2, d: 0 });
  assert.equal(VR.toolDelta(t("write", { content: "a\n" }, "Wrote file successfully: n.js", {})), null, "what a rewrite changed isn't known");
  assert.equal(line(t("shell", { command: "npm test" }, "\u001b[32m14 passed\u001b[0m\n", { exit: 0 })), "Ran npm test 14 passed");
  assert.equal(line(t("shell", { command: "npm test" }, "3 passed\n2 failed\n", { exit: 1 })), "Ran npm test 2 failed");
  assert.equal(line(t("shell", { command: "x" }, "", { exit: 3 })), "Ran x exit code 3");
});

test("a quota is short for the model's own GPU, not for its tier's smallest", () => {
  const big = { types: ["g7.4xlarge"] }, small = { types: ["g7.2xlarge", "g7.4xlarge"] };
  const scores = { quotas: { r: { vcpus: 8, asked: 16, url: "u" }, unread: { vcpus: null } }, vcpus: { "g7.2xlarge": 8, "g7.4xlarge": 16 } };
  assert.deepEqual({ ...VR.quotaShort(scores, big, "r") }, { have: 8, need: 16, asked: 16, url: "u" });
  assert.equal(VR.quotaShort(scores, small, "r"), null);
  assert.equal(VR.quotaShort(scores, big, "unread"), null);
  assert.equal(VR.quotaShort({ ...scores, vcpus: {} }, big, "r"), null);
});

test("a tier's model is one that the region's quota allows", () => {
  const model = (id, family, tier, type) => ({ id, family, tier, types: [type] });
  const models = [model("q1", "Qwen", "premium", "big"), model("q5", "Qwen", "premium", "small"), model("m1", "Muse", "premium", "big"), model("m5", "Muse", "premium", "small"), model("t", "Qwen", "team", "big")];
  const scores = { quotas: { low: { vcpus: 8 }, high: { vcpus: 16 }, none: { vcpus: 0 } }, vcpus: { big: 16, small: 8 } };
  const fit = (now, tier, region) => VR.fitModel(models, scores, models.find(m => m.id === now), tier, region).id;
  assert.equal(fit("m1", "premium", "high"), "m1");
  assert.equal(fit("m1", "premium", "low"), "m5", "the same family first");
  assert.equal(fit("t", "premium", "low"), "q5");
  assert.equal(fit("t", "premium", "high"), "q1");
  assert.equal(fit("m1", "premium", "none"), "m1", "none is allowed");
  assert.equal(fit("m1", "team", "low"), "t");
});

test("the setup starts from what the quota allows", () => {
  const model = (id, tier, type) => ({ id, family: "Muse", tier, types: [type] });
  const setup = { deployed: false, region: "a", tiers: [{ id: "budget" }, { id: "premium" }], regions: [{ id: "a" }, { id: "b" }, { id: "ca-central-1" }], models: [model("b1", "budget", "g6"), model("p1", "premium", "big"), model("p5", "premium", "small")] };
  const at = score => ({ a: { score }, b: { score: 9 }, "ca-central-1": { score: 1 } });
  const scores = (a, b, ca) => ({ types: { g6: at(3), big: at(3), small: at(3) }, vcpus: { g6: 16, big: 16, small: 8 }, quotas: { a: { vcpus: a }, b: { vcpus: b }, "ca-central-1": { vcpus: ca } } });
  const go = (s, best, more) => { const r = VR.suggest(setup, s, { model: "p1", region: "a", canada: false, ...more }, best); return r && r.region + " " + r.model; };
  assert.equal(go(scores(8, 16, 0), false), "a p5", "less context before another region");
  assert.equal(go(scores(8, 16, 0), true), "b p1", "the first time, where AWS has it");
  assert.equal(go(scores(0, 8, 0), false), "b p5");
  assert.equal(go(scores(0, 16, 32), false, { canada: true }), "ca-central-1 p1");
  assert.equal(go(scores(0, 0, 0), true), null);
  assert.equal(VR.quotaWanted(setup, scores(8, 8, 8)), 16);
  assert.equal(VR.quotaWanted(setup, null), 0);
});

test("Vramless's models come first, and only the catalog's from Bedrock", () => {
  const m = (providerID, id) => ({ providerID, id, name: id });
  const models = [m("opencode", "free"), m("vramless", "gpu"), m("vramless", "vramless/ergo"), m("local", "mine"), m("amazon-bedrock", "us.amazon.ergo-1.0"),
    m("amazon-bedrock", "global.kimi"), m("amazon-bedrock", "us.kimi"), m("amazon-bedrock", "eu.kimi"), m("amazon-bedrock", "us.other")];
  const s = { gpu: true, models: [{ id: "gpu-1m", served: "gpu" }], frontier: [{ id: "ergo", served: "vramless/ergo", name: "Amazon Ergo 1.0" }],
    bedrock: [{ id: "ergo", name: "Amazon Ergo 1.0", ids: ["us.amazon.ergo-1.0"] }, { id: "kimi", name: "Kimi", ids: ["us.kimi", "global.kimi"] }, { id: "gone", name: "Gone", ids: ["us.gone"] }] };
  const ids = x => [x.vramless, x.opencode].map(l => l.map(m => m.id));
  same(ids(VR.modelGroups(s, models)), [["gpu", "vramless/ergo", "us.kimi"], ["free", "mine"]]);
  same(ids(VR.modelGroups(null, models.slice(0, 1).concat(models.slice(3)))), [[], ["free", "mine"]], "before the setup is read");
  const start = (model, def) => (VR.startModel({ setup: s, models, prefs: { model }, defaultModel: def }) || {}).id;
  assert.equal(start(m("local", "mine"), null), "mine");
  assert.equal(start(m("amazon-bedrock", "us.other"), m("opencode", "free")), "gpu", "neither a hidden one nor one that opencode hosts");
  assert.equal(start(null, m("amazon-bedrock", "us.other")), "gpu");
});

test("each account has a heading of its own, and never answers unasked while there is something else", () => {
  const m = (providerID, id, more) => ({ providerID, id, name: id, ...more });
  const claude = m("claude-agent", "opus", { name: "Claude Opus 5.6" }), key = m("anthropic", "claude-opus-5-6", { name: "Claude Opus 5.6" }), gpt = m("openai", "gpt-6.2-sol"), mine = m("vramless-local", "qwen4"), free = m("opencode", "free"), other = m("strata", "q");
  const g = VR.modelGroups(null, [free, gpt, other, claude, mine, key]);
  same(g.accounts.map(a => [a.name, a.models.map(x => x.providerID)]), [["Claude", ["claude-agent", "anthropic"]], ["OpenAI", ["openai"]]]);
  same([g.vramless, g.computer, g.opencode].map(l => l.map(x => x.id)), [[], ["qwen4"], ["free", "q"]]);
  const start = (models, model, def) => (VR.startModel({ setup: null, models, prefs: { model }, defaultModel: def }) || {}).id;
  assert.equal(start([free, gpt, mine], null, gpt), "qwen4", "an account isn't used because opencode names it first");
  assert.equal(start([free, gpt, mine], gpt), "gpt-6.2-sol", "the person's own choice");
  assert.equal(start([free, claude], null), "opus", "with nothing else, the account they connected");
  assert.equal(start([free], null), undefined);
  const s = { accounts: [{ id: "openai", using: ["plan"] }, { id: "claude", using: ["plan", "key"] }] };
  same([claude, key, gpt, mine].map(x => VR.paidBy(s, x)), ["Your Claude plan", "Your API key", "Your ChatGPT plan", null]);
  assert.equal(VR.paidBy({ accounts: [{ id: "openai", using: ["key"] }] }, gpt), "Your API key");
  const st = stateWith({ models: [claude, mine] });
  same([claude, mine].map(x => VR.whoAnswered(st, { answered: [] }, { model: x }).why), ["Your Claude plan", "On your computer"]);
  st.prefs = { ...st.prefs, local: { computer: "0123456789abcdef", computer_name: "Desktop", models: [{ id: "qwen4", name: "Qwen4" }] } };
  assert.equal(VR.whoAnswered(st, { answered: [] }, { model: mine }).why, "On Desktop", "a paired computer's model says where it runs");
  same([VR.localPlace(st), VR.localPlace({ prefs: { local: { models: [] } } }), VR.localPlace({ prefs: {} })], ["Desktop", "", ""]);
  assert.ok(![claude, gpt, mine].some(VR.costs), "the daily limit is about AWS");
});

test("an account shows the newest of each line first, and the rest on request", () => {
  const at = (id, month, more) => ({ providerID: "openai", id, name: id, time: { released: Date.UTC(2026, month) }, status: "active", capabilities: { tools: true }, ...more });
  const all = [at("gpt-6-sol", 8), at("gpt-6.2-sol", 10), at("gpt-6.2-sol-fast", 10), at("gpt-6.3-astra", 11), at("gpt-6-luna-healthcare", 11), at("gpt-6-luna", 8), at("gpt-7", 11, { status: "beta" }), at("whisper", 11, { capabilities: { tools: false } })];
  const { main, more } = VR.mainModels(all);
  same(main.map(m => m.id), ["gpt-6.3-astra", "gpt-6.2-sol", "gpt-6-luna"]);
  assert.equal(more, 5);
  same(VR.mainModels(all, { providerID: "openai", id: "gpt-6-sol" }).main.at(-1).id, "gpt-6-sol", "the chosen one is always there");
  const claude = ["Claude Opus 5.6", "Claude Haiku 5.5", "Claude Opus 5.5"].map(name => ({ providerID: "claude-agent", id: name, name }));
  same(VR.mainModels(claude).main.map(m => m.name), ["Claude Opus 5.6", "Claude Haiku 5.5"], "Claude Code gives no dates, the newest first");
  assert.equal(VR.mainModels([at("x-preview", 1)]).main.length, 1, "never an empty list");
});

const orModel = id => ({ providerID: "openrouter", id, name: id, time: { released: 1 } });
const orState = more => ({ accounts: [{ id: "openrouter", using: ["key"] }, { id: "claude", using: ["plan"] }], prefs: {}, waited: {}, models: [orModel("a/cheap"), orModel("b/big"), orModel("c/other-pro"), orModel("d/kept")],
  openRouter: { models: [{ id: "a/cheap", in: 0.105, out: 0.4 }, { id: "b/big", in: 4, out: 20 }], private: ["a/cheap", "b/big", "c/other-pro"] }, ...more });

test("OpenRouter: the proposed models first, with their prices, and none that keeps what it is sent", () => {
  const s = orState(), kept = VR.privateOnly(s, [...s.models, { providerID: "openai", id: "d/kept" }]);
  same(kept.map(m => m.providerID + "/" + m.id), ["openrouter/a/cheap", "openrouter/b/big", "openrouter/c/other-pro", "openai/d/kept"]);
  assert.equal(VR.privateOnly(orState({ openRouter: { models: [], private: [] } }), s.models).length, 4, "without the list nothing is hidden");
  const { main, more } = VR.mainModels(s.models, null, VR.picksOf(s, "openrouter"));
  same(main.map(m => m.id), ["a/cheap", "b/big"]);
  assert.equal(more, 2);
  same([VR.priceOf(s, orModel("a/cheap")), VR.priceOf(s, orModel("c/other-pro"))], ["$0.105 / $0.40 per 1M tokens", null]);
  same(VR.backupModel(s), { providerID: "openrouter", id: "a/cheap" });
  same(VR.backupModel({ ...s, prefs: { backup: { providerID: "openrouter", id: "b/big" } } }), { providerID: "openrouter", id: "b/big" });
  same(VR.backupModel({ ...s, prefs: { backup: { providerID: "openrouter", id: "gone" } } }), { providerID: "openrouter", id: "a/cheap" });
  assert.equal(VR.backupModel({ ...s, models: [] }), null);
  assert.equal(VR.brand("openrouter"), "openrouter");
  assert.notEqual(VR.brand("openrouter/auto"), "openrouter", "a model of it has its maker's logo, or none");
});

test("a plan at its limit: which task stopped, and when the plan is back", () => {
  const now = Date.UTC(2026, 11, 31, 12), claude = { providerID: "claude-agent", id: "claude-opus-5-5" };
  const quota = more => ({ type: "provider.quota", message: "usage limit", ...more });
  const task = (error, more) => ({ id: "ses_1", model: claude, running: false, asks: [], msgs: [{ kind: "user", id: "u1" }, { kind: "assistant", id: "a1", model: claude, error, time: { completed: now - 1000 } }], ...more });
  const s = orState({ plans: null }), stop = (t, st = s) => VR.planStop(st, t, now);
  const hour = stop(task(quota({ retryAfterMs: 3600000 })));
  assert.equal(hour.account.id, "claude");
  assert.equal(hour.resets, now - 1000 + 3600000);
  assert.equal(stop(task(quota({ response: { body: "{\"error\":{\"resets_in_seconds\":9000}}" } }))).resets, now - 1000 + 9000000);
  assert.equal(stop(task(quota())).resets, null, "it may not say");
  const week = new Date(now + 3 * 86400000).toISOString();
  assert.equal(stop(task(quota({ retryAfterMs: 1000 * 60 })), { ...s, plans: { claude: { limits: [{ id: "week", used: 100, resets: week }, { id: "session", used: 40, resets: week }] } } }).resets, Date.parse(week), "Claude Code knows it better");
  assert.equal(stop(task(quota({ retryAfterMs: 500 }))), null, "it is back already");
  assert.equal(stop(task({ type: "provider.rate-limit" })), null, "busy isn't used up");
  assert.equal(stop(task(quota(), { running: true })), null);
  assert.equal(stop(task(quota(), { id: "agy_1" })), null, "Antigravity's tasks can't move");
  assert.equal(stop(task(quota(), { model: { providerID: "openrouter", id: "a/cheap" } })), null, "they chose another model already");
  const keyed = { providerID: "anthropic", id: "claude-opus-5-5" }, withKey = { ...task(quota(), { model: keyed }), msgs: [{ kind: "assistant", id: "a1", model: keyed, error: quota() }] };
  assert.equal(stop(withKey, { ...s, accounts: [{ id: "claude", using: ["key"] }] }), null, "a key has no plan to wait for");
  assert.equal(stop(task(quota()), { ...s, waited: { ses_1: "a1" } }), null, "they wait");
  assert.equal(stop({ ...task(null), msgs: [{ kind: "user", id: "u2" }], error: null }), null, "they wrote again");
  assert.equal(stop({ ...task(null), msgs: [{ kind: "user", id: "u2" }], error: quota() }).reply, "");
});

test("a time says its day when it isn't today", () => {
  const now = new Date(2026, 11, 31, 12).getTime();
  assert.match(VR.atTime(new Date(2026, 11, 31, 16).getTime(), now), /^at 4:00\sPM$/);
  assert.match(VR.atTime(new Date(2027, 0, 2, 9).getTime(), now), /^Saturday at 9:00\sAM$/);
  assert.match(VR.atTime(new Date(2027, 0, 9, 9).getTime(), now), /^Jan 9 at 9:00\sAM$/);
});

test("a place is the best scored type, then the cheapest", () => {
  const scores = { types: { g6: { r: { score: 9, price: 2 } }, gr6: { r: { score: 9, price: 1 } } } };
  assert.equal(VR.place(scores, setup.models[0], "r").type, "gr6");
  assert.equal(VR.place(scores, setup.models[0], "nowhere"), null);
  assert.equal(VR.bestPlace([null, { score: 0 }]), null);
  assert.equal(VR.placeName(setup), "Budget in Oregon");
});

test("the agent may ask with any access, which is still read back", () => {
  for (const a of VR.ACCESS) {
    const rules = VR.rulesOf(a.id);
    assert.ok(!rules.some(r => r.action === "question"), "the agent may ask");
    assert.equal(VR.accessOf(rules), a.id);
  }
});

test("what the agent thinks is its last whole sentence, without its markup", () => {
  const say = (text, open) => ({ kind: "assistant", content: [{ type: "reasoning", ord: 0, text, open }] });
  const of = (...msgs) => VR.thoughtOf({ msgs });
  assert.equal(of(), "");
  assert.equal(of(say("I need to look at the", true)), "", "nothing until a sentence is whole");
  assert.equal(of(say("I need to look at `state.js` first. Then the te", true)), "I need to look at state.js first.");
  assert.equal(of(say("I need to look at the file. Then the tests", false)), "Then the tests", "the end of a finished thought counts");
  assert.equal(of(say("**Checking the tests**\n\nThey cover e.g. rounding. Okay. ", true)), "They cover e.g. rounding.");
  assert.equal(of(say("1. Read the whole file\n2. Fix the total", false)), "Fix the total");
  assert.equal(of(say("The total is wrong here:\n```js\nReturn the sum. Now.\nconst a = 1;", true)), "The total is wrong here:", "code isn't a thought");
  assert.equal(of(say("我需要先检查测试文件。然后修", true)), "我需要先检查测试文件。");
  assert.equal(of(say("The first step is done.", false), say("Now", true)), "The first step is done.", "the last one stays until there is a new one");
  assert.equal(of(say("An old thought of before.", false), { kind: "user", text: "Go on" }), "", "a new message starts afresh");
});

test("the subagents of a task: at work first, and on in the background after their call", () => {
  const { state, sid, task } = replay();
  const send = (type, d) => VR.applyEvent(state, { type, data: d });
  const call = (id, description, status, child) => ({ type: "tool", id, name: "subagent", state: { status, input: { description, agent: "explore" }, content: [], metadata: child ? { sessionID: child } : null } });
  task.running = true;
  task.msgs = [{ kind: "assistant", id: "m", content: [call("a", "First", "running"), call("b", "Second", "completed", "kid"), call("c", "Third", "error")] }];
  const now = () => VR.agentsOf(state, task).map(a => a.name + " " + a.state).join(", ");
  assert.equal(now(), "First running, Third failed, Second done");
  const mine = { providerID: "claude-agent", id: "opus" }, small = { providerID: "vramless-local", id: "q" }, on = () => VR.agentModel(state, "kid");
  state.models = [{ ...mine, name: "Claude Opus 5.6" }, { ...small, name: "qwen4:35b" }];
  assert.equal(on(), null, "not known yet");
  send("session.created", { sessionID: "kid", parentID: sid, model: small });
  same(on(), { name: "qwen4:35b", logo: "qwen" });
  state.runsOn.kid = { ...mine, variant: "high" };
  same(on(), { name: "Claude Opus 5.6", logo: "claude" }, "also when it is the task's own");
  state.runsOn.kid = { providerID: "other", id: "new-thing" };
  same(on(), { name: "new-thing", logo: null }, "a brand that isn't known has no logo");
  send("session.execution.started", { sessionID: "kid" });
  assert.equal(now(), "Second running, First running, Third failed");
  send("session.execution.succeeded", { sessionID: "kid" });
  task.running = false;
  assert.equal(now(), "Third failed, Second done, First failed", "a call that never ended was stopped with its task");
  const asked = { type: "tool", id: "d", name: "subagent", state: { status: "completed", input: { prompt: "Find them" }, content: [{ type: "text", text: "DO NOT poll" }], metadata: { sessionID: "kid", status: "running" } } };
  same(VR.toolResult("", asked), { out: ["Find them"] }, "the notes for the model aren't shown");
});

test("the subagent on screen is kept as a task is, and stays a subagent", () => {
  const { state, sid, task } = replay(), before = task.msgs.length;
  const call = (id, child) => ({ type: "tool", id, name: "subagent", state: { status: "completed", input: { description: "Look " + id }, content: [], metadata: { sessionID: child } } });
  task.msgs.push({ kind: "assistant", id: "m", content: [call("a", "kid"), call("b", "other"), call("c", "kid")] });
  same(VR.agentsOf(state, task).map(a => a.id), ["c", "b"], "one that was given more to do is there once");
  state.sub = { id: "kid", top: sid, msgs: [], asks: [], syncedAt: 0, running: false };
  const send = (type, d) => VR.applyEvent(state, { type, created: Date.now(), data: { sessionID: "kid", ...d } });
  send("session.created", { parentID: sid });
  send("session.execution.started");
  send("session.inbox.enqueued", { inboxID: "u", item: { type: "user", payload: { text: "Look" } } });
  send("session.text.delta", { assistantMessageID: "x", ordinal: 0, delta: "Found " });
  send("session.text.delta", { assistantMessageID: "x", ordinal: 0, delta: "it" });
  same(state.sub.msgs.map(m => m.text || m.content[0].text), ["Look", "Found it"]);
  assert.ok(state.sub.running && state.working.kid, "the list says so too");
  send("permission.asked", { id: "per_1", action: "shell" });
  assert.equal(task.asks.length, 1, "its question is the task's");
  assert.equal(state.sub.asks.length, 0);
  assert.ok(VR.agentsOf(state, task).find(a => a.child === "kid").asks);
  send("session.execution.succeeded");
  assert.ok(!state.sub.running && !state.working.kid);
  assert.equal(task.msgs.length, before + 1, "nothing of it is in the task's conversation");
  VR.applyEvent(state, { type: "session.deleted", data: { sessionID: sid } });
  assert.ok(!state.tasks[sid] && !state.sub, "a deleted task takes its subagent off the screen");
});

test("a message sent while the agent works waits under the conversation until it is read", () => {
  const { state, sid, task } = replay(), before = task.msgs.length;
  const send = (type, d) => VR.applyEvent(state, { type, created: Date.now() + 1e6, data: { sessionID: sid, ...d } });
  const put = (inboxID, delivery) => send("session.inbox.enqueued", { inboxID, item: { type: "user", payload: { text: inboxID }, delivery } });
  const now = () => [task.msgs.slice(before).map(m => m.id), VR.waiting(task).map(m => m.id + " " + m.delivery)];
  task.running = false;
  put("first", "steer");
  same(now(), [["first"], []], "the one that starts the work is read at once");
  send("session.execution.started");
  put("a", "queue"); put("b", "queue"); put("c", "queue"); put("a", "queue");
  same(now(), [["first"], ["a queue", "b queue", "c queue"]]);
  send("session.inbox.delivery.changed", { inboxID: "b", delivery: "steer" });
  send("session.inbox.cancelled", { inboxID: "c" });
  same(now(), [["first"], ["a queue", "b steer"]]);
  send("session.inbox.delivered", { inboxID: "b" }); send("session.inbox.delivered", { inboxID: "b" });
  same(now(), [["first", "b"], ["a queue"]], "it takes its place once");
  send("session.execution.succeeded");
  same(now(), [["first", "b"], ["a queue"]], "a stopped agent leaves it waiting");
});

test("what waits is known again after a reload", () => {
  const item = (id, delivery, type = "user") => ({ id, type, delivery, payload: { text: id } }), ids = r => [r.msgs.map(m => m.id), r.waiting.map(m => m.id)];
  const user = { kind: "user", id: "u" }, answer = { kind: "assistant", id: "m" }, shell = { kind: "shell", id: "s" };
  same(ids(VR.waitingOf([item("a", "steer"), item("n", "steer", "synthetic"), item("b", "queue")], [user, answer])), [["u", "m"], ["a", "b"]]);
  same(ids(VR.waitingOf([item("a", "steer"), item("b", "queue")], [])), [["a"], ["b"]], "a new task's first message is no extra");
  same(ids(VR.waitingOf([item("a", "steer")], [user, answer, shell])), [["u", "m", "s"], ["a"]]);
  same(ids(VR.waitingOf([item("u", "steer")], [user])), [["u"], []], "read between the two calls");
});

test("what to write next: when the model is asked, and what of its answer is shown", () => {
  const now = 1e9, local = { providerID: "vramless-local", id: "q" }, said = { kind: "assistant", id: "m", content: [{ type: "text", text: "Done. Add a test too?" }], time: { completed: now - 1000 } };
  const task = more => ({ id: "s", agent: "build", model: local, asks: [], msgs: [said], ...more });
  const state = { prefs: { suggest: "free" }, hints: {}, answers: {}, accounts: [], models: [], setup: null, gpu: null };
  const may = (t, prefs) => VR.hintFor({ ...state, prefs: prefs || state.prefs }, task(t), now);
  assert.equal(may(), "m");
  for (const no of [{ running: true }, { revert: {} }, { asks: [{}] }, { waiting: [{ id: "w" }] }, { error: "x" }, { agent: "plan" }, { msgs: [] }, { msgs: [{ ...said, error: "x" }] }, { msgs: [{ ...said, time: { completed: now - 6 * 60e3 } }] }, { msgs: [said, { kind: "user", id: "u" }] }])
    assert.equal(may(no), null, JSON.stringify(no));
  const billed = { model: { providerID: "openrouter", id: "x" } };
  assert.equal(may(billed), null, "a model that bills each question isn't asked");
  assert.equal(may(billed, { suggest: "always" }), "m");
  assert.equal(may({}, { suggest: "never" }), null);
  const free = (providerID, using) => VR.costsNothing({ ...state, accounts: [{ id: "openai", using }] }, { providerID, id: "x" });
  same([free("claude-agent"), free("anthropic"), free("openai", ["plan"]), free("openai", ["key"]), free("github-copilot"), free("amazon-bedrock")], [true, false, true, false, false, false]);
  const gpu = { models: [{ served: "q", id: "q" }], frontier: [], gpu: true }, mine = { providerID: "vramless", id: "q" };
  same([VR.costsNothing({ ...state, setup: gpu, gpu: { state: "ready" } }, mine), VR.costsNothing({ ...state, setup: gpu, gpu: { state: "off" } }, mine)], [true, false], "while the GPU is off a billed model answers");

  same(["Yes, add one.", '"Yes, add one."', " `go on` \n", "NONE", "none.", "Two\nlines", "x".repeat(121), "", null, "<think>hm</think>Yes", "None of these work"].map(VR.cleanHint),
    ["Yes, add one.", "Yes, add one.", "go on", "", "", "", "", "", "", "Yes", "None of these work"]);

  const shown = (t, more) => VR.hintNow({ ...state, hints: { s: { for: "m", text: "Yes" } }, ...more }, task(t));
  same([shown(), shown({ running: true }), shown({ msgs: [said, { kind: "user", id: "u" }] }), shown({}, { prefs: { suggest: "never" } })], ["Yes", "", "", ""]);
  const ask = (more, label = "Blue (Recommended)") => shown({ running: true, asks: [{ id: "r", action: "form", fields: [{ key: "k", type: "string", custom: true, options: [{ value: "r", label: "Red" }, { value: "b", label }], ...more }] }] });
  same([ask(), ask({}, "Blue"), ask({ custom: false }), ask({ type: "multiselect" })], ["Blue", "", "", ""], "a question: what the agent recommends");
  assert.equal(shown({ asks: [{ id: "p", action: "shell" }] }), "", "an approval has buttons");
});

test("the issue a task started from", () => {
  const url = "https://github.com/acme/shop/issues/42", t = { metadata: { vramless: { issue: url } } };
  same(VR.issueOf({ github: { issues: [{ url, title: "Wrong total" }] } }, t), { url, n: "42", title: "Wrong total" });
  same(VR.issueOf({ github: null }, t), { url, n: "42", title: "" }, "closed, or not read yet");
  assert.equal(VR.issueOf({ github: null }, { metadata: {} }), null);
});

test("the first run: who gets it, its steps, and what each still needs", () => {
  const S = { setup: { configured: false, deployed: false }, projects: [], programs: [], account: null, github: null, accounts: null, prefs: { local: null }, guide: "hello" };
  assert.ok(VR.isNew(S));
  assert.ok(!VR.isNew({ ...S, setup: null }), "the settings couldn't be read");
  assert.ok(!VR.isNew({ ...S, setup: { configured: true, deployed: false } }));
  assert.ok(!VR.isNew({ ...S, setup: { configured: false, deployed: true } }));
  assert.ok(!VR.isNew({ ...S, projects: ["/shop"] }));
  const steps = s => { const out = []; for (let at = s.guide; at; at = VR.nextStep({ ...s, guide: at })) out.push(at); return out.join(" "); };
  assert.equal(steps({ ...S, way: "account" }), "hello tools models openrouter github", "no word of AWS");
  assert.equal(steps({ ...S, way: "openrouter" }), "hello tools openrouter github");
  assert.equal(steps({ ...S, way: "local" }), "hello tools models github");
  assert.equal(steps({ ...S, way: "aws", account: { account: "9012" } }), "hello tools aws github gpu");
  assert.equal(steps({ ...S, way: "aws" }), "hello tools aws github", "a GPU needs an AWS account");
  const p = (name, state) => ({ name, state }), done = (id, x) => VR.stepDone({ ...S, ...x }, id);
  assert.ok(!done("tools"), "nothing is known yet");
  assert.ok(!done("tools", { programs: [p("opencode", "ready"), p("gh", "missing"), p("git", "ready")] }));
  assert.ok(done("tools", { programs: [p("opencode", "ready"), p("gh", "ready"), p("git", "ready")] }));
  same(VR.toolsOf([p("gh", "ready"), p("git", "ready"), p("opencode", "missing")]).map(x => x.name), ["opencode", "gh"]);
  same(VR.toolsOf([p("git", "missing"), p("opencode", "ready")]).map(x => x.name), ["opencode", "git"]);
  assert.ok(!done("aws") && !done("aws", { account: { account: "", problem: "x" } }) && done("aws", { account: { account: "9012" } }));
  assert.ok(!done("models") && !done("models", { accounts: [{ using: [] }] }) && done("models", { accounts: [{ using: ["plan"] }] }) && done("models", { prefs: { local: { url: "x", models: [] } } }));
  const or = { accounts: [{ id: "openrouter", using: ["key"] }] };
  assert.ok(!done("openrouter") && done("openrouter", or) && !done("models", or), "OpenRouter has a step of its own");
  assert.ok(!done("github") && !done("github", { github: { sign_in: true } }) && !done("github", { github: { problem: "offline" } }) && done("github", { github: { repos: [] } }));
});

test("a start of the GPU is a bar: its steps, its bytes, and never backwards", () => {
  const walk = steps => { let was = null; return steps.map(b => (was = VR.bootFill(was, b))); };
  const plain = walk([{ step: "aws" }, { step: "gpu" }, { step: "boot", seconds: 0 }, { step: "boot", seconds: 90 }, { step: "files", seconds: 60 }, { step: "files", copied: 1e9, total: 20e9 }, { step: "files", copied: 20e9, total: 20e9 }, { step: "load", seconds: 3600 }]);
  plain.forEach((b, i) => assert.ok(!i || b.fill >= plain[i - 1].fill, `${i} went back`));
  assert.ok(plain.at(-1).fill <= 1 && plain[5].fill === plain[4].fill, "few bytes don't take back what the time gave");
  assert.equal(plain[5].text, "Downloading the model, 1.0 of 20.0 GB");
  assert.equal(`${plain[1].step}/${plain[1].of} ${plain[1].text}`, "2/5 Waiting for a GPU");
  const first = walk([{ step: "aws" }, { step: "copy", first: true, copied: 10e9, total: 20e9 }, { step: "gpu", first: true, refused: "capacity" }, { step: "load", first: true }]);
  assert.equal(first.map(b => b.step + "/" + b.of).join(" "), "1/5 2/6 3/6 6/6");
  assert.equal(first[1].fill, .25);
  assert.equal(first[2].text, "No GPU free at AWS, still asking");
  assert.equal(VR.bootBar({ step: "gpu", refused: "last" }).text, "Waiting for your last GPU to turn off");
  assert.equal(VR.bootBar({ step: "load", crashes: 1 }).text, "The model crashed, trying again");
  assert.ok(VR.bootFill(plain.at(-1), { step: "gpu" }).fill < .1, "AWS took the machine away");
});

test("a new task never starts on a model that opencode hosts, unless the person chose it", () => {
  const m = (providerID, id) => ({ providerID, id, name: id, enabled: true }), hosted = m("opencode", "big-pickle"), gpu = m("vramless", "qwen4-35b"), mine = m("local", "mine");
  const state = (models, defaultModel, model = null) => ({ setup: { configured: true, models: [], frontier: [], bedrock: [] }, models, defaultModel, prefs: { model } });
  assert.equal(VR.startModel(state([hosted], hosted)), null, "a new folder's first answer");
  same(VR.startModel(state([gpu, hosted], hosted)), { providerID: "vramless", id: "qwen4-35b" });
  same(VR.startModel(state([mine, hosted], hosted)), { providerID: "local", id: "mine" });
  same(VR.startModel(state([gpu, hosted], gpu, { providerID: "opencode", id: "big-pickle" })), { providerID: "opencode", id: "big-pickle" });
  assert.ok(!VR.modelsWhole({ configured: true }, []) && !VR.modelsWhole({ configured: true }, [hosted, mine]) && VR.modelsWhole({ configured: true }, [hosted, gpu]));
  assert.ok(!VR.modelsWhole({ configured: false }, [hosted]) && VR.modelsWhole({ configured: false }, [hosted, mine]));
});

test("without their GPU the person's other models answer, also in the tasks that had it", () => {
  const m = (providerID, id) => ({ providerID, id, name: id, enabled: true }), qwen = m("vramless", "qwen4-35b"), nova = m("amazon-bedrock", "ergo"), claude = m("claude-agent", "opus"), own = m("vramless-local", "mine");
  const setup = { configured: true, gpu: true, hybrid: "sonnet", fallback: "off", models: [{ id: "qwen4-35b", served: "qwen4-35b", family: "Qwen4" }], frontier: [], bedrock: [{ id: "ergo", ids: ["ergo"], name: "Ergo" }] };
  const state = (models, more) => ({ setup, models: VR.withoutGpu(models), defaultModel: nova, accounts: [{ id: "claude", using: ["plan"] }], prefs: { model: null, plan: null, local: null, no_gpu: true, ...more } });
  const local = { url: "http://127.0.0.1:8080/v1", models: [{ id: "mine", name: "Mine" }] };
  assert.equal(VR.startModel(state([qwen, nova, claude])).id, "opus", "before what AWS bills");
  assert.equal(VR.startModel(state([qwen, nova, claude, own], { local })).id, "mine");
  assert.equal(VR.startModel(state([qwen, nova, claude], { model: { providerID: "amazon-bedrock", id: "ergo" } })).id, "ergo", "the person's own choice goes first");
  same(VR.otherNow(state([claude])), { name: "opus", sub: "Your Claude plan" });
  same(VR.otherNow(state([], { local })), { name: "Mine", sub: "On your own hardware" });
  assert.equal(VR.otherNow(state([])).name, "No GPU", "no project is open yet");
  const old = { id: "a", agent: "build", model: { providerID: "vramless", id: "qwen4-35b" }, metadata: {} }, s = state([claude]);
  same(VR.replan(s, old), { providerID: "claude-agent", id: "opus" });
  assert.equal(VR.replan(s, { ...old, running: true }), null);
  assert.equal(VR.answers(s, old.model).text, "opus");
  assert.ok(!VR.answers(s, old.model).own, "no message starts the GPU");
  assert.equal(VR.hybridNow(s), "off");
  assert.equal(VR.switchModel(s, { ...old, model: claude, models: { plan: old.model } }, "plan").id, "opus");
  assert.equal(VR.replan({ ...s, prefs: { ...s.prefs, no_gpu: false } }, old), null, "with the GPU nothing changes");
  assert.ok(VR.hasOther(s) && !VR.hasOther({ ...s, accounts: null }) && VR.hasOther({ accounts: null, prefs: { local } }));
});

test("a Google account's tasks stay with Antigravity, and opencode's with opencode", () => {
  const m = (providerID, id, name) => ({ providerID, id, name: name || id, enabled: true }), gem = m("antigravity", "g-pro", "Gemini 3 Pro"), flash = m("antigravity", "g-flash", "Gemini 3 Flash"), keyed = m("google", "gemini-3-flash"), qwen = m("vramless", "qwen4-35b"), claude = m("claude-agent", "opus", "Claude Opus 5.6");
  const setup = { configured: true, gpu: true, hybrid: "off", fallback: "off", models: [{ id: "qwen4-35b", served: "qwen4-35b", family: "Qwen4" }], frontier: [], bedrock: [] };
  const state = (models, more) => ({ setup, models, defaultModel: qwen, accounts: [{ id: "google", using: ["plan"] }], prefs: { model: null, plan: null, local: null, no_gpu: false, ...more } });
  const all = [qwen, claude, gem, flash], a = { id: "agy_1", agent: "build", model: gem, metadata: {} }, o = { id: "ses_1", agent: "build", model: claude, metadata: {} };
  assert.ok(VR.byAgy(a) && !VR.byAgy(o) && !VR.byAgy(null));
  assert.equal(VR.accountOf(gem).id, "google");
  assert.equal(VR.paidBy(state(all), gem), "Your Google account");
  assert.equal(VR.paidBy(state([keyed]), keyed), "Your API key");
  same(VR.mainModels([keyed, gem, flash]).main.map(x => x.id), ["g-pro", "g-flash", "gemini-3-flash"], "Antigravity's list is shown whole, before the key's");
  assert.equal(VR.startModel(state(all)).id, "qwen4-35b", "an account answers only when there is nothing else, or by choice");
  assert.equal(VR.startModel(state(all, { model: gem })).id, "g-pro");
  // A choice for the other agent's tasks doesn't reach this one.
  assert.equal(VR.switchModel(state(all, { plan: claude }), a, "plan").id, "g-pro");
  assert.equal(VR.switchModel(state(all, { plan: flash }), a, "plan").id, "g-flash");
  assert.equal(VR.switchModel(state(all, { plan: gem }), o, "plan").id, "opus");
  assert.equal(VR.switchModel(state(all, { model: gem, plan: claude }), { ...o, agent: "plan" }, "build").id, "opus", "it doesn't start the GPU either");
  // Without their GPU a task that had its model never moves to Antigravity.
  const old = { ...o, model: qwen }, off = models => state(models, { no_gpu: true });
  assert.equal(VR.replan(off([gem]), old), null);
  assert.equal(VR.answers(off([gem]), qwen).text, "Choose a model");
  assert.equal(VR.replan(off([gem, claude]), old).id, "opus");
  assert.equal(VR.replan(off([gem, claude]), a), null);
  assert.ok(!VR.modelsWhole({ configured: false }, [gem]) && VR.modelsWhole({ configured: false }, [gem, claude]), "opencode's own list is still waited for");
  assert.equal(VR.answers(state([m("antigravity", "MODEL_7", "Gemini 3 Pro")]), { providerID: "antigravity", id: "MODEL_7" }).logo, "gemini");
  same(VR.toolTitle("/shop", { name: "delete", state: { status: "completed", input: { path: "/shop/a.js" } } }), { verb: "Deleted", what: "a.js" });
});

test("a task is settled by hand or by its merge, until it is taken up again", () => {
  const dir = "C:\\v\\worktrees\\shop-aa\\fix", t = { location: { directory: dir }, metadata: {}, msgs: [], asks: [], archived: 0 };
  const s = stateWith({ projects: ["C:\\code\\shop"], gits: { "C:\\code\\shop": { copies: "C:\\v\\worktrees\\shop-aa" }, [dir]: { branch: "fix/total", copy: true } }, github: { prs: [{ n: 7, folder: "C:\\code\\shop", branch: "fix/total", state: "open" }] } });
  assert.equal(VR.isSettled(s, t), false);
  assert.equal(VR.isSettled(s, { ...t, archived: 5 }), true);
  assert.equal(VR.isSettled(s, { ...t, archived: 5, running: true }), false, "one that works is never hidden");
  s.github.prs[0].state = "merged";
  assert.equal(VR.isSettled(s, t), true);
  assert.equal(VR.isSettled(s, { ...t, metadata: { vramless: { active: true } } }), false);
  s.tasks = { a: Object.assign(t, { id: "a" }) };
  VR.applyEvent(s, { type: "session.archived", created: 9, data: { sessionID: "a" } });
  assert.equal(t.archived, 9);
  VR.applyEvent(s, { type: "session.unarchived", created: 10, data: { sessionID: "a" } });
  assert.equal(t.archived, 0);
});

test("a task shows the default branch until its agent makes one", () => {
  const t = { location: { directory: "/w/fix" }, metadata: {}, msgs: [], asks: [] }, s = stateWith({ projects: ["/shop"], gits: { "/shop": { copies: "/w" }, "/w/fix": { branch: "", detached: true, default: "main", copy: true } } });
  s.github = { prs: [{ n: 1, folder: "/shop", branch: "main", state: "merged" }] };
  assert.equal(VR.branchOf(s, t), "main");
  assert.equal(VR.pullOf(s, t), null, "a pull request from someone's main isn't this task's");
  s.gits["/w/fix"] = { branch: "fix/total", default: "main", copy: true };
  assert.equal(VR.branchOf(s, t), "fix/total");
});

test("only a branch command in the task's own folder is the app's to answer", () => {
  const command = "git switch -c fix/total", req = { action: "shell", resources: [command], source: { type: "tool", id: "c1" } };
  const t = input => ({ location: { directory: "/w/fix" }, asks: [], msgs: [{ kind: "assistant", content: [{ type: "tool", id: "c1", state: { input } }] }] });
  assert.equal(VR.branchAsk(t({ command }), req), command);
  assert.equal(VR.branchAsk(t({ command, workdir: "/w/fix" }), req), command);
  assert.equal(VR.branchAsk(t({ command, workdir: "/other" }), req), null);
  assert.equal(VR.branchAsk(t({ command: command + " && x" }), req), null);
  assert.equal(VR.branchAsk({ ...t({ command }), msgs: [] }, req), null, "a command that isn't seen is asked");
  assert.equal(VR.branchAsk(t({ command }), { ...req, resources: [command, "x"] }), null);
});

test("a GPU that was never started is said, and nothing is sent to it", () => {
  const own = { providerID: "vramless", id: "qwen4-35b" }, front = { providerID: "vramless", id: "ergo" }, local = { providerID: "local", id: "qwen4" };
  const setup = { configured: true, gpu: true, fallback: "off", hybrid: "off", models: [{ id: "qwen4-35b", served: "qwen4-35b", family: "Qwen4" }], frontier: [{ id: "ergo", served: "ergo", name: "Ergo" }], bedrock: [] };
  const state = (gpu, more) => ({ setup: { ...setup, ...more }, models: [own, front, local], prefs: {}, gpu }), never = { state: "not_deployed", no_gateway: true };
  same(VR.notStarted(state(never), own), { text: "Your GPU isn't started, so Qwen4 can't answer. AWS bills it while it's on.", go: "Start" });
  assert.match(VR.notStarted(state(never), front).text, /Ergo can't answer/, "no gateway runs for it either");
  assert.equal(VR.notStarted(state(never, { configured: false }), own).go, "Set up");
  assert.equal(VR.notStarted(state(never), local), null, "their own hardware needs no GPU in AWS");
  assert.equal(VR.notStarted(state({ state: "off" }), own), null, "a message starts one that is only off");
  assert.equal(VR.notStarted(state({ state: "not_deployed" }), own), null, "a gateway runs");
  assert.equal(VR.notStarted(state(null), own), null, "not known yet");
  const first = VR.notStarted(state({ state: "starting", no_gateway: true }), own);
  assert.ok(/being set up/.test(first.text) && !first.go);

  const retry = "ECONNREFUSED: Unable to connect. Is the computer able to access the url?";
  assert.equal(VR.retryText({ model: own, retry }, state(never)), "Your GPU isn't started");
  assert.equal(VR.retryText({ model: own, retry }, state({ state: "starting", no_gateway: true })), "Your GPU is being set up in AWS");
  assert.equal(VR.retryText({ model: own, retry }, state({ state: "off" })), "Connecting to your models");
  assert.match(VR.errorText(own, retry), /^Your models couldn't be reached/);
  assert.match(VR.errorText(local, retry), /^The model's server didn't answer/);
  assert.equal(VR.errorText(own, "Too long"), "Too long");
  assert.equal(VR.errorText(own, ""), "The agent stopped with an error.");
});

test("a gateway that is starting isn't shown as an error", () => {
  const retry = "ECONNREFUSED: Unable to connect. Is the computer able to access the url?";
  assert.equal(VR.retryText({ model: { providerID: "vramless", id: "x" }, retry }), "Connecting to your models");
  assert.equal(VR.retryText({ model: { providerID: "local", id: "x" }, retry }), "Trying again: " + retry);
  assert.equal(VR.retryText({ model: { providerID: "vramless", id: "x" }, retry: "Too many requests" }), "Trying again: Too many requests");
});

test("an AWS sign-in that ended asks for it, only from the person's own gateway", () => {
  const retry = "the GPU can't be started: your AWS sign-in has ended: sign in again in the Vramless app, or run `aws sso login`";
  const mine = { model: { providerID: "vramless", id: "x" }, retry }, other = { model: { providerID: "local", id: "x" }, retry };
  assert.equal(VR.retryText(mine), "Your AWS sign-in has ended. This goes on once you sign in");
  assert.equal(VR.awaitsAws(mine), true);
  assert.equal(VR.awaitsAws(other), false);
  assert.equal(VR.awaitsAws({ ...mine, retry: null }), false);
  assert.equal(VR.awaitsAws({ ...mine, retry: "AWS refuses the credentials of your profile \"keys\": renew them" }), true);
});

test("the efforts are the model's own", () => {
  const same = (a, b) => assert.equal(JSON.stringify(a), JSON.stringify(b)); // the page has its own Array
  const models = [["vramless", "muse", ["high", "low", "medium", "xhigh"]], ["vramless", "qwen", ["high", "low", "none", "xhigh"]], ["amazon-bedrock", "ergo", []], ["local", "odd", ["turbo", "default", "low"]]]
    .map(([providerID, id, v]) => ({ providerID, id, variants: v.map(id => ({ id })) }));
  const m = i => ({ providerID: models[i].providerID, id: models[i].id }), names = i => VR.effortsOf(models, m(i)).map(e => e.name);
  same(names(0), ["Default", "Low", "Medium", "High", "Extra high"]);
  same(names(1), ["Default", "Off", "Low", "High", "Extra high"]);
  same(names(2), []);
  same(names(3), ["Default", "Low", "Turbo"]);
  assert.equal(VR.effortsOf(models, { providerID: "vramless", id: "gone" }), null);
  assert.equal(VR.effortsOf(models, null), null);
  same(VR.withEffort(models, m(0), "medium"), { ...m(0), variant: "medium" });
  // Qwen4 has no medium, and opencode would refuse the message.
  same(VR.withEffort(models, { ...m(1), variant: "medium" }, "medium"), m(1));
  same(VR.withEffort(models, m(3), "default"), m(3));
  const text = (i, value) => VR.effortText(VR.effortsOf(models, m(i)), value);
  same([text(0, "xhigh"), text(1, "none"), text(1, "medium"), text(0, "none")], ["Extra high effort", "No thinking", "Default effort", "Default effort"]);
});

test("a message keeps its pictures and the files it mentions", () => {
  same(VR.userMsg("m1", { text: "See @a.js", files: [{ data: "AAAA", mime: "image/png", name: "x.png" }, { data: "", mime: "text/plain", name: "a.js", mention: { start: 4, end: 9, text: "@a.js" } }] }),
    { kind: "user", id: "m1", text: "See @a.js", pics: [{ name: "x.png", uri: "data:image/png;base64,AAAA" }], files: ["a.js"], skills: [] });
  same(VR.userMsg("m2", {}), { kind: "user", id: "m2", text: "", pics: [], files: [], skills: [] });
});

test("undo hides a message and what follows until it comes back or is replaced", () => {
  const edit = { type: "tool", id: "c", name: "edit", state: { status: "completed", input: {}, content: [], metadata: { files: [{ additions: 2, deletions: 1 }] } } };
  const fresh = () => { const s = VR.newState(); s.tasks.s = { id: "s", asks: [], syncedAt: 0, msgs: [{ kind: "user", id: "u1", text: "a" }, { kind: "assistant", id: "a1", content: [] }, { kind: "user", id: "u2", text: "b" }, { kind: "assistant", id: "a2", content: [edit] }] }; return s; };
  const s = fresh(), t = s.tasks.s, ev = (type, data) => VR.applyEvent(s, { type, created: 9, data: { sessionID: "s", ...data } });
  assert.equal(VR.undone(t), null);
  ev("session.revert.staged", { revert: { messageID: "u2", files: [{ file: "x" }] } });
  same(VR.shownMsgs(t).map(m => m.id), ["u1", "a1"]);
  same(VR.undone(t), { n: 1, files: 1, kept: false });
  t.revert = { messageID: "u2", files: [] };
  assert.equal(VR.undone(t).kept, true, "files had changed and none came back");
  ev("session.revert.cleared", {});
  assert.equal(VR.shownMsgs(t).length, 4);
  ev("session.revert.staged", { revert: { messageID: "u2" } });
  ev("session.revert.committed", { to: "u2" });
  same(t.msgs.map(m => m.id), ["u1", "a1"]);
  t.revert = { messageID: "gone" };
  assert.equal(VR.shownMsgs(t).length, 2, "a message that isn't there hides nothing");
});

test("how full the conversation is", () => {
  const s = VR.newState(), big = { providerID: "v", id: "big", limit: { context: 1000000 } }, small = { providerID: "v", id: "small", limit: { context: 100000 } };
  s.models = [big, small, { providerID: "v", id: "unknown" }];
  const answer = (id, input) => ({ kind: "assistant", id, content: [], model: { providerID: "v", id: "small" }, tokens: { input, output: 500, reasoning: 100, cache: { read: 9000, write: 400 } } });
  const t = { msgs: [answer("a1", 40000), { kind: "assistant", id: "a2", content: [], tokens: null }], model: { providerID: "v", id: "small" } };
  same(VR.contextOf(s, t), { used: 50000, limit: 100000, share: .5 });
  same(VR.contextOf(s, { ...t, model: { providerID: "v", id: "big" } }), { used: 50000, limit: 1000000, share: .05 });
  assert.equal(VR.contextOf(s, { ...t, model: { providerID: "v", id: "unknown" } }), null);
  assert.equal(VR.contextOf(s, { ...t, msgs: [...t.msgs, { kind: "compaction", status: "completed", content: [] }] }), null, "not known right after a summary");
  assert.equal(VR.contextOf(s, { ...t, msgs: [...t.msgs, { kind: "compaction", status: "failed", content: [] }] }).used, 50000);
  same([950, 42010, 1000000, 1550000].map(VR.tokens), ["950", "42k", "1M", "1.6M"]);
});

test("the files @ offers and the ones a text mentions", () => {
  same(VR.atWord("see @src/to", 11), { start: 4, query: "src/to", kind: "file" });
  same(VR.atWord("@", 1), { start: 0, query: "", kind: "file" });
  assert.equal(VR.atWord("me@home", 7), null);
  assert.equal(VR.atWord("@a b", 4), null);
  same(VR.mentions("in @a.json and @a.js, or @b.js", ["a.js", "b.js", "c.js"]), [{ path: "a.js", start: 15, end: 20, text: "@a.js" }, { path: "b.js", start: 25, end: 30, text: "@b.js" }]);
  assert.equal(VR.mentions("see @a.js.", ["a.js"]).length, 1, "the end of a sentence");
  assert.equal(VR.fileURL("C:\\work\\my shop\\", "src/a#b.js"), "file:///C:/work/my%20shop/src/a%23b.js");
  assert.equal(VR.fileURL("/w/shop", "a.js"), "file:///w/shop/a.js");
});

test("Start building is offered once the plan is there", () => {
  const plan = { kind: "assistant", id: "a", agent: "plan", content: [{ type: "text", text: "Do it" }] }, t = { agent: "plan", running: false, asks: [], msgs: [{ kind: "user", id: "u", text: "x" }, plan] };
  assert.equal(VR.planned(t), true);
  for (const other of [{ agent: "build" }, { running: true }, { asks: [{}] }, { msgs: [t.msgs[0]] }, { msgs: [...t.msgs, t.msgs[0]] }, { revert: { messageID: "u" } }, { msgs: [{ ...plan, error: {} }] }, { msgs: [{ ...plan, agent: "build" }] }, { msgs: [] }])
    assert.equal(VR.planned({ ...t, ...other }), false, JSON.stringify(other));
});

test("a comment on a line names the file, the line and the code", () => {
  assert.equal(VR.remarkText({ file: "src/a.js", line: 3, side: "+", code: "  let a;" }, "Why?"), "src/a.js:3\n> let a;\n\nWhy?");
  assert.equal(VR.remarkText({ file: "a.js", line: 3, side: "-", code: "" }, "Keep it"), "a.js:3 (a line you removed)\n> (an empty line)\n\nKeep it");
});

test("which models read pictures", () => {
  const s = VR.newState();
  s.models = [{ providerID: "v", id: "a", capabilities: { input: ["text", "image"] } }, { providerID: "v", id: "b", capabilities: { input: ["text"] } }, { providerID: "v", id: "c" }];
  same(["a", "b", "c", "d"].map(id => VR.seesPictures(s, { providerID: "v", id })), [true, false, false, false]);
});

test("who really answered comes from the gateway, not from what was asked", () => {
  const s = VR.newState(), V = id => ({ providerID: "vramless", id });
  s.setup = { gpu: true, models: [{ id: "muse-1", served: "vramless/muse", family: "Muse Glimmer", brand: "muse" }], frontier: [{ id: "ergo", served: "vramless/ergo", name: "Amazon Ergo 1.0" }], bedrock: [{ id: "kimi", name: "Kimi K3.1", ids: ["us.moonshot.kimi"] }] };
  s.models = [{ providerID: "opencode", id: "free", name: "Free one" }];
  const m = (id, created, completed) => ({ model: V(id), time: { created, completed } });
  const t = { answered: [{ at: 1000, until: 2000, backend: "bedrock", model: "ergo", reason: "cold" }, { at: 2300, until: 2400, backend: "gpu", model: "" }, { at: 5000, until: 7000, backend: "gpu", model: "" }] };
  same(VR.whoAnswered(s, t, m("vramless/muse", 990, 2010)), { name: "Amazon Ergo 1.0", logo: "amazon", why: "Answered because your GPU was off" });
  assert.equal(VR.whoAnswered(s, t, m("vramless/muse", 990, 2290)).name, "Amazon Ergo 1.0", "its command ran on after the answer, and the next request came at once");
  same(VR.whoAnswered(s, t, m("vramless/muse", 4990, 7010)), { name: "Muse Glimmer", logo: "muse", why: "On your GPU" });
  assert.equal(VR.whoAnswered(s, t, m("vramless/muse", 9000, 9900)), null, "the GPU's model was asked for, and nobody knows who answered");
  assert.equal(VR.whoAnswered(s, {}, m("vramless/ergo", 9000, 9900)).name, "Amazon Ergo 1.0");
  assert.equal(VR.whoAnswered(s, t, { model: { providerID: "amazon-bedrock", id: "us.moonshot.kimi" } }).name, "Kimi K3.1");
  assert.equal(VR.whoAnswered(s, t, { model: { providerID: "opencode", id: "free" } }).name, "Free one");
  same(VR.whoAll(s, t, [m("vramless/muse", 990, 2010), m("vramless/muse", 4990, 7010), m("vramless/muse", 4990, 7010)]).map(w => w.name), ["Amazon Ergo 1.0", "Muse Glimmer"]);
});

test("the GPU's last minutes", () => {
  const g = (left, full, more) => ({ state: "ready", idle_left: left, left, full, ...more });
  same([[181, 1800], [180, 1800], [76, 300], [75, 300], [0, 300]].map(([l, f]) => VR.soonOff(g(l, f))), [false, true, false, true, false]);
  assert.equal(VR.soonOff(g(60, 1800, { state: "stopping" })), false);
  assert.equal(VR.soonOff(g(60, 1800, { idle_left: undefined })), false, "busy");
});

test("what is said of a watched pull request", () => {
  const w = (task, state) => ({ task, n: 1, state, note: "" }), names = l => JSON.stringify(l.map(x => x.task));
  const { calls, over } = VR.watchNews([w("a", "working"), w("b", "stuck"), w("c", "watching")], [w("a", "stuck"), w("b", "stuck"), w("d", "watching")]);
  assert.equal(names(calls), '["a"]');
  assert.equal(names(over), '["c"]');
  assert.equal(VR.watchOf({ watches: null }, { id: "a" }), null);
  assert.equal(VR.watchOf({ watches: [w("a", "stuck")] }, { id: "a" }).state, "stuck");
});

test("the daily limit warns, or blocks until the person goes on", () => {
  const s = VR.newState(), noon = Date.UTC(2026, 11, 29, 12);
  s.gpu = { today_usd: 5.2 };
  assert.equal(VR.limitOf(s, noon).over, false, "no limit");
  s.prefs.limit = 5;
  same(VR.limitOf(s, noon), { limit: 5, spent: 5.2, over: true, blocks: false });
  s.prefs.limit_stop = true;
  assert.equal(VR.limitOf(s, noon).blocks, true);
  s.passed = "2026-12-29";
  assert.equal(VR.limitOf(s, noon).blocks, false);
  assert.equal(VR.limitOf(s, noon + 864e5).blocks, true, "the next day asks again");
  s.gpu = { today_usd: null };
  assert.equal(VR.limitOf(s, noon + 864e5).over, false, "a cost that isn't known");
  same([{ providerID: "vramless" }, { providerID: "amazon-bedrock" }, { providerID: "opencode" }, null].map(VR.costs), [true, true, false, false]);
});

test("only the copies of settled tasks can be removed", () => {
  const s = VR.newState ? VR.newState() : JSON.parse(JSON.stringify(VR.state));
  const task = (id, directory, archived) => ({ id, msgs: [], asks: [], location: { directory }, archived, metadata: {}, running: false });
  s.tasks = { a: task("a", "/c/shop/a", 1), b: task("b", "/c/shop/b", 0), c: task("c", "/c/shop/c", 1), d: task("d", "/c/shop/c", 0), e: task("e", "/home/shop", 1) };
  s.copies = ["a", "b", "c", "x"].map(n => ({ dir: "/c/shop/" + n, bytes: 2e9 }));
  assert.deepEqual(JSON.parse(JSON.stringify(VR.spareCopies(s))), { dirs: ["/c/shop/a"], bytes: 2e9 });
  assert.equal(VR.size(2.34e9) + VR.size(5.2e6) + VR.size(10), "2.3 GB5 MB1 MB");
});

test("the row about a new version", () => {
  const row = more => { const r = VR.updateRow({ version: "v0.7.0", url: "https://x", ...more }); return [r.text, r.does]; };
  assert.deepEqual(row({}), ["Vramless 0.7.0 is out", "open"]);
  assert.deepEqual(row({ install: true }), ["Update to Vramless 0.7.0", "install"]);
  assert.deepEqual(row({ install: true, state: "downloading", done: 340, total: 1000 }), ["Downloading Vramless 0.7.0 · 34%", null]);
  assert.deepEqual(row({ install: true, state: "downloading" }), ["Downloading Vramless 0.7.0", null]);
  assert.deepEqual(row({ install: true, state: "installing" }), ["Installing Vramless 0.7.0", null]);
  assert.deepEqual(row({ install: true, state: "installed" }), ["Restart to finish the update", "restart"]);
  assert.deepEqual(row({ install: true, state: "failed", problem: "no" }), ["Get Vramless 0.7.0 from its page", "open"]);
});

test("the skills / offers and the ones a text asks for", () => {
  same(VR.slashWord("/rel", 4), { start: 0, query: "rel", kind: "skill" });
  same(VR.slashWord("use /", 5), { start: 4, query: "", kind: "skill" });
  for (const text of ["src/a", "/usr/bin", "1/2", "a /b c"]) assert.equal(VR.slashWord(text, text.length), null, text);
  const list = VR.ownSkills([{ id: "report", name: "Report", path: "skill://report/SKILL.md" }, { id: "release", name: "release", path: "/p/SKILL.md" }, { id: "a11y", name: "Pre-release checks", path: "/q/SKILL.md" }]);
  same(list.map(s => s.id), ["a11y", "release"], "opencode's own aren't offered");
  same(VR.findSkills(list, "Rel").map(s => s.id), ["release", "a11y"], "what starts with it comes first");
  const asks = text => VR.skillsIn(text, list).map(s => [s.text, s.start, s.end]);
  same(asks("/release now, then /a11y."), [["/release", 0, 8], ["/a11y", 19, 24]]);
  same(asks("/release /release"), [["/release", 0, 8]], "once");
  same(asks("ls /release/x, a/release and /releases, /report"), []);
  const state = { info: { skills: "C:\\Users\\me\\.vramless\\skills" } }, ask = path => [{ skill: { id: "delegate", path } }];
  assert.ok(VR.delegates(state, ask("c:/Users/me/.vramless/skills/delegate/SKILL.md")), "the app's own leads helpers");
  for (const none of [undefined, [], ask("C:\\Users\\me\\.agents\\skills\\delegate\\SKILL.md"), [{ skill: { id: "release", path: "C:/Users/me/.vramless/skills/release/SKILL.md" } }]]) assert.ok(!VR.delegates(state, none), JSON.stringify(none));
  assert.ok(!VR.delegates({}, ask("/p/delegate/SKILL.md")), "before the app said where its own are");
  assert.equal(VR.skillName("  Notes de Publi\u00e9e! v2 "), "notes-de-publiee-v2");
  assert.equal(VR.skillName("!?"), "");
  same(VR.userMsg("m", { text: "/release", skills: [{ id: "release" }] }).skills, ["release"]);
});

test("a skill the agent read is named", () => {
  same(VR.toolTitle("/p", { name: "skill", state: { status: "completed", input: { id: "x" }, metadata: { name: "Release" } } }), { verb: "Used the skill", what: "Release" });
  same(VR.toolTitle("/p", { name: "skill", state: { status: "running", input: { id: "x" } } }), { verb: "Reading the skill", what: "x" });
});

test("the pull requests # offers and the ones a text names", () => {
  same(VR.wordAt("see (#12", 8), { start: 5, query: "12", kind: "pull" });
  for (const text of ["a#1", "##", "# T", "#a b"]) assert.equal(VR.hashWord(text, text.length), null, text);
  assert.equal(VR.wordAt("@a", 2).kind + VR.wordAt("/a", 2).kind, "fileskill");
  const p = (n, title, state, draft) => ({ n, title, state, draft: !!draft, branch: "b" + n, into: "main", url: "https://x/" + n });
  const list = [p(82, "The app", "open", true), p(81, "Fix total", "merged"), p(8, "Old total", "closed"), p(80, "Total again", "open")];
  same(list.map(VR.prKind), ["draft", "closed", "closed", "open"]);
  same(VR.findPulls(list, "").map(x => x.n), [80, 82, 81, 8], "what is open comes first");
  same(VR.findPulls(list, "8").map(x => x.n), [8, 80, 81, 82]);
  same(VR.findPulls(list, "TOTAL").map(x => x.n), [80, 81, 8]);
  same(VR.pullsIn("Like #81, (#8) and #81 again, not #800, a#80 or #80px", list).map(x => [x.text, x.start, x.end]), [["#81", 5, 8], ["#8", 11, 13]]);
  assert.match(VR.pullNote(VR.pullsIn("#82", list)), /- #82 "The app": a draft, branch b82 into main, https:\/\/x\/82\n/);
});

test("the team a person can join, and who is on it", () => {
  const team = more => ({ stack: "dev", region: "us-east-1", fits: ["1M", "512K"], connected: [], ...more });
  same([team(), team({ fits: [] }), team({ fits: [], current: true }), team({ problem: "x" })].map(t => VR.teamWhy(t, false)), ["", "Full now", "", "Update Vramless"]);
  same([VR.teamWhy(team(), true), VR.teamWhy(team({ region: "ca-central-1" }), true)], ["Not in Canada", ""]);
  const full = team({ stack: "full", fits: [] }), mine = team({ stack: "mine", current: true }), open = team({ stack: "open", region: "us-west-2" });
  assert.equal(VR.teamToJoin({ teams: null }, false), null, "not looked yet");
  assert.equal(VR.teamToJoin({ teams: [full, mine] }, false), null);
  assert.equal(VR.teamToJoin({ teams: [full, mine, open] }, false).stack, "open");
  assert.equal(VR.teamNow({ teams: [full, mine, open] }).stack, "mine");
  assert.equal(VR.teamKey(open), "us-west-2/open");
  same([[], ["a"], ["a", "b"], ["a", "b", "c"], ["a", "b", "c", "d"]].map(connected => VR.whoIsOn({ connected })),
    ["Nobody else is connected now", "a is connected", "a and b are connected", "a, b and 1 other are connected", "a, b and 2 others are connected"]);
  assert.equal(VR.whoIsOn({ connected: ["a", "me"], username: "me" }), "a and me (your user name) are connected");
  assert.equal(VR.whoIsOn({ connected: ["me"], username: "me", member: true }), "me is connected", "a teammate with the same name");
});

test("the frontier model is the fallback, plans, does both or neither", () => {
  for (const { id } of VR.HELP) assert.equal(VR.helpOf(VR.helpChoice(id, "ergo")), id);
  same(VR.helpChoice("hybrid", "ergo"), { fallback: "off", hybrid: "ergo" });
});

test("the setup never suggests a GPU that is the team's", () => {
  const setup = { deployed: false, region: "a", tiers: [{ id: "budget" }, { id: "team" }], regions: [{ id: "a" }], models: [{ id: "b1", tier: "budget", types: ["s"] }, { id: "t1", tier: "team", types: ["l"] }] };
  const scores = { types: { s: { a: { score: 2 } }, l: { a: { score: 9 } } }, quotas: { a: { vcpus: 100 } }, vcpus: { s: 4, l: 8 } };
  same(VR.suggest(setup, scores, { model: "t1", region: "a" }, true), { region: "a", model: "t1" });
  same(VR.suggest(setup, scores, { model: "t1", region: "a" }, true, tier => tier === "team"), { region: "a", model: "b1" });
});

test("the computer the window shows, and whether it is there", () => {
  const S = VR.newState();
  assert.equal(VR.hostNow(S), null);
  assert.equal(VR.isAway(S), false);
  S.hosts = { name: "laptop", active: "", hosts: [{ id: "a", name: "desktop", state: "connecting" }] };
  assert.equal(VR.hostNow(S), null, "this computer");
  S.hosts.active = "a";
  assert.equal(VR.hostNow(S).name, "desktop");
  assert.equal(VR.isAway(S), true);
  assert.equal(VR.lineSays(VR.hostNow(S)), "Not there now");
  S.hosts.hosts[0].state = "connected";
  assert.equal(VR.isAway(S), false);
  const ago = min => VR.when(new Date(Date.now() - min * 60000).toISOString());
  assert.deepEqual([0, 1, 5, 60, 150, 1440, 4000].map(ago), ["just now", "1 minute ago", "5 minutes ago", "1 hour ago", "2 hours ago", "1 day ago", "2 days ago"]);
  assert.equal(VR.when("0001-01-01T00:00:00Z"), "never");
});

test("the sidebar has every computer, and says what happens on the others", () => {
  const S = VR.newState();
  assert.equal(VR.machines(S).length, 0);
  S.hosts = { name: "laptop", active: "", hosts: [] };
  assert.equal(VR.machines(S).length, 0, "alone, there is nothing to tell apart");
  S.hosts.hosts = [{ id: "a", name: "desktop" }, { id: "b", name: "server" }];
  S.others = { a: { state: "connected", projects: [], tasks: [] }, b: { state: "older", projects: [], tasks: [] } };
  const seen = () => VR.machines(S).map(c => [c.name, c.shown, VR.machineSays(c)].join());
  assert.deepEqual([...seen()], ["laptop,true,", "desktop,false,", "server,false,Update Vramless there"]);
  S.hosts.active = "b"; S.others.a.state = "connecting";
  assert.deepEqual([...seen()], ["laptop,false,", "desktop,false,Not there now", "server,true,"], "their places stay");

  const at = (...tasks) => ({ state: "connected", projects: ["/shop"], tasks: tasks.map(([id, state]) => ({ id, state })) });
  const news = (was, now) => VR.newsFrom(was, now).map(n => n.task.id + ": " + n.what).join("; ");
  assert.equal(news(undefined, at(["1", "needs-you"])), "", "the first look is no news");
  assert.equal(news(at(["1", "running"], ["2", "running"], ["3", "idle"]), at(["1", "idle"], ["2", "needs-you"], ["3", "idle"])), "1: Finished; 2: Needs your answer");
  assert.equal(news(at(["1", "needs-you"]), at(["1", "needs-you"])), "", "said once");
  assert.equal(news(at(["1", "running"]), { state: "connecting", projects: [], tasks: [] }), "", "a computer that went off finished nothing");

  // What the page keeps of its own tasks has the form of the others'.
  S.projects = ["/shop"];
  const t = (id, updated, more) => ({ id, updated, title: id, msgs: [], asks: [], location: { directory: "/shop" }, ...more });
  S.tasks = { 1: t("1", 1), 2: t("2", 2, { running: true, model: { providerID: "p", id: "m" } }), 3: t("3", 3, { archived: 5 }), 4: t("4", 4, { location: { directory: "/other" } }) };
  assert.deepEqual(JSON.parse(JSON.stringify(VR.glimpses(S).tasks)), [{ id: "2", title: "2", project: "/shop", state: "running", updated: 2, model: { providerID: "p", id: "m" } }, { id: "1", title: "1", project: "/shop", state: "idle", updated: 1, model: null }]);
});

test("an id from another computer can't lead a call elsewhere", async () => {
  const asked = [];
  const page = { URL, VR: { shown: "0a1b" }, location: { origin: "http://127.0.0.1:1", reload() { asked.push("reload"); } },
    fetch: async (url, o) => { asked.push([o.method, url, o.headers["X-Vramless-Computer"]]); return { status: 204, ok: true }; } };
  vm.runInNewContext(readFileSync(path.join(here, "..", "ui", "api.js"), "utf8"), page);
  const { api } = page.VR;
  await api.ocPost("/session/ses_1/interrupt");
  await api.oc("/session", "?location[directory]=" + encodeURIComponent("/home/a/../b"));
  page.VR.shown = "";
  await api.prefs();
  assert.deepEqual(asked, [["POST", "/api/oc/session/ses_1/interrupt", "0a1b"], ["GET", "/api/oc/session?location[directory]=%2Fhome%2Fa%2F..%2Fb", "0a1b"], ["GET", "/api/app/prefs", "here"]]);
  for (const id of ["../../app/hosts/use?1", "..\\..\\app\\update?", "%2e%2e/%2e%2e/app/update?", ".\t./.\n./app/update?", ".."])
    await assert.rejects(api.ocPost(`/session/${id}/interrupt`), /isn't a path/, id);
  assert.equal(asked.length, 3);
});

test("a command of the person's own", () => {
  for (const [text, command] of [["! aws sso login", "aws sso login"], ["  ! ls", "ls"], ["! ", ""], ["!\nls", "ls"], ["!important", null], ["!", null], ["![a](b.png)", null], ["Run ! ls", null], ["", null], [undefined, null]])
    assert.equal(VR.commandOf(text), command, JSON.stringify(text));

  const state = VR.newState(), t = state.tasks.ses_1 = { id: "ses_1", msgs: [], asks: [], syncedAt: 100, agent: "plan" };
  const on = (type, created, shell, output) => VR.applyEvent(state, { id: "evt_" + created, type, created, data: { sessionID: "ses_1", shell, output } });
  t.msgs.push({ kind: "assistant", id: "a", agent: "plan", content: [{ type: "text", ord: 0, text: "The plan." }] });
  on("session.shell.started", 50, { id: "sh_0", command: "old", status: "running" }); // the fetch had it
  assert.equal(t.msgs.length, 1);
  on("session.shell.started", 200, { id: "sh_1", command: "aws sso login", status: "running" });
  on("session.shell.started", 200, { id: "sh_1", command: "aws sso login", status: "running" }); // heard twice
  same(t.msgs[1], { kind: "shell", id: "msg_200", shell: "sh_1", command: "aws sso login", status: "running", exit: null, out: "", content: [] });
  assert.equal(VR.ranHow(t.msgs[1]), null);
  assert.ok(VR.planned(t), "a command doesn't take the plan away");
  on("session.shell.ended", 300, { id: "sh_1", command: "aws sso login", status: "exited", exit: 1 }, { output: "no\n" });
  assert.equal(t.msgs[1].out, "no\n");
  assert.equal(VR.ranHow(t.msgs[1]), "Exit code 1");
  assert.equal(VR.thoughtOf(t), "");
  for (const [m, how] of [[{ status: "exited", exit: 0 }, null], [{ status: "killed" }, "Stopped"], [{ status: "timeout" }, "Took too long"]]) assert.equal(VR.ranHow(m), how);

  assert.equal(VR.plain("\u001b[32mok\u001b[0m\r\n10%\r50%\r100%\ndone\r"), "ok\n100%\ndone");
  assert.ok(VR.pushes("git -C x push") && !VR.pushes("git status"));
});
