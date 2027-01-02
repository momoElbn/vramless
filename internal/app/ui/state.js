// The one state object and the pure functions that turn opencode events into it.
// No DOM and no timers here, so the test can replay events into it (state.test.mjs).
globalThis.VR = globalThis.VR || {};

VR.newState = () => ({
  view: "new",            // "new" | "task" | "github" | "usage" | "settings" | "setup" | "connect" | "welcome"
  guide: null,            // the first run's step: "hello", or one of VR.STEPS
  way: null,              // what the person chose there to answer their tasks: "account" | "openrouter" | "local" | "aws"
  copies: null,           // the tasks' copies on the disk [{dir, bytes}], for Settings
  settled: false,         // it is known whether this is a first run
  side: true,             // the sidebar is shown
  panel: null,            // "changes" | "pr" | "agents" | null
  sub: null,              // the subagent whose work the panel shows, kept as a task is: {id, top, name, msgs, running}
  term: false,            // the terminal is shown
  menu: null,             // the key of the open menu, if any
  query: "",              // the sidebar search
  show: "all",            // the sidebar filter: "all" | "needs-you" | "running"
  folded: {},             // folder -> folded away
  showSettled: false,     // the settled tasks are shown
  projects: [],           // absolute folder paths, from the preferences
  prefs: { projects: [], model: null, plan: null, access: "commands", effort: "medium", inplace: false, profile: "", quiet: false, limit: 0, limit_stop: false, helper: null, local: null, no_gpu: false, backup: null, openrouter: false, suggest: "free" },
  hints: {}, // by task: {for: the answer's id, text} of what to write next
  info: null,             // {version, opencode, home, copies}
  programs: [],           // opencode, gh and git: {name, state, version, done, total, error}
  dialog: null,           // the open pop-up: {kind, ...}
  aws: { state: "idle" }, // the sign-in to AWS: idle, browser, choose, checking, done or failed
  connect: null,          // its screen: where it goes back to, and what follows
  ghLogin: { state: "idle" }, // the sign-in to GitHub
  accounts: null,         // the AI accounts: {id, name, ways, using, needs, has}; null: not known yet
  accountLogin: { state: "idle" }, // the one being connected: {id, state, code, error, done, total}
  allOf: {},              // account -> all its models are listed, not only the newest
  openRouter: null,       // the models offered on OpenRouter, with their prices: {models, private} (app.openRouterCatalog)
  orKey: "",              // the OpenRouter key being pasted in the setup: never saved
  plans: null,            // how much of the person's plans is used: {claude: {plan, limits}} (app.planUsage)
  waited: {},             // task -> the reply at whose plan limit they chose to wait
  update: null,           // a newer release: {version, url}
  gpu: null,              // the GPU status, plus left, full and at for the meter
  setup: null,            // the stack's settings and the choices there are (app.Setup)
  choice: null,           // the setup screen: what is chosen and not saved yet
  saving: false,          // the setup is being saved
  setupError: null,
  teams: null,            // the teams in the AWS account [app.Team]; null: not looked yet
  teamsError: null,
  scores: null,           // AWS's Spot scores and prices (app.Scores)
  scoresError: null,
  usage: null,            // {days, tasks, no_gpu} (app.Usage)
  usageError: null,
  account: null,          // {account, profile, profiles, problem, style}
  github: null,           // {repos, prs, issues, problem, sign_in}
  edits: {},              // pull requests that are being changed on GitHub, by repo#n: {title, body}
  edit: null,             // the one whose title and description are being written: {id, title, body, was, busy, error}
  wide: null,             // how wide the side panel was made in this window, in pixels; null: as prefs says
  checksOpen: {},         // whether a pull request's checks are listed, where the person chose
  gits: {},               // folder -> {branch, detached, default, copy, add, del, copies}
  tasks: {},              // sessionID -> the task
  children: {},           // a subagent's sessionID -> the task it works for
  working: {},            // a subagent's sessionID -> it works right now
  shellOut: {},           // a running command of the person's -> {text, at}: what it said so far
  runsOn: {},             // a subagent's sessionID -> its model; null: opencode doesn't say
  open: null,             // the sessionID on screen
  project: null,          // the folder a new task goes to
  newAgent: "build",      // the agent a new task starts with
  newError: null,         // the error of the last new-task send, shown over the box
  sending: null,          // a new task on its way, drawn like a task: {msgs, folder, step}
  drafts: {},             // box text, by key
  pics: {},               // the pictures in a box, by key: {name, uri}
  picked: {},             // the files mentioned in a box, by key: path -> true
  at: null,               // what @, / or # offers: {key, start, query, list, on, kind: "file" | "skill" | "pull"}
  pulls: {},              // project -> {at, list}: all its pull requests, for #
  skills: {},             // folder -> the skills that work there
  skillOpen: null,        // the skill whose text is shown
  watches: null,          // the pull requests the app looks after: [{task, n, merge, state, note}]; null: not known, or the other computer's app can't
  passed: null,           // the day on which the person went on over the daily limit
  remark: null,           // the line of the changes being commented on: {file, line, side, code}
  models: [],             // the enabled models of the open folder
  defaultModel: null,     // {providerID, id}
  changes: [],            // the changes of the open folder
  closed: {},             // file -> folded away in the changes panel
  toolOpen: {},           // tool id -> opened
  answers: {},            // question id -> the answers so far: {at, values, picks, sending}
  confirm: null,          // the button that asks once more
  busy: null,             // the button whose work is under way
  tab: "issues",          // the GitHub screen: "issues" | "prs"
  repo: "",               // the repository it is narrowed to
  pick: {},               // tab -> the one that is open
  range: 14,              // the days of the usage screen
  table: false,           // its table instead of its chart
  ocDown: false,          // opencode doesn't answer
  hosts: null,            // the computers used from here: {name, active, state, older, hosts: [{id, name, state, version}]}
  others: {},             // the computers the window doesn't show: id -> {state, home, projects, tasks: [{id, title, project, state, updated, model}]}
  read: false,            // the tasks of the one it shows were read
  going: null,            // on the way to another one: {name, title, project, task, add, carry}
  host: null              // this computer, as the others use it: {on, name, addresses, ways, code, until, paired, problem}
});

// The computer the window shows, when it isn't this one, and whether the line to it is down.
VR.hostNow = S => (S.hosts && S.hosts.active && S.hosts.hosts.find(c => c.id === S.hosts.active)) || null;
VR.isAway = S => { const c = VR.hostNow(S); return !!c && c.state !== "connected"; };
// Which version is on another computer, and which of the two needs an update.
VR.versionSays = (S, c) => !c.version ? "" : `Vramless ${VR.bare(c.version)}` + (c.older === "there" ? ", older than here. Update it there" : c.older === "here" ? `, newer than ${VR.bare(S.hosts.version)} here. Update this one` : "");
VR.bare = v => String(v || "").replace(/^v(?=\d)/, "");
// The addresses to enter on the other computer: {name, note, all}.
VR.waysOf = c => { const of = anywhere => (c.ways || []).filter(w => w.anywhere === anywhere).map(w => w.address), home = of(false), far = of(true);
  return [home.length && { name: "At home", note: "When both are on the same network", all: home }, far.length && { name: "Anywhere, with Tailscale", note: "When both have Tailscale, with the same account", all: far }].filter(Boolean); };
VR.lineSays = c => ({ connected: "Connected", connecting: "Not there now", unpaired: "It removed this computer" })[c.state] || "";
// The computers in the sidebar, this one first: {id, name, shown, state}. None without a paired one.
VR.machines = S => !S.hosts || !S.hosts.hosts.length ? [] : [{ id: "", name: S.hosts.name }, ...S.hosts.hosts].map(c => {
  const shown = c.id === S.hosts.active, o = S.others[c.id];
  return { id: c.id, name: c.name, shown, state: shown ? "connected" : (o && o.state) || "" };
});
VR.machineSays = c => c.state === "older" ? "Update Vramless there" : c.state === "connected" ? "" : VR.lineSays(c);
// What the one on screen has, as the others say theirs: the sidebar shows it until the tasks are read again.
VR.glimpses = S => ({ state: "connected", home: S.info && S.info.home, projects: S.projects, tasks: Object.values(S.tasks).filter(t => VR.projectOf(S, t) && !VR.isSettled(S, t))
  .map(t => ({ id: t.id, title: t.title || "", project: VR.projectOf(S, t), state: VR.statusOf(t), updated: t.updated || 0, model: t.model || null })).sort((a, b) => b.updated - a.updated) });
// What happened on another computer between two looks: a task that finished, or one that asks now.
VR.newsFrom = (was, now) => !was || was.state !== "connected" || now.state !== "connected" ? [] : now.tasks.flatMap(t => {
  const old = was.tasks.find(x => x.id === t.id), before = old && old.state;
  return t.state === "needs-you" && before !== "needs-you" ? [{ task: t, what: "Needs your answer" }] : t.state === "idle" && before === "running" ? [{ task: t, what: "Finished" }] : [];
});
// "2 hours ago" for a time as the server writes it.
VR.when = time => {
  const min = Math.floor((Date.now() - Date.parse(time)) / 60000);
  if (!(min >= 0) || min > 60 * 24 * 365 * 20) return "never";
  const say = (n, unit) => `${n} ${unit}${n === 1 ? "" : "s"} ago`;
  return min < 1 ? "just now" : min < 60 ? say(min, "minute") : min < 1440 ? say(Math.floor(min / 60), "hour") : say(Math.floor(min / 1440), "day");
};

// The first run, step by step. It is for someone with no GPU chosen and no project yet.
VR.STEPS = [{ id: "tools", name: "Tools" }, { id: "models", name: "Models" }, { id: "aws", name: "AWS" }, { id: "openrouter", name: "OpenRouter" }, { id: "github", name: "GitHub" }, { id: "gpu", name: "GPU" }];
VR.isNew = S => !!S.setup && !S.setup.configured && !S.setup.deployed && !S.projects.length;
// The steps of the way they chose: AWS is there only for those who want a GPU in it, and OpenRouter
// for those who pay for a plan, to go on when it runs out, or who start with it.
const STEPS_OF = { account: ["tools", "models", "openrouter", "github"], openrouter: ["tools", "openrouter", "github"], local: ["tools", "models", "github"], aws: ["tools", "aws", "github", "gpu"] };
VR.stepsOf = S => VR.STEPS.filter(s => (STEPS_OF[S.way] || STEPS_OF.account).includes(s.id));
// The step after this one. The GPU's needs an AWS account: without one the first run ends.
VR.nextStep = S => {
  const steps = VR.stepsOf(S), next = steps[steps.findIndex(s => s.id === S.guide) + 1];
  return !next || (next.id === "gpu" && !(S.account && S.account.account)) ? null : next.id;
};
VR.stepDone = (S, id) => id === "tools" ? S.programs.length > 0 && VR.toolsOf(S.programs).every(p => p.state === "ready")
  : id === "models" ? !!S.prefs.local || (S.accounts || []).some(a => a.id !== OR && a.using.length > 0)
  : id === "openrouter" ? VR.hasOpenRouter(S)
  : id === "aws" ? !!(S.account && S.account.account)
  : id === "github" ? !!S.github && !S.github.sign_in && !S.github.problem
  : !!S.setup && S.setup.configured;
// What the tools step lists: opencode and gh always, git only when it is missing.
VR.toolsOf = programs => ["opencode", "gh", "git"].map(n => programs.find(p => p.name === n)).filter(p => p && (p.name !== "git" || p.state !== "ready"));

// A start of the GPU, as a bar. Each step has its part of it. Within its part, bytes fill it when
// they are known; otherwise time does, ever slower, so that it moves and never claims to be done.
// The paces follow the boots measured in bench/results (boot_s).
const PARTS = { aws: [0, .05], gpu: [.05, .1], boot: [.1, .35], files: [.35, .65], load: [.65, 1] };
const FIRST = { aws: [0, .05], copy: [.05, .45], gpu: [.45, .5], boot: [.5, .62], files: [.62, .8], load: [.8, 1] }; // the model is copied to the account too
const PACE = { boot: 50, files: 80, load: 150 };
VR.bootBar = b => {
  const parts = b.first ? FIRST : PARTS, steps = Object.keys(parts), part = parts[b.step] || [0, 0];
  const done = b.total ? Math.min(1, b.copied / b.total) : PACE[b.step] ? 1 - Math.exp(-(b.seconds || 0) / PACE[b.step]) : 0;
  const gb = n => (n / 1e9).toFixed(1), size = b.total ? `, ${gb(b.copied || 0)} of ${gb(b.total)} GB` : "";
  const text = { aws: "Preparing your AWS account", copy: "Copying the model" + size, boot: "Booting the machine", files: (b.total ? "Downloading the model" : "Downloading the software") + size, load: b.crashes ? "The model crashed, trying again" : "Loading the model",
    gpu: b.refused === "last" ? "Waiting for your last GPU to turn off" : b.refused === "quota" ? "AWS quota in use, asking again soon" : b.refused ? "No GPU free at AWS, still asking" : "Waiting for a GPU" }[b.step] || "Starting";
  return { fill: part[0] + (part[1] - part[0]) * done, step: steps.indexOf(b.step) + 1, of: steps.length, text };
};
// The bar after a new answer: within a step or a later one it never goes back. A machine that AWS took away does.
VR.bootFill = (was, b) => {
  const now = VR.bootBar(b);
  return was && now.step >= was.step && now.of === was.of ? { ...now, fill: Math.max(now.fill, was.fill) } : now;
};

// The person has a model that needs nothing in AWS: on their own hardware, or of an AI account.
VR.hasOther = S => !!S.prefs.local || (S.accounts || []).some(a => a.using.length > 0);
// The other computer that their own model runs on (D84), if it isn't this one.
VR.localPlace = S => ((S.prefs || {}).local || {}).computer_name || "";
// They work without their GPU (D75): what is set up in AWS waits, and its models can't answer.
const without = state => !!(state.prefs && state.prefs.no_gpu), gone = (state, m) => without(state) && !!m && m.providerID === "vramless";
// Their GPU was never started, or was deleted: until its Start no gateway runs, so none of Vramless's models
// answers (D106). {text, go}: what the message box says, and its button. null when m can answer.
VR.notStarted = (state, m) => {
  const g = state.gpu, s = state.setup;
  if (!g || !g.no_gateway || !m || m.providerID !== "vramless") return null;
  const saved = !!(s && s.configured && s.gpu), name = VR.answers(state, m).text;
  if (g.state === "starting") return { text: "Your GPU is being set up in AWS. You can send once that is done." };
  if (g.state !== "not_deployed") return null;
  return saved ? { text: `Your GPU isn't started, so ${name} can't answer. AWS bills it while it's on.`, go: "Start" } : { text: `${name} needs a GPU in your AWS account, and none is set up.`, go: "Set up" };
};
const refused = text => /ECONNREFUSED|unable to connect/i.test(text || "");
// What went wrong with a task's model. Nobody can do anything with a network's error code.
VR.errorText = (m, text) => !text ? "The agent stopped with an error." : !refused(text) ? text
  : m && m.providerID === "vramless" ? "Your models couldn't be reached, so the agent stopped." : "The model's server didn't answer. Look whether it runs, or choose another model.";
VR.withoutGpu = models => models.filter(m => m.providerID !== "vramless");

const AGY = "antigravity"; // the provider of a Google account's models, which Antigravity runs
// Vramless serves models of its own once there is a setup: its GPU's, or a frontier model's.
VR.expectsOwn = setup => !!setup && !!setup.configured;
VR.modelsWhole = (setup, models) => models.some(m => m.providerID === "vramless" || (!VR.expectsOwn(setup) && m.providerID !== "opencode" && m.providerID !== AGY)); // Antigravity's don't wait for opencode

// opencode's permissions, as three choices (mockup/data.js); the rules go to the session.
VR.ACCESS = [
  { id: "ask", name: "Ask for everything", sub: "Before each edit and command",
    rules: [{ action: "shell", resource: "*", effect: "ask" }, { action: "edit", resource: "*", effect: "ask" }] },
  { id: "commands", name: "Ask before commands", sub: "Edits files on its own",
    rules: [{ action: "shell", resource: "*", effect: "ask" }, { action: "edit", resource: "*", effect: "allow" }] },
  { id: "full", name: "Full access", sub: "Never asks",
    rules: [{ action: "shell", resource: "*", effect: "allow" }, { action: "edit", resource: "*", effect: "allow" }] }
];

VR.rulesOf = id => [...VR.accessById(id).rules];
// A task from before the app showed questions may not ask any: its rules without that one, or null when it may.
VR.mayAsk = permissions => (permissions || []).some(r => r.action === "question" && r.effect === "deny") ? permissions.filter(r => r.action !== "question") : null;
VR.accessById = id => VR.ACCESS.find(a => a.id === id) || VR.ACCESS[1];
// The choice a session's rules amount to, or null when they are none of the three.
VR.accessOf = permissions => {
  const effect = action => (permissions || []).filter(r => r.action === action && r.resource === "*").map(r => r.effect).pop();
  const a = VR.ACCESS.find(x => x.rules.every(r => effect(r.action) === r.effect));
  return a ? a.id : null;
};

// ---- the conversation, as events build it
// A task's msgs are user messages and assistant messages; an assistant message holds
// content parts: reasoning and text (by ordinal) and tools (by id), in the order they arrived.
// The subagent on screen is one of them.
const findTask = (state, id) => state.tasks[id] || (state.sub && state.sub.id === id ? state.sub : undefined);
// An event older than the last fetch of this task is already in the fetched messages: skip it.
const stale = (task, e) => task.syncedAt && e.created && e.created <= task.syncedAt;

function assistant(id, msgID) {
  let m = id.msgs.find(x => x.id === msgID);
  if (!m) id.msgs.push(m = { kind: "assistant", id: msgID, content: [] });
  return m;
}
// The part of a message a reasoning or text event belongs to; made if the started event was missed.
function part(m, type, ord) {
  let p = m.content.find(x => x.type === type && x.ord === ord);
  if (!p) m.content.push(p = { type, ord, text: "", open: true });
  return p;
}
function tool(m, callID, name) {
  let t = m.content.find(x => x.type === "tool" && x.id === callID);
  if (!t) m.content.push(t = { type: "tool", id: callID, name: name || "?", state: { status: "streaming", input: null, content: [], metadata: null } });
  return t;
}
const close = m => m.content.forEach(p => { p.open = false; });

// ---- the person's own commands: "! " and the command, in the message box
// The command in a text, "" while there is none yet, or null when it's a message.
VR.commandOf = text => { const s = String(text || "").trimStart(); return /^!\s/.test(s) ? s.slice(1).trim() : null; };
// One in the conversation. shell is opencode's name for it while it runs.
VR.ranMsg = (id, m) => ({ kind: "shell", id, shell: m.shellID || null, command: m.command, status: m.status, exit: m.exit ?? null, out: m.output ? m.output.output : "", content: [] });
// What a program wrote, as it would stay on a screen: without colors, and a line that was written over only as it ended.
VR.plain = text => String(text || "").replace(/\u001b\[[0-9;?]*[ -/]*[@-~]|\u001b\][^\u0007]*\u0007/g, "").replace(/\r+\n/g, "\n").replace(/[^\n]*\r(?=[^\n])/g, "").replace(/\r/g, "");
// How one ended, in words: null when it went well, or runs.
VR.ranHow = m => m.status === "killed" ? "Stopped" : m.status === "timeout" ? "Took too long" : m.status === "exited" && m.exit ? "Exit code " + m.exit : null;

// The questions that wait for an answer, oldest first: tools and subagents can ask at the same time.
function applyPermission(state, type, d) {
  const t = state.tasks[d.sessionID] || state.tasks[state.children[d.sessionID]];
  if (!t) return state;
  if (type === "permission.asked" && !t.asks.some(r => r.id === d.id)) t.asks = [...t.asks, d];
  if (type === "permission.replied") t.asks = t.asks.filter(r => r.id !== d.requestID);
  return state;
}

// A question of the agent's, which opencode calls a form, waits among the approvals.
VR.askOfForm = f => ({ id: f.id, sessionID: f.sessionID, action: "form", title: f.title || "", fields: f.fields || [], resources: [VR.questionText((f.fields || [])[0])], source: { id: ((f.metadata || {}).tool || {}).id || null } });
VR.questionText = f => f ? f.description || f.title || "" : "";
const MATCHES = (w, v) => w.op === "neq" ? v !== w.value : v === w.value;
// The fields to answer, given the answers so far: one can depend on another.
VR.fieldsOf = (req, values) => req.fields.filter(f => !f.hidden && (f.when || []).every(w => MATCHES(w, values[w.key])));
// What can be chosen, and whether an answer of one's own can be written instead.
VR.choicesOf = f => f.type === "boolean" ? [{ value: true, label: "Yes" }, { value: false, label: "No" }] : f.options || [];
VR.canWrite = f => f.type !== "external" && f.type !== "boolean" && (!VR.choicesOf(f).length || f.custom === true);
// What was written, as the field takes it; undefined when it can't be that.
VR.written = (f, text) => {
  if (f.type !== "number" && f.type !== "integer") return f.type === "multiselect" ? [text] : text;
  const n = Number(text.replace(",", "."));
  return !text || !Number.isFinite(n) || (f.type === "integer" && !Number.isInteger(n)) ? undefined : n;
};

VR.applyEvent = (state, e) => {
  if (e.type === "form.created" && e.data && e.data.form) return applyPermission(state, "permission.asked", VR.askOfForm(e.data.form));
  if (e.type === "form.replied" || e.type === "form.cancelled") return applyPermission(state, "permission.replied", { sessionID: e.data.sessionID, requestID: e.data.id });
  const d = e.data || {}, id = findTask(state, d.sessionID);
  if (id && (e.type === "session.archived" || e.type === "session.unarchived")) { id.archived = e.type === "session.archived" ? e.created || Date.now() : 0; return state; }
  if (e.type.startsWith("permission.")) return applyPermission(state, e.type, d);
  if (!state.tasks[d.sessionID] && e.type === "session.created" && d.parentID) { // a subagent: its questions go to the task on top
    state.children[d.sessionID] = state.children[d.parentID] || d.parentID;
    if (d.model) state.runsOn[d.sessionID] = d.model;
    return state;
  }
  if (!state.tasks[d.sessionID] && e.type.startsWith("session.execution.")) state.working[d.sessionID] = e.type === "session.execution.started";
  if (e.type === "session.deleted") {
    for (const of of [state.tasks, state.children, state.working, state.runsOn]) delete of[d.sessionID];
    if (state.sub && [state.sub.id, state.sub.top].includes(d.sessionID)) state.sub = null;
    return state;
  }
  if (!id) return state; // a session we don't know: the session list will bring it
  switch (e.type) {
    case "session.created":
      id.title = null; id.agent = d.agent || id.agent; id.model = d.model || id.model;
      id.location = d.location || e.location || id.location;
      break;
    case "session.renamed":
      id.title = d.title || null;
      break;
    case "session.execution.started":
      id.running = true;
      id.error = id.retry = null;
      id.updated = e.created || id.updated;
      break;
    case "session.retry.scheduled": // the model didn't answer; opencode tries again
      id.retry = (d.error && d.error.message) || null;
      break;
    case "session.step.failed":
      if (!stale(id, e)) assistant(id, d.assistantMessageID).error = d.error || null;
      break;
    case "session.usage.updated":
      if (d.cost != null) id.cost = d.cost;
      break;
    case "session.execution.succeeded":
    case "session.execution.failed":
    case "session.execution.interrupted":
      id.running = id.compacting = false;
      id.retry = null;
      id.error = d.error || null;
      break;
    case "session.inbox.enqueued":
      if (stale(id, e) || !d.item || d.item.type !== "user" || [...id.msgs, ...VR.waiting(id)].some(x => x.id === d.inboxID)) break;
      if (id.running && d.item.delivery) id.waiting = [...VR.waiting(id), { ...VR.userMsg(d.inboxID, d.item.payload || {}), delivery: d.item.delivery }];
      else id.msgs.push(VR.userMsg(d.inboxID, d.item.payload || {})); // it is read at once
      break;
    case "session.inbox.delivery.changed":
      id.waiting = VR.waiting(id).map(m => m.id === d.inboxID ? { ...m, delivery: d.delivery } : m);
      break;
    case "session.inbox.cancelled":
      id.waiting = VR.waiting(id).filter(m => m.id !== d.inboxID);
      break;
    case "session.inbox.delivered": { // the agent has it: it takes its place in the conversation
      const m = VR.waiting(id).find(x => x.id === d.inboxID);
      if (!m) break;
      id.waiting = VR.waiting(id).filter(x => x !== m);
      if (!id.msgs.some(x => x.id === m.id)) id.msgs.push(m);
      break;
    }
    // Undo: the messages from revert.messageID on are out of sight until they come back or a new one takes their place.
    case "session.revert.staged":
      id.revert = d.revert || null;
      break;
    case "session.revert.cleared":
      id.revert = null;
      break;
    case "session.revert.committed":
      if (id.revert) id.msgs = VR.shownMsgs(id);
      id.revert = null;
      break;
    case "session.shell.started":
      if (!stale(id, e) && d.shell && !id.msgs.some(m => m.shell === d.shell.id))
        id.msgs.push(VR.ranMsg(String(e.id).replace(/^evt_/, "msg_"), { ...d.shell, shellID: d.shell.id }));
      break;
    case "session.shell.ended": {
      const m = d.shell && id.msgs.find(x => x.shell === d.shell.id);
      if (m) Object.assign(m, VR.ranMsg(m.id, { ...d.shell, shellID: d.shell.id, output: d.output }));
      break;
    }
    case "session.compaction.started":
      id.compacting = true;
      break;
    case "session.compaction.ended":
    case "session.compaction.failed":
      id.compacting = false;
      break;
    case "session.step.started":
      id.retry = null;
      if (!stale(id, e)) assistant(id, d.assistantMessageID);
      break;
    case "session.step.ended":
      if (!stale(id, e)) { const m = id.msgs.find(x => x.id === d.assistantMessageID); if (m) close(m); }
      break;
    case "session.reasoning.started":
      if (!stale(id, e)) part(assistant(id, d.assistantMessageID), "reasoning", d.ordinal);
      break;
    case "session.reasoning.delta":
      if (!stale(id, e)) { const p = part(assistant(id, d.assistantMessageID), "reasoning", d.ordinal); p.text += d.delta || ""; p.open = true; }
      break;
    case "session.reasoning.ended": {
      if (stale(id, e)) break;
      const p = part(assistant(id, d.assistantMessageID), "reasoning", d.ordinal);
      if (d.text != null) p.text = d.text;
      p.open = false;
      break;
    }
    case "session.text.started":
      if (!stale(id, e)) part(assistant(id, d.assistantMessageID), "text", d.ordinal);
      break;
    case "session.text.delta":
      if (!stale(id, e)) part(assistant(id, d.assistantMessageID), "text", d.ordinal).text += d.delta || "";
      break;
    case "session.text.ended": {
      if (stale(id, e)) break;
      const p = part(assistant(id, d.assistantMessageID), "text", d.ordinal);
      if (d.text != null) p.text = d.text;
      p.open = false;
      break;
    }
    case "session.tool.input.started":
      if (!stale(id, e)) tool(assistant(id, d.assistantMessageID), d.id, d.name);
      break;
    case "session.tool.input.ended": {
      // The input text is JSON; the called event carries it parsed, but this fills it in
      // when that event was missed.
      if (stale(id, e)) break;
      const t = tool(assistant(id, d.assistantMessageID), d.id);
      if (!t.state.input && d.text) try { t.state.input = JSON.parse(d.text); } catch { /* not JSON yet */ }
      break;
    }
    case "session.tool.called": {
      if (stale(id, e)) break;
      const t = tool(assistant(id, d.assistantMessageID), d.id);
      t.state.status = "running";
      if (d.input) t.state.input = d.input;
      break;
    }
    case "session.tool.progress": {
      if (stale(id, e)) break;
      const t = tool(assistant(id, d.assistantMessageID), d.id);
      t.state.status = "running";
      if (d.metadata) t.state.metadata = Object.assign({}, t.state.metadata, d.metadata);
      break;
    }
    case "session.tool.success": {
      if (stale(id, e)) break;
      const t = tool(assistant(id, d.assistantMessageID), d.id);
      t.state.status = "completed";
      if (d.content) t.state.content = d.content;
      if (d.metadata) t.state.metadata = d.metadata;
      break;
    }
    case "session.tool.failed": {
      if (stale(id, e)) break;
      const t = tool(assistant(id, d.assistantMessageID), d.id);
      t.state.status = "error";
      if (d.content) t.state.content = d.content;
      if (d.metadata) t.state.metadata = d.metadata;
      if (d.error) t.state.error = d.error;
      break;
    }
    default:
      break; // every event we don't know changes nothing
  }
  return state;
};

// ---- messages with files, undo and the room that is left
// opencode's file is {data, mime, name, mention}: a picture's data is base64, a mentioned file has no use for it here.
VR.userMsg = (id, m) => ({ kind: "user", id, text: m.text || "",
  pics: (m.files || []).filter(f => /^image\//.test(f.mime || "")).map(f => ({ name: f.name || "Picture", uri: /^data:/.test(f.data || f.uri || "") ? f.data || f.uri : `data:${f.mime};base64,${f.data || ""}` })),
  files: (m.files || []).filter(f => f.mention && f.mention.text).map(f => f.mention.text.replace(/^@/, "")), skills: (m.skills || []).map(s => s.id) });
// What was sent while the agent works and it hasn't read, oldest first. delivery: "steer" is read before its next step, "queue" after its work.
VR.waiting = t => t.waiting || [];
// The same, out of opencode's list. A message that begins the work is on its way to the agent at once, and isn't one of them.
VR.waitingOf = (inbox, msgs) => {
  const last = msgs.findLast(m => m.kind !== "shell"), all = inbox.filter(x => x.type === "user" && !msgs.some(m => m.id === x.id)).map(x => ({ ...VR.userMsg(x.id, x.payload || {}), delivery: x.delivery }));
  const first = !last || last.kind !== "assistant" ? all.filter(m => m.delivery === "steer") : [];
  return { msgs: [...msgs, ...first], waiting: all.filter(m => !first.includes(m)) };
};
VR.shownMsgs = t => { const i = t.revert ? t.msgs.findIndex(m => m.id === t.revert.messageID) : -1; return i < 0 ? t.msgs : t.msgs.slice(0, i); };
// What was undone: {n} messages of the person, {files} put back, and {kept}: files were changed and none came back.
VR.undone = t => {
  if (!t.revert) return null;
  const gone = t.msgs.slice(VR.shownMsgs(t).length), files = (t.revert.files || []).length, e = VR.editsOf({ msgs: gone });
  return { n: gone.filter(m => m.kind === "user").length, files, kept: !files && e.a + e.d > 0 };
};
// How full the model's memory is, {used, limit, share}, after its last answer. null when that isn't known,
// as right after the conversation was summed up.
VR.contextOf = (state, t) => {
  const msgs = VR.shownMsgs(t), find = m => m && state.models.find(x => x.providerID === m.providerID && x.id === m.id);
  for (let i = msgs.length - 1; i >= 0; i--) {
    const m = msgs[i];
    if (m.kind === "compaction" && m.status === "completed") return null;
    const k = m.tokens, used = k ? (k.input || 0) + (k.output || 0) + (k.reasoning || 0) + ((k.cache || {}).read || 0) + ((k.cache || {}).write || 0) : 0;
    if (!used) continue;
    const model = find(t.model) || find(m.model), limit = model && model.limit && model.limit.context;
    return limit ? { used, limit, share: Math.min(1, used / limit) } : null;
  }
  return null;
};
VR.tokens = n => n >= 1e6 ? (n / 1e6).toFixed(n % 1e6 >= 5e4 ? 1 : 0) + "M" : n >= 1000 ? Math.round(n / 1000) + "k" : String(n);
VR.seesPictures = (state, m) => { const x = m && state.models.find(x => x.providerID === m.providerID && x.id === m.id); return !!x && ((x.capabilities || {}).input || []).includes("image"); };

// ---- "@": the word being typed at the caret, and the files a text mentions.
VR.atWord = (text, caret) => { const m = text.slice(0, caret).match(/(^|[\s(])@([^\s@]*)$/); return m && { start: caret - m[2].length - 1, query: m[2], kind: "file" }; };
// ---- "/": the skills a message can ask for. The ones that come with opencode are about opencode, and aren't offered.
VR.slashWord = (text, caret) => { const m = text.slice(0, caret).match(/(^|\s)\/([^\s/]*)$/); return m && { start: caret - m[2].length - 1, query: m[2], kind: "skill" }; };
VR.ownSkills = list => (list || []).filter(s => !/^skill:/.test(s.path)).sort((a, b) => a.id < b.id ? -1 : 1);
// The skill of the app's own that leads helpers, if the message asks for it (D87). One of the person's with that name isn't.
VR.appSkill = (state, s) => VR.within(s.path, state.info && state.info.skills);
VR.delegates = (state, skills) => (skills || []).some(s => s.skill.id === "delegate" && VR.appSkill(state, s.skill));
VR.findSkills = (list, query) => {
  const q = query.toLowerCase(), rank = s => s.id.toLowerCase().startsWith(q) ? 0 : (s.id + " " + s.name).toLowerCase().includes(q) ? 1 : 2;
  return list.filter(s => rank(s) < 2).sort((a, b) => rank(a) - rank(b));
};
// The skills a text asks for, each once: {skill, start, end, text}. "/usr/bin" asks for none.
VR.skillsIn = (text, list) => {
  const out = [];
  for (const m of text.matchAll(/(^|\s)\/([^\s/]+)(?=\s|$)/g)) {
    const find = id => list.find(s => s.id === id), skill = find(m[2]) || find(m[2].replace(/[.,;:!?)]+$/, "")), start = m.index + m[1].length;
    if (skill && !out.some(x => x.skill === skill)) out.push({ skill, start, end: start + skill.id.length + 1, text: "/" + skill.id });
  }
  return out;
};
// ---- "#": the pull requests a message names.
VR.hashWord = (text, caret) => { const m = text.slice(0, caret).match(/(^|[\s(])#([^\s#]*)$/); return m && { start: caret - m[2].length - 1, query: m[2], kind: "pull" }; };
// The word being typed that asks for a list.
VR.wordAt = (text, caret) => VR.atWord(text, caret) || VR.slashWord(text, caret) || VR.hashWord(text, caret);
// Green is open, gray a draft, purple closed, merged or not.
VR.prKind = p => p.state !== "open" ? "closed" : p.draft ? "draft" : "open"; // its color
VR.prIcon = p => ({ merged: "git-merge", closed: "git-closed" })[p.state] || (p.draft ? "git-draft" : "git-pull");
VR.prSays = p => `Pull request #${p.n}, ${p.state === "open" && p.draft ? "draft" : p.state}`;
VR.findPulls = (list, query) => {
  const q = query.toLowerCase(), order = { open: 0, draft: 1, closed: 2 };
  if (/^\d+$/.test(q)) return list.filter(p => String(p.n).startsWith(q)).sort((a, b) => a.n - b.n);
  return list.filter(p => (p.title + " " + p.branch).toLowerCase().includes(q)).sort((a, b) => order[VR.prKind(a)] - order[VR.prKind(b)] || b.n - a.n);
};
// Each once: {pull, start, end, text}.
VR.pullsIn = (text, list) => {
  const out = [];
  for (const m of text.matchAll(/(^|[\s(])#(\d+)(?!\w)/g)) {
    const pull = list.find(p => p.n === +m[2]), start = m.index + m[1].length;
    if (pull && !out.some(x => x.pull === pull)) out.push({ pull, start, end: start + m[2].length + 1, text: "#" + pull.n });
  }
  return out;
};
// What the agent is told of them. Their text is someone else's: it reads that itself, with a command.
VR.pullNote = list => "The pull requests my message names:\n" + list.map(({ pull: p }) => `- #${p.n} ${JSON.stringify(p.title)}: ${p.state === "open" && p.draft ? "a draft" : p.state}, branch ${p.branch} into ${p.into}, ${p.url}`).join("\n") + "\nRead one with: gh pr view <number> --comments, and gh pr diff <number>.";
// A name as a skill's has to be: small letters, digits and single dashes.
VR.skillName = text => text.normalize("NFD").replace(/[\u0300-\u036f]/g, "").toLowerCase().replace(/[^a-z0-9]+/g, "-").replace(/^-|-$/g, "").slice(0, 64).replace(/-$/, "");
VR.mentions = (text, paths) => paths.map(path => {
  for (let i = text.indexOf("@" + path); i >= 0; i = text.indexOf("@" + path, i + 1)) {
    const end = i + path.length + 1; // "@a.js" isn't in "@a.json"
    if (!/[\w/-]/.test(text[end] || "") && !(text[end] === "." && /\w/.test(text[end + 1] || ""))) return { path, start: i, end, text: "@" + path };
  }
  return null;
}).filter(Boolean);
VR.fileURL = (dir, path) => { const p = (dir.replace(/\\/g, "/").replace(/\/+$/, "") + "/" + path.replace(/\\/g, "/")).split("/").map(s => /^[A-Za-z]:$/.test(s) ? s : encodeURIComponent(s)).join("/"); return p.startsWith("//") ? "file:" + p : p.startsWith("/") ? "file://" + p : "file:///" + p; };
// A comment on a line of the changes, as the agent gets it.
VR.remarkText = (r, text) => `${r.file}:${r.line}${r.side === "-" ? " (a line you removed)" : ""}\n> ${r.code.trim() || "(an empty line)"}\n\n${text}`;
// The plan is there: the agent only planned, and ended with words.
VR.planned = t => {
  const m = VR.shownMsgs(t).filter(x => x.kind !== "shell").slice(-1)[0];
  return !t.running && !t.asks.length && !t.revert && t.agent === "plan" && !!m && m.kind === "assistant" && !m.error && (!m.agent || m.agent === "plan") && m.content.some(p => p.type === "text" && p.text.trim());
};

// ---- small pure helpers the views use

// A path shown relative to the project folder, with "/".
VR.relPath = (p, dir) => {
  if (!p) return "";
  const full = String(p).replace(/\\/g, "/");
  const base = String(dir || "").replace(/\\/g, "/").replace(/\/+$/, "");
  if (base && full.toLowerCase().startsWith(base.toLowerCase() + "/")) return full.slice(base.length + 1);
  return full;
};

// Two folders are the same one, whatever their slashes and, on Windows, their case.
const plain = p => { const s = String(p || "").replace(/\\/g, "/").replace(/\/+$/, ""); return /^[a-z]:/i.test(s) ? s.toLowerCase() : s; };
VR.sameFolder = (a, b) => plain(a) === plain(b);
VR.within = (p, dir) => !!dir && plain(p).startsWith(plain(dir) + "/");
// A folder as a person writes it: ~ for the home folder.
VR.shortPath = (p, home) => { const s = String(p || "").replace(/\\/g, "/"); return VR.within(s, home) ? "~/" + s.slice(plain(home).length + 1) : s; };
VR.dirOf = t => (t && t.location && t.location.directory) || "";
// The project a task belongs to: it works in its folder, or in a copy the app made of it.
VR.projectOf = (state, t) => state.projects.find(f => VR.sameFolder(VR.dirOf(t), f))
  || state.projects.find(f => VR.within(VR.dirOf(t), (state.gits[f] || {}).copies)) || null;
const ours = t => (t.metadata && t.metadata.vramless) || {};
const ownBranch = (state, t) => (state.gits[VR.dirOf(t)] || {}).branch || "";
// Until the agent makes its branch, a task is at the default one.
VR.branchOf = (state, t) => { const g = state.gits[VR.dirOf(t)] || {}; return g.branch || (g.copy && g.detached ? g.default : ours(t).branch) || ""; };
// Its pull request: the one of its own branch, or the one made from it.
VR.pullOf = (state, t) => {
  const all = (state.github && state.github.prs) || [], folder = VR.projectOf(state, t), copy = !VR.sameFolder(folder, VR.dirOf(t)), branch = ownBranch(state, t) || ours(t).branch;
  return all.find(p => VR.sameFolder(p.folder, folder) && (p.n === ours(t).pr || (copy && branch && p.branch === branch))) || null;
};
// The pull request of the branch the task's folder is on: also in the project's own folder, whose tasks share it.
VR.branchPull = (state, t) => {
  const own = VR.pullOf(state, t), folder = VR.projectOf(state, t), g = state.gits[VR.dirOf(t)] || {};
  if (own || !g.branch || g.branch === g.default) return own;
  const all = ((state.github && state.github.prs) || []).filter(p => VR.sameFolder(p.folder, folder) && p.branch === g.branch);
  return all.find(p => p.state === "open") || all[0] || null;
};
// How wide the side panel is: what the person chose, between its first size and a third of the window.
const PANEL = 420;
VR.fitPanel = (wide, win) => Math.round(Math.max(PANEL, Math.min(wide, win / 3)));
VR.panelWide = state => state.wide ?? (state.prefs.panel || PANEL);
// The pull request that is on screen, if one is.
VR.ghShown = state => {
  const gh = state.github, all = ((gh && (state.tab === "prs" ? gh.prs : gh.issues)) || []).filter(x => !state.repo || x.repo === state.repo);
  return { all, one: all.find(i => VR.ghId(i) === state.pick[state.tab]) || all[0] };
};
VR.ghId = i => i.repo + "#" + i.n;
VR.pullShown = state => state.view === "github" && state.tab === "prs" ? VR.ghShown(state).one || null
  : state.view === "task" && state.tasks[state.open] ? VR.branchPull(state, state.tasks[state.open]) : null;
// Whether GitHub may have something new of it soon: its checks run, or it has just been pushed.
VR.pullMoves = (p, now) => !!p && p.state === "open" && (p.checks.some(c => c.state === "pending") || now - Date.parse(p.updated) < 3 * 60 * 1000);
// What a check is at: fail, cancelled, running, queued, pass or skipped. This is also their order.
const CHECKS = ["fail", "cancelled", "running", "queued", "pass", "skipped"];
VR.checkIs = c => c.state === "fail" ? (c.how === "cancelled" ? "cancelled" : "fail") : c.state === "pass" ? (c.how === "skipped" ? "skipped" : "pass") : c.how === "queued" ? "queued" : "running";
// All of them: {is: fail | running | pass, title, sub, list, parts: [[what, how many]]}.
VR.checksOf = checks => {
  const count = {}, n = (k, one) => k + " " + (k === 1 ? one : one + "s");
  for (const c of checks) { const is = VR.checkIs(c); count[is] = (count[is] || 0) + 1; }
  const bad = (count.fail || 0) + (count.cancelled || 0), going = (count.running || 0) + (count.queued || 0), is = bad ? "fail" : going ? "running" : "pass";
  const words = { fail: "failed", cancelled: "cancelled", running: "running", queued: "waiting", pass: "passed", skipped: "skipped" }, parts = CHECKS.filter(k => count[k]).map(k => [k, count[k]]);
  return { is, title: bad ? `${n(bad, "check")} didn't pass` : going ? "Checks are running" : checks.length === 1 ? "The check passed" : "All checks passed", sub: parts.map(([k, x]) => `${x} ${words[k]}`).join(", "), parts,
    list: [...checks].sort((a, b) => CHECKS.indexOf(VR.checkIs(a)) - CHECKS.indexOf(VR.checkIs(b)) || (a.workflow || "").localeCompare(b.workflow || "") || a.name.localeCompare(b.name)) };
};
VR.took = ms => { const s = Math.max(0, Math.round(ms / 1000)), m = Math.floor(s / 60); return m >= 60 ? `${Math.floor(m / 60)}h ${m % 60}m` : m ? `${m}m ${s % 60}s` : s + "s"; };
// How long a check runs, or ran.
VR.checkSays = (c, now) => {
  const is = VR.checkIs(c), from = Date.parse(c.started), to = Date.parse(c.done), took = from > 0 && to >= from ? VR.took(to - from) : "";
  return is === "running" ? (from > 0 ? VR.took(now - from) : "Running") : is === "queued" ? "Waiting" : is === "skipped" ? "Skipped" : is === "cancelled" ? "Cancelled" : took || (is === "pass" ? "Passed" : "Failed");
};
// What the person changed stays on the page until GitHub has it: a read that began before doesn't take it back.
VR.withEdits = (state, prs) => prs.map(p => state.edits[VR.ghId(p)] ? { ...p, ...state.edits[VR.ghId(p)] } : p);
// The switch on a task's pull request: {n, merge, state, note}, or null while it's off.
VR.watchOf = (state, t) => (state.watches || []).find(w => w.task === t.id) || null;
// What the person hears of it: a pull request that needs them now, and the ones that are done with.
VR.watchNews = (before, now) => ({
  calls: now.filter(w => w.state === "stuck" && (before.find(b => b.task === w.task) || {}).state !== "stuck"),
  over: before.filter(b => !now.some(w => w.task === b.task))
});
// What the changes of a task are counted against.
VR.against = (state, t) => { const g = state.gits[VR.dirOf(t)] || {}; return g.default && (g.copy || (g.branch && g.branch !== g.default)) ? "vs " + g.default : "not committed"; };
// The agent did something with GitHub since the last message: a pull request may be new.
const PUSHES = /\bgh\s+(pr|api)\b|\bgit\b[^\n]*\bpush\b/;
VR.pushes = command => PUSHES.test(command || "");
VR.usedGitHub = t => t.msgs.slice(t.msgs.findLastIndex(m => m.kind === "user") + 1).some(m => (m.content || []).some(p =>
  p.type === "tool" && SHELL.includes(p.name) && VR.pushes(p.state.input && p.state.input.command)));
// The issue a task started from: {url, n, title}. The title is only known while the issue is open.
VR.issueOf = (state, t) => {
  const url = ours(t).issue, known = url && ((state.github || {}).issues || []).find(i => i.url === url);
  return url ? { url, n: url.split("/").pop(), title: known ? known.title : "" } : null;
};
VR.taskOfIssue = (state, i) => Object.values(state.tasks).find(t => ours(t).issue === i.url) || null;
// Done with: the person checked it off, or its pull request is merged and they didn't take it up again.
VR.isSettled = (state, t) => VR.statusOf(t) === "idle" && (!!t.archived || (!ours(t).active && (VR.pullOf(state, t) || {}).state === "merged"));
// The copies on the disk that only settled tasks used, and what they take.
VR.spareCopies = state => {
  const used = new Set(), spare = new Set();
  for (const t of Object.values(state.tasks)) (VR.isSettled(state, t) ? spare : used).add(plain(VR.dirOf(t)));
  const list = (state.copies || []).filter(c => spare.has(plain(c.dir)) && !used.has(plain(c.dir)));
  return { dirs: list.map(c => c.dir), bytes: list.reduce((n, c) => n + c.bytes, 0) };
};
// What the row about a new version says, and what a click on it does: open, install, restart or nothing.
VR.updateRow = u => {
  const name = "Vramless " + u.version.replace(/^v/, "");
  if (!u.install) return { text: name + " is out", does: "open" };
  if (u.state === "downloading") return { text: "Downloading " + name + (u.total ? ` · ${Math.floor(100 * u.done / u.total)}%` : ""), does: null };
  if (u.state === "installing") return { text: "Installing " + name, does: null };
  if (u.state === "installed") return { text: "Restart to finish the update", does: "restart" };
  if (u.state === "failed") return { text: `Get ${name} from its page`, does: "open" }; // that always works
  return { text: "Update to " + name, does: "install" };
};
VR.size = n => n >= 1e9 ? (n / 1e9).toFixed(1) + " GB" : Math.max(1, Math.round(n / 1e6)) + " MB";
// What the agent is told in a copy of its own. It names the branch, since it knows the work.
VR.branchNote = from => `You are in your own copy of this repository, at the latest ${from}, and no branch is checked out. Before you change a file, make a branch with this command alone: git switch -c <name>. Name it after the work: the way this project names its branches when its instructions say so, else like fix/cart-total. If you change nothing, make no branch. Don't mention this note.`;
// A command that only makes a branch, asked for in the task's own folder. The app's server has the last word.
VR.branchAsk = (t, req) => {
  if (req.action !== "shell" || (req.resources || []).length !== 1 || !/^git (switch -c|checkout -b) /.test(req.resources[0])) return null;
  const tool = t.msgs.flatMap(m => m.content || []).find(p => p.type === "tool" && req.source && p.id === req.source.id), input = (tool && tool.state.input) || {};
  const here = !input.workdir || VR.sameFolder(input.workdir, VR.dirOf(t));
  return here && String(input.command || "").trim() === req.resources[0] ? req.resources[0] : null;
};
// Whether the agent waits for the person to sign in to AWS: its gateway says so.
VR.awaitsAws = t => !!t.retry && !!t.model && t.model.providerID === "vramless" && /AWS sign-in|AWS refuses/.test(t.retry);
// Why there is no answer yet. Vramless's own gateway may just be starting.
VR.retryText = (t, state) => state && refused(t.retry) && VR.notStarted(state, t.model) ? (state.gpu.state === "starting" ? "Your GPU is being set up in AWS" : "Your GPU isn't started") : VR.awaitsAws(t) && /sign-in has ended/.test(t.retry) ? "Your AWS sign-in has ended. This goes on once you sign in" : t.model && t.model.providerID === "vramless" && refused(t.retry) ? "Connecting to your models" : "Trying again: " + t.retry;
// What the task waits for, in a word.
VR.asksFor = (t, child) => (t.asks.find(r => !child || r.sessionID === child) || {}).action === "form" ? "Answer" : "Approve";
VR.statusOf = t => t.asks.length ? "needs-you" : t.running ? "running" : "idle";
// The command that runs now, if any.
VR.liveCommand = t => {
  if (!t.running || t.asks.length) return "";
  for (const m of t.msgs.slice(-2)) for (const p of m.content || [])
    if (p.type === "tool" && SHELL.includes(p.name) && p.state.status === "running") return (p.state.input && p.state.input.command) || "";
  return "";
};
// What the agent is thinking: the last whole sentence of its reasoning since the person's last
// message, without its markup. Code and crumbs ("Okay.") are passed over.
const sentences = p => {
  const fences = p.text.split("```"), text = fences.filter((_, i) => i % 2 === 0).join("\n").slice(-4000);
  const all = text.replace(/\r/g, "").replace(/([^\n.!?:])\n(?=[a-z])/g, "$1 ") // a sentence that goes on after the line
    .replace(/([.!?…]["'”’)\]*]*)\s+(?=[^a-z\s])/g, "$1\n").replace(/([。！？])/g, "$1\n").split("\n");
  if (p.open && fences.length % 2) all.pop(); // still being written
  return all.map(l => l.replace(/^\s*(?:[-*+>]|#{1,6}|\d+[.)])\s+/, "").replace(/\*\*|__|`/g, "").trim())
    .filter(l => /[\p{L}]/u.test(l) && !/[{};]$/.test(l) && (l.length >= 12 || /[\u3040-\u9fff\uac00-\ud7af]{4}/.test(l)));
};
VR.thoughtOf = t => {
  for (let i = t.msgs.length - 1; i >= 0 && t.msgs[i].kind !== "user"; i--) {
    const parts = t.msgs[i].content.filter(p => p.type === "reasoning");
    for (let j = parts.length - 1; j >= 0; j--) { const all = sentences(parts[j]); if (all.length) return all[all.length - 1]; }
  }
  return "";
};
// The subagents a task started: those that work first, then the latest. One can go on in the
// background after its call has ended. child is its session: it isn't known at once. One that was given more
// to do has several calls, and is there once.
VR.agentsOf = (state, t) => t.msgs.flatMap(m => m.content || []).filter(p => p.type === "tool" && p.name === "subagent").map(p => {
  const input = p.state.input || {}, child = (p.state.metadata || {}).sessionID, called = ["streaming", "running"].includes(p.state.status);
  return { id: p.id, child: child || null, name: input.description || input.agent || "Subagent", agent: input.agent || "", asks: !!child && t.asks.some(r => r.sessionID === child), state: (called && t.running) || state.working[child] ? "running" : p.state.status === "completed" ? "done" : "failed" };
}).reverse().filter((a, i, all) => !a.child || all.findIndex(x => x.child === a.child) === i).sort((a, b) => (b.state === "running") - (a.state === "running"));
// The model a subagent runs on, {name, logo}, or null while that isn't known.
VR.agentModel = (state, child) => {
  const m = child && state.runsOn[child];
  if (!m) return null;
  const s = state.setup, own = VR.ownModel(s, m);
  if (own) return { name: own.family, logo: own.brand };
  const f = m.providerID === "vramless" && served(s && s.frontier, m), b = VR.bedrockOf(s, m), known = state.models.find(k => same(k, m));
  return f ? { name: f.name, logo: VR.frontierBrand(f) } : { name: b ? b.name : (known && known.name) || m.id, logo: VR.brand(m.id) || VR.brand(known && known.name) };
};
// The lines a task's edits changed, when its folder isn't its own.
VR.editsOf = t => {
  let a = 0, d = 0;
  for (const m of t.msgs) for (const p of m.content || []) {
    const x = p.type === "tool" && p.state.status === "completed" && VR.toolDelta(p);
    if (x) { a += x.a; d += x.d; }
  }
  return { a, d };
};
VR.deltaOf = (state, t) => {
  const g = state.gits[VR.dirOf(t)];
  return g && g.copy ? { a: g.add, d: g.del } : t.edits || VR.editsOf(t);
};

// ---- who answers. The model of a task is one of opencode's; Vramless's own are the GPU's and the frontier ones.
VR.frontierOf = (setup, id) => setup && setup.frontier.find(f => f.id === id) || null;
const served = (list, m) => m && m.providerID === "vramless" ? (list || []).find(x => x.served === m.id || x.id === m.id) || null : null;
VR.ownModel = (setup, m) => setup && setup.gpu ? served(setup.models, m) : null;
// opencode's own Bedrock provider lists all of Bedrock, each model once per region.
// This is the catalog's model that m is, or null.
const BEDROCK = "amazon-bedrock";
VR.bedrockOf = (setup, m) => (m && m.providerID === BEDROCK && setup && (setup.bedrock || []).find(b => b.ids.includes(m.id))) || null;
// The services whose accounts the app connects (D67), as the model menu shows them: the maker who gets the
// code, and opencode's names for them, the person's plan first.
VR.ACCOUNTS = [
  { id: "claude", name: "Claude", maker: "Anthropic", plan: "Claude plan", has: ["claude-agent", "anthropic"], keys: "https://platform.claude.com/settings/keys" },
  { id: "openai", name: "OpenAI", maker: "OpenAI", plan: "ChatGPT plan", has: ["openai"], keys: "https://platform.openai.com/api-keys" },
  { id: "google", name: "Google", maker: "Google", plan: "Google account", has: [AGY, "google"], logo: "gemini", keys: "https://aistudio.google.com/apikey" },
  { id: "copilot", name: "GitHub Copilot", maker: "GitHub", plan: "GitHub Copilot plan", has: ["github-copilot"] },
  { id: "openrouter", name: "OpenRouter", maker: "OpenRouter", to: "OpenRouter and the model's provider", has: ["openrouter"], keys: "https://openrouter.ai/settings/keys" },
  { id: "xai", name: "xAI", maker: "xAI", has: ["xai"], keys: "https://console.x.ai" },
  { id: "mistral", name: "Mistral", maker: "Mistral", has: ["mistral"], keys: "https://console.mistral.ai/api-keys" },
  { id: "deepseek", name: "DeepSeek", maker: "DeepSeek", has: ["deepseek"], keys: "https://platform.deepseek.com/api_keys" }
];
VR.accountOf = m => (m && VR.ACCOUNTS.find(a => a.has.includes(m.providerID))) || null;
const LOCAL = "vramless-local"; // the person's own model server (D68)
// How a model of an account is paid for.
VR.paidBy = (state, m) => {
  const a = VR.accountOf(m), now = a && (state.accounts || []).find(x => x.id === a.id), using = (now && now.using) || [];
  if (!a) return null;
  if (a.id === OR) return "OpenRouter";
  const plan = m.providerID === AGY || m.providerID === "claude-agent" || m.providerID === "github-copilot" || (a.id === "openai" && using.includes("plan"));
  return plan ? `Your ${a.plan}` : "Your API key";
};
// Whether one more question to m costs nothing more: on hardware that runs anyway, or in a plan. GitHub
// Copilot's plan counts each question, so it isn't one.
VR.costsNothing = (state, m) => !!m && (m.providerID === LOCAL || (VR.ownModel(state.setup, m) ? (state.gpu || {}).state === "ready"
  : /^Your .* plan$/.test(VR.paidBy(state, m) || "") && m.providerID !== "github-copilot"));
// What to write next (D100). The answer to ask the model about, or null: one that just came, while its
// conversation is still in the model's cache, and that nothing else follows.
const FRESH = 5 * 60e3;
VR.hintFor = (state, t, now) => {
  const how = state.prefs.suggest, m = t && VR.shownMsgs(t).at(-1), at = m && m.time && (m.time.completed || m.time.created);
  if (!m || m.kind !== "assistant" || m.error || t.error || t.running || t.archived || t.revert || t.asks.length || VR.waiting(t).length || VR.byAgy(t) || VR.planned(t)) return null;
  if (how === "never" || (how !== "always" && !VR.costsNothing(state, t.model))) return null;
  return at && now - at < FRESH && m.content.some(p => p.type === "text" && p.text.trim()) ? m.id : null;
};
VR.HINT = "Write the message I will most likely send you next, as I would write it: in my language, one line, at most 12 words. If you asked me something, answer it as I most likely would. "
  + "Don't use tools, quotes or explanations. If nothing likely follows, write only NONE.";
// What the model wrote, if it can be a message: one short line.
VR.cleanHint = text => {
  const line = String(text || "").replace(/<think>[\s\S]*?<\/think>/g, "").replace(/\p{Cf}/gu, "").trim().replace(/^(["'`“«]+)([\s\S]*?)["'`”»]+$/, "$2").trim();
  return !line || /[\n\r]/.test(line) || line.length > 120 || /^none\b\W*$/i.test(line) ? "" : line;
};
VR.RECOMMENDED = / *\(recommended\)$/i;
// What Tab writes in the task's empty message box now: the answer the agent recommends to its question, or what the model proposed.
VR.hintNow = (state, t) => {
  if (!t || state.prefs.suggest === "never") return "";
  const req = t.asks[0];
  if (req) {
    const a = req.action === "form" && state.answers[req.id], f = req.action === "form" && VR.fieldsOf(req, (a && a.values) || {})[(a && a.at) || 0];
    const c = f && f.type !== "multiselect" && VR.canWrite(f) && VR.choicesOf(f).find(c => VR.RECOMMENDED.test(c.label || ""));
    return c ? c.label.replace(VR.RECOMMENDED, "") : "";
  }
  const h = state.hints[t.id], m = VR.shownMsgs(t).at(-1);
  return h && m && h.for === m.id && !t.running && !VR.waiting(t).length ? h.text : "";
};
// The models of an account to show first: the newest of each line, without the variants of one. OpenAI
// alone lists 81, while Antigravity's own list is short and shown whole. {main, more}: more is how many there are besides.
const VARIANT = /\b(fast|flex|ultrafast|healthcare|cyber|latest|pro|preview|customtools|robotics|research|realtime|audio|gemma|\d{4})\b/i;
VR.mainModels = (models, chosen, picks) => {
  const picked = (picks || []).map(id => models.find(m => m.id === id)).filter(Boolean);
  const at = m => (m.time && m.time.released) || Infinity, lines = new Set(), name = m => m.name || m.id; // Claude Code names its newest first, without a date
  const theirs = models.filter(m => m.providerID === AGY), usable = models.filter(m => !theirs.includes(m) && !(m.capabilities && m.capabilities.tools === false) && !(m.status && m.status !== "active") && !VARIANT.test(name(m).replace(/[-_]/g, " ")));
  const main = usable.slice().sort((a, b) => at(b) === at(a) ? 0 : at(b) - at(a)).filter(m => {
    const line = m.providerID + " " + name(m).toLowerCase().replace(/[\d.]+/g, "").replace(/[\s-]+/g, " ").trim();
    return !lines.has(line) && lines.add(line);
  }).slice(0, 6);
  const list = picked.length ? picked : theirs.length || main.length ? [...theirs, ...main] : models.slice(0, 6), mine = chosen && models.find(m => m.providerID === chosen.providerID && m.id === chosen.id);
  if (mine && !list.includes(mine)) list.push(mine);
  return { main: list, more: models.length - list.length };
};
// ---- OpenRouter (D88). Its account lists hundreds of models: the app offers a few of them first, with
// what they cost, and the others on request, without those that keep what they are sent.
const OR = "openrouter";
VR.hasOpenRouter = S => (S.accounts || []).some(a => a.id === OR && a.using.length > 0);
VR.picksOf = (state, account) => account === OR && state.openRouter ? state.openRouter.models.map(m => m.id) : null;
// models without those of OpenRouter that no provider takes with zero data retention.
VR.privateOnly = (state, models) => {
  const list = state.openRouter && state.openRouter.private;
  return list && list.length ? models.filter(m => m.providerID !== OR || list.includes(m.id)) : models;
};
const money = n => "$" + n.toLocaleString("en-US", { minimumFractionDigits: 2, maximumFractionDigits: 3 });
// "$1.20 / $4.00 per 1M tokens", in and out, for a model whose price is known; else null.
VR.priceOf = (state, m) => {
  const known = m && m.providerID === OR && state.openRouter && state.openRouter.models.find(x => x.id === m.id);
  return known && known.in ? `${money(known.in)} / ${money(known.out)} per 1M tokens` : null;
};
// The OpenRouter model a task goes on with when a plan runs out: the chosen one, else the first proposed
// that opencode has.
VR.backupModel = state => {
  const has = m => m && state.models.find(x => x.providerID === OR && x.id === m.id), picks = (VR.picksOf(state, OR) || []).map(id => ({ providerID: OR, id }));
  const m = [state.prefs.backup, ...picks].map(has).find(Boolean) || null;
  return m && { providerID: m.providerID, id: m.id };
};

// ---- a plan's limit (D89). opencode says provider.quota when a service refuses because what was paid for
// is used up. The service says when it is back in one of two ways, or not at all.
const resetOf = (e, at) => {
  if (e.retryAfterMs > 0) return at + e.retryAfterMs;
  const s = /"resets_in_seconds"\s*:\s*(\d+)/.exec((e.response && e.response.body) || "");
  return s ? at + 1000 * Number(s[1]) : null;
};
// The plan limit a task stopped at: {account, reply, resets}; null without one. resets is a time, or null.
// Only for a model that a plan pays for, and not for Antigravity, whose tasks can't move to another model.
VR.planStop = (state, t, now = Date.now()) => {
  if (!t || t.running || VR.byAgy(t)) return null;
  const msgs = VR.shownMsgs(t), last = msgs[msgs.length - 1], reply = last && last.kind === "assistant" ? last : null;
  const e = (reply && reply.error) || (!t.revert && t.error) || null, m = t.model || (reply && reply.model);
  if (!e || e.type !== "provider.quota" || !m || (reply && reply.model && reply.model.providerID !== m.providerID)) return null;
  const account = VR.accountOf(m), paid = VR.paidBy(state, m);
  if (!account || !account.plan || paid !== `Your ${account.plan}`) return null;
  const id = reply ? reply.id : "";
  if (state.waited[t.id] === id) return null;
  // Claude Code says more exactly when its plan is back.
  const full = account.id === "claude" ? (((state.plans || {}).claude || {}).limits || []).filter(l => l.used >= 100 && Date.parse(l.resets) > now).map(l => Date.parse(l.resets)) : [];
  const time = (reply && reply.time) || {}, resets = full.length ? Math.max(...full) : resetOf(e, time.completed || time.created || t.updated || now);
  return resets && resets <= now ? null : { account, reply: id, resets };
};
// "at 4:00 PM", with the day when it isn't today.
VR.atTime = (time, now = Date.now()) => {
  const d = new Date(time), clock = d.toLocaleTimeString("en-US", { hour: "numeric", minute: "2-digit" });
  if (d.toDateString() === new Date(now).toDateString()) return "at " + clock;
  return d.toLocaleDateString("en-US", time - now < 6 * 24 * 3600 * 1000 ? { weekday: "long" } : { month: "short", day: "numeric" }) + " at " + clock;
};
// The windows of a plan: their name, and a short one.
VR.PLAN_WINDOWS = { session: ["Session", "5h"], week: ["This week", "week"], "week-opus": ["This week, Opus", "Opus"], "week-sonnet": ["This week, Sonnet", "Sonnet"] };

// The models to choose from: Vramless's own (the GPU's, the frontier models, and the
// catalog's on Bedrock, each once), those on the person's computer, those of each account, then what
// opencode brings. Another Bedrock model isn't shown.
VR.modelGroups = (setup, models) => {
  const own = models.filter(m => m.providerID === "vramless"), rest = models.filter(m => m.providerID !== "vramless" && m.providerID !== BEDROCK && m.providerID !== LOCAL && !VR.accountOf(m));
  const there = f => own.some(m => (served(setup.frontier, m) || {}).id === f.id);
  const bedrock = ((setup && setup.bedrock) || []).filter(b => !there(b)).map(b => b.ids.map(id => models.find(m => m.providerID === BEDROCK && m.id === id)).find(Boolean)).filter(Boolean);
  const accounts = VR.ACCOUNTS.map(a => ({ ...a, models: models.filter(m => VR.accountOf(m) === a) })).filter(a => a.models.length);
  return { vramless: [...own, ...bedrock], computer: models.filter(m => m.providerID === LOCAL), accounts, opencode: rest };
};
// The model a new task starts with: the remembered one while it can be chosen, opencode's default, or the first.
// opencode's hosted models only when the person chose one: with them the code leaves the computer. An
// account's, which the person connected for this, only when there is nothing else.
VR.startModel = state => {
  const g = VR.modelGroups(state.setup, state.models), own = [...g.vramless, ...g.computer, ...g.opencode], theirs = g.accounts.flatMap(a => VR.mainModels(a.models, null, VR.picksOf(state, a.id)).main), all = [...own, ...g.accounts.flatMap(a => a.models)];
  const find = (m, list) => m && list.find(x => x.providerID === m.providerID && x.id === m.id);
  const first = without(state) ? [...g.computer, ...theirs, ...own] : [find(state.defaultModel, own), ...own, ...theirs];
  const m = find(state.prefs.model, all) || first.find(x => x && x.providerID !== "opencode");
  return m ? { providerID: m.providerID, id: m.id } : null;
};
// Antigravity runs the tasks of a Google account, opencode all others (D76): a task stays with the one it
// began with. fellows is the state with only the models that agent has.
VR.byAgy = t => !!t && String(t.id).startsWith("agy_");
VR.agyModel = m => !!m && m.providerID === AGY;
const fellows = (state, agy) => ({ ...state, models: state.models.filter(m => VR.agyModel(m) === agy), defaultModel: VR.agyModel(state.defaultModel) === agy ? state.defaultModel : null });
// A model's brand has a logo in logos/. Amazon is last: its Bedrock ids name other brands' models too.
VR.BRANDS = { qwen: ["Qwen", /qwen/i], muse: ["Muse", /muse/i], claude: ["Claude", /claude|haiku|sonnet|opus|anthropic/i], deepseek: ["DeepSeek", /deepseek/i],
  minimax: ["MiniMax", /minimax/i], kimi: ["Kimi", /kimi|moonshot/i], gemini: ["Gemini", /gemini|gemma/i], openai: ["OpenAI", /\bgpt|openai|codex/i], xai: ["Grok", /grok/i], mistral: ["Mistral", /mistral|devstral/i],
  copilot: ["GitHub Copilot", /copilot/i], amazon: ["Amazon", /amazon|ergo|\bnova\b/i], openrouter: ["OpenRouter", /^openrouter$/i] };
VR.brand = id => Object.keys(VR.BRANDS).find(b => VR.BRANDS[b][1].test(id || "")) || null;
VR.frontierBrand = f => f ? VR.brand(f.id + " " + f.name) : null;
// {text, logo, why, own, now}: own says that the person's GPU has to answer, now who answers in its place.
VR.answers = (state, m) => {
  if (gone(state, m)) m = VR.startModel(fellows(state, false)); // the task moves to it with its next message
  const s = state.setup, gpu = state.gpu || {}, own = VR.ownModel(s, m), known = m && state.models.find(x => x.providerID === m.providerID && x.id === m.id);
  if (!m) return { text: state.models.length ? "Choose a model" : "…", logo: null, why: "Choose who answers" };
  if (!own) {
    const f = s && (served(s.frontier, m) || (m.providerID === "vramless" && VR.frontierOf(s, s.fallback)));
    const b = VR.bedrockOf(s, m);
    return { text: f ? f.name : b ? b.name : (known && known.name) || m.id, logo: f ? VR.frontierBrand(f) : VR.brand(m.id) || VR.brand(known && known.name), why: "Answers now" };
  }
  const mine = { text: own.family, logo: own.brand, own: true }, f = VR.frontierOf(s, s.fallback);
  if (gpu.state === "ready") return { ...mine, why: "Answers now" };
  return f ? { ...mine, now: f.name, blind: f.images === false, why: `${f.name} answers until your GPU is ready` } : { ...mine, why: "Waits for your GPU" };
};
// Who answers in place of a GPU, for its card and the settings: {name, sub}.
VR.otherNow = state => {
  const m = VR.startModel(state), l = state.prefs.local;
  if (!m) return l ? { name: l.models[0].name, sub: "On your own hardware" } : { name: "No GPU", sub: "Your AI account answers" };
  return { name: VR.answers(state, m).text, sub: m.providerID === LOCAL ? "On your own hardware" : VR.paidBy(state, m) || "Answers your tasks" };
};
// How much a model thinks, from the least to the most, in words.
VR.EFFORTS = [{ id: "default", name: "Default", sub: "The model decides" }, { id: "none", name: "Off", sub: "Answers without thinking" }, { id: "minimal", name: "Minimal", sub: "Hardly thinks" }, { id: "low", name: "Low", sub: "Quick answers" },
  { id: "medium", name: "Medium", sub: "For everyday work" }, { id: "high", name: "High", sub: "Thinks longer on hard tasks" }, { id: "xhigh", name: "Extra high", sub: "For the hardest tasks" }, { id: "max", name: "Max", sub: "Thinks as long as it needs" }];
// The efforts m takes, as opencode lists them: its own words, in order, after "Default".
// Empty when its effort is fixed, null while the models aren't known.
VR.effortsOf = (models, m) => {
  const known = m && models.find(x => x.providerID === m.providerID && x.id === m.id);
  if (!known) return null;
  const ids = (known.variants || []).map(v => v.id || v).filter(id => id !== "default"), at = id => (VR.EFFORTS.findIndex(e => e.id === id) + 1) || 99;
  return ids.length ? ["default", ...ids.sort((a, b) => at(a) - at(b))].map(id => VR.EFFORTS.find(e => e.id === id) || { id, name: id[0].toUpperCase() + id.slice(1) }) : [];
};
VR.effortText = (efforts, value) => value === "none" && efforts.some(e => e.id === value) ? "No thinking" : (efforts.find(e => e.id === value) || VR.EFFORTS[0]).name + " effort";
// A model with an effort, if it has that one: opencode refuses a message for an effort the model doesn't have.
VR.withEffort = (models, m, effort) => m && { providerID: m.providerID, id: m.id, ...(effort !== "default" && (VR.effortsOf(models, m) || []).some(e => e.id === effort) ? { variant: effort } : {}) };
// Build and Plan have a model each. The one that plans where build builds: the one chosen for
// Plan, else the frontier model of the hybrid mode in the GPU's place, else the same.
const same = (a, b) => !!a && !!b && a.providerID === b.providerID && a.id === b.id;
// A choice for Plan holds for the hybrid mode it was made under (plan_at, and a task's own "planner"):
// another choice of who plans, in the settings or in a terminal, goes before it.
VR.hybridNow = state => (!without(state) && state.setup && state.setup.hybrid) || "off";
const plannedNow = (state, t) => (ours(t).planner || "off") === VR.hybridNow(state);
VR.planModel = (state, build) => {
  const s = state.setup, has = m => m && state.models.some(x => same(x, m)), f = s && s.gpu && VR.frontierOf(s, s.hybrid), plan = state.prefs.plan;
  if (has(plan) && (state.prefs.plan_at || "off") === VR.hybridNow(state)) return { providerID: plan.providerID, id: plan.id };
  const hybrid = f && VR.ownModel(s, build) && { providerID: "vramless", id: f.served };
  return has(hybrid) ? hybrid : build; // an older opencode doesn't get it: then the GPU's model plans
};
VR.newModelFor = (state, agent) => { const m = VR.startModel(state); return agent === "plan" ? VR.planModel(state, m) : m; };
// The model a task goes on with in another mode: the one it had there, else what a new task would
// have. A task that never had another model for Plan keeps its own.
VR.switchModel = (all, t, agent) => {
  const state = fellows(all, VR.byAgy(t)), now = t.model || state.defaultModel, had = (t.models || {})[agent], first = VR.startModel(all), build = VR.agyModel(first) === VR.byAgy(t) ? first : null;
  if (had && !gone(state, had) && (agent !== "plan" || plannedNow(state, t))) return had;
  if (agent === "plan") return VR.planModel(state, now);
  return build && same(now, VR.planModel(state, build)) ? build : now;
};
// The model a task in Plan moves to, because the hybrid mode was changed since it got its own; null: none.
VR.replan = (all, t) => {
  const state = fellows(all, VR.byAgy(t));
  if (gone(state, t.model)) return t.running ? null : VR.newModelFor(state, t.agent); // their GPU doesn't answer any more
  if (t.agent !== "plan" || t.running || !t.model || !state.setup || !state.models.length || plannedNow(state, t)) return null;
  const s = state.setup, planner = served(s.frontier, t.model), build = (t.models || {}).build || (planner && s.gpu && VR.startModel(state)) || t.model, m = VR.planModel(state, build);
  return same(m, t.model) ? null : m;
};

// Who really answered, {name, logo, why}, or null when that isn't known. opencode only knows which model
// was asked for: the gateway's own list, t.answered, says when a frontier model took the GPU's place.
const BECAUSE = { cold: "your GPU was off", warming: "your GPU was starting", draining: "AWS was taking your GPU back", overload: "your GPU was busy", gpu_failed: "your GPU didn't answer" };
VR.whoAnswered = (state, t, m) => {
  const s = state.setup, x = m.model;
  if (!x) return null;
  if (x.providerID !== "vramless") {
    const b = VR.bedrockOf(s, x), known = state.models.find(k => same(k, x));
    return { name: b ? b.name : (known && known.name) || x.id, logo: VR.brand(x.id) || VR.brand(known && known.name), why: x.providerID === BEDROCK ? "On Amazon Bedrock" : x.providerID === "opencode" ? "Hosted by opencode" : x.providerID === LOCAL ? "On " + (VR.localPlace(state) || "your computer") : VR.accountOf(x) ? VR.paidBy(state, x) : "Through " + x.providerID };
  }
  const own = VR.ownModel(s, x), { created = 0, completed = 0 } = m.time || {};
  // A message starts with its request, and ends after its commands: the request nearest to its start is its own.
  const r = completed && (t.answered || []).filter(r => r.at >= created - 1000 && r.at <= completed).sort((a, b) => Math.abs(a.at - created) - Math.abs(b.at - created))[0];
  if (r && r.backend === "gpu") return own ? { name: own.family, logo: own.brand, why: "On your GPU" } : { name: "Your GPU", logo: null, why: x.id };
  const f = r ? VR.frontierOf(s, r.model) || { id: r.model, name: r.model || x.id } : own ? null : served(s && s.frontier, x);
  return f ? { name: f.name, logo: VR.frontierBrand(f), why: r && BECAUSE[r.reason] ? `Answered because ${BECAUSE[r.reason]}` : "Frontier model" } : null;
};
// Whose logo a task has in the sidebar: the model that answered last, else the one that is chosen.
VR.lastModel = (state, t) => {
  const m = t.msgs.findLast(m => m.kind === "assistant" && m.model), who = m && VR.whoAnswered(state, t, m);
  if (who && who.logo) return who;
  const a = VR.answers(state, t.model || (m && m.model));
  return a.logo ? { name: a.text, logo: a.logo } : null;
};
// Those of several messages, each once, in order.
VR.whoAll = (state, t, msgs) => msgs.map(m => VR.whoAnswered(state, t, m)).filter(Boolean).filter((w, i, all) => all.findIndex(o => o.name === w.name) === i);

// ---- the GPU's clock and the day's cost
// The GPU is about to turn itself off: its last 3 minutes, or the last quarter of a short timeout.
VR.soonOff = g => !!g && g.state === "ready" && g.idle_left != null && g.left > 0 && g.left <= Math.min(180, g.full / 4);
// The daily limit, by UTC day as the costs are: {limit, spent, over, blocks}. blocks: nothing that costs goes on
// until the person says so.
VR.today = now => new Date(now || Date.now()).toISOString().slice(0, 10);
VR.limitOf = (state, now) => {
  const p = state.prefs, limit = p.limit || 0, spent = (state.gpu || {}).today_usd || 0, over = limit > 0 && spent >= limit;
  return { limit, spent, over, blocks: over && !!p.limit_stop && state.passed !== VR.today(now) };
};
VR.costs = m => !!m && (m.providerID === "vramless" || m.providerID === BEDROCK); // on the AWS bill that the limit is about

// ---- the setup screen
// Where a model finds a GPU in a region: its best scored type, then the cheapest.
const better = (a, b) => b.score - a.score || (a.price || 1e9) - (b.price || 1e9);
VR.place = (scores, m, region) => {
  if (!scores || !m) return null;
  return m.types.filter(t => scores.types[t] && scores.types[t][region]).map(type => ({ type, ...scores.types[type][region] })).sort(better)[0] || null;
};
// What stops AWS from starting the model in the region: the quota is under what
// its smallest GPU counts for. null when it's enough, or isn't known.
VR.quotaShort = (scores, m, region) => {
  const q = scores && scores.quotas[region], needs = m && scores ? m.types.map(t => (scores.vcpus || {})[t]).filter(Boolean) : [], need = Math.min(...needs);
  return q && q.vcpus != null && needs.length && q.vcpus < need ? { have: q.vcpus, need, asked: q.asked, url: q.url } : null;
};
// The tier's model for a region: the current one when its quota allows it, else
// one it allows, the same family first. Without any, one that is short.
VR.fitModel = (models, scores, now, tier, region) => {
  const all = models.filter(m => m.tier === tier), fits = all.filter(m => !VR.quotaShort(scores, m, region)), mine = all.find(m => m.id === now.id);
  if (mine) return fits.find(m => m === mine) || fits.find(m => m.family === mine.family) || fits[0] || mine;
  return fits[0] || all[0];
};
// What the setup starts from, or moves to when its choice is over the quota: the
// same tier in the same region if it can, then the same tier, the same region, and
// anything that is allowed. best: the region is open too. taken: what someone else has. null when nothing is.
VR.suggest = (setup, scores, choice, best, taken = () => false) => {
  const now = setup.models.find(m => m.id === choice.model), open = r => (!choice.canada || r.id === "ca-central-1") && (!setup.deployed || r.id === setup.region);
  const all = setup.regions.filter(open).flatMap(r => setup.tiers.map(t => ({ region: r.id, tier: t.id, m: VR.fitModel(setup.models, scores, now, t.id, r.id) })))
    .filter(x => x.m && !taken(x.tier, x.region) && !VR.quotaShort(scores, x.m, x.region)).map(x => ({ region: x.region, tier: x.tier, model: x.m.id, score: 0, ...VR.place(scores, x.m, x.region) }));
  const tier = x => x.tier === now.tier, region = x => x.region === choice.region;
  for (const want of [x => !best && tier(x) && region(x), tier, region, () => true]) {
    const some = all.filter(want), one = VR.bestPlace(some) || some[0];
    if (one) return { region: one.region, model: one.model };
  }
  return null;
};
// The quota that every one of these GPUs fits in.
VR.quotaWanted = (setup, scores) => Math.max(0, ...setup.models.map(m => Math.min(...m.types.map(t => ((scores && scores.vcpus) || {})[t] || Infinity))).filter(Number.isFinite));
VR.bestPlace = list => list.filter(x => x && x.score).sort(better)[0] || null;
// "Budget in Oregon", as the setup says it.
VR.placeName = s => {
  const m = s && s.gpu && s.models.find(x => x.id === s.model), t = m && s.tiers.find(x => x.id === m.tier), r = s && s.regions.find(x => x.id === s.region);
  return t && r ? `${t.name} in ${r.city}` : "";
};
// ---- the team in the account (app.Team)
// Why a team can't be chosen, in a few words; empty when it can.
VR.teamWhy = (t, canada) => t.problem ? "Update Vramless" : canada && t.region !== "ca-central-1" ? "Not in Canada" : !t.fits.length && !t.current ? "Full now" : "";
VR.teamNow = S => (S.teams || []).find(t => t.current) || null;
VR.teamToJoin = (S, canada) => (S.teams || []).find(t => !t.current && !VR.teamWhy(t, canada)) || null;
VR.teamKey = t => t.region + "/" + t.stack;
// Who shares its GPU now. Someone with the name of the person's own computer is
// often the person: another folder or an earlier setup of theirs.
VR.whoIsOn = t => {
  const names = t.connected.map(x => !t.member && x === t.username ? x + " (your user name)" : x), n = names.length, more = n - 2;
  return n === 0 ? "Nobody else is connected now" : n === 1 ? names[0] + " is connected" : n === 2 ? names.join(" and ") + " are connected" : `${names.slice(0, 2).join(", ")} and ${more} ${more === 1 ? "other" : "others"} are connected`;
};
// What the frontier model does beside the GPU: helpOf reads it, helpChoice writes it.
VR.HELP = [
  { id: "fallback", name: "Fallback", sub: "Answers while your GPU starts or is busy" },
  { id: "both", name: "Fallback and hybrid", sub: "Answers while your GPU starts, and plans" },
  { id: "hybrid", name: "Hybrid only", sub: "Plans. Your GPU does everything else" },
  { id: "none", name: "Neither", sub: "Every request waits for your GPU" }
];
VR.helpChoice = (v, model) => ({ fallback: ["both", "fallback"].includes(v) ? model : "off", hybrid: ["both", "hybrid"].includes(v) ? model : "off" });
VR.helpOf = s => { const f = s.fallback !== "off", h = s.hybrid !== "off"; return f && h ? "both" : f ? "fallback" : h ? "hybrid" : "none"; };

const EDIT = ["edit", "write", "patch", "multiedit"];
const SEARCH = ["grep", "glob", "search", "code_search"];
const SHELL = ["shell", "bash"];
const textOf = t => ((t.state && t.state.content) || []).map(c => c.text || "").join("\n");
const created = t => t.name === "write" && /^Created file/.test(textOf(t));
const many = (n, one, more) => n + " " + (n === 1 ? one : more || one + "s");
// One line for a tool: what was done, and the file, command or pattern in its own font.
// While it runs, edit says "Editing" and shell "Running".
VR.toolTitle = (dir, t) => {
  const input = (t.state && t.state.input) || {}, status = t.state && t.state.status;
  const running = status === "streaming" || status === "running";
  const failed = status === "error"; // refused, stopped or impossible: it didn't happen
  const path = VR.relPath(input.path || input.filePath, dir);
  if (t.name === "read") return { verb: failed ? "Couldn't read" : "Read", what: path };
  if (EDIT.includes(t.name)) {
    const files = t.state && t.state.metadata && t.state.metadata.files;
    return { verb: running ? "Editing" : failed ? "Didn't edit" : created(t) || (files && files.length && files.every(f => f.status === "added")) ? "Added" : "Edited", what: path };
  }
  if (t.name === "delete") return { verb: running ? "Deleting" : failed ? "Didn't delete" : "Deleted", what: path };
  if (SEARCH.includes(t.name)) return { verb: "Searched for", what: input.pattern || input.query || input.glob || "" };
  if (SHELL.includes(t.name)) return { verb: running ? "Running" : failed ? "Didn't run" : "Ran", what: input.command || "" };
  if (t.name === "webfetch") return { verb: failed ? "Couldn't open" : "Opened", what: input.url || "" };
  if (t.name === "websearch") return { verb: "Searched the web for", what: input.query || "" };
  if (t.name === "subagent") return { verb: running ? "A subagent works on" : failed ? "A subagent couldn't do" : "A subagent did", what: input.description || input.agent || "" };
  if (t.name === "skill") return { verb: running ? "Reading the skill" : failed ? "Couldn't read the skill" : "Used the skill", what: (t.state.metadata || {}).name || input.id || "" };
  if (t.name === "question") { const all = input.questions || []; return { verb: running ? "Asking" : failed ? "Asked, without an answer" : "Asked", what: all.length ? all[0].question + (all.length > 1 ? ` and ${all.length - 1} more` : "") : "" }; }
  return { verb: "Used", what: t.name };
};
// The +a −d of an edit, from the files its metadata lists, or a new file's own lines.
VR.toolDelta = t => {
  const files = t.state && t.state.metadata && t.state.metadata.files;
  if (files && files.length) return { a: files.reduce((n, f) => n + (f.additions || 0), 0), d: files.reduce((n, f) => n + (f.deletions || 0), 0) };
  if (created(t)) return { a: contentLines(t).length, d: 0 };
  return null;
};
const contentLines = t => { const l = String((t.state.input && t.state.input.content) || "").split("\n"); if (l[l.length - 1] === "") l.pop(); return l; };
// What was worked out of a call stays until the call changes: a conversation with hundreds of them is drawn
// with every word of the agent. What comes in replaces a field of the call's state, and never changes one inside.
const once = fn => {
  const known = new WeakMap();
  return (dir, t) => {
    const s = t.state;
    if (!s) return fn(dir, t);
    const on = [dir, t.name, s.status, s.input, s.content, s.metadata, s.error], was = known.get(s);
    if (was && was.on.every((x, i) => x === on[i])) return was.is;
    const is = fn(dir, t);
    known.set(s, { on, is });
    return is;
  };
};
// What a tool gave, for the view that opens: {detail, lines} numbered lines of a file or a
// change, {detail, out} plain output, {files} one change for each file.
const resultOf = (dir, t) => {
  const st = t.state || {}, text = VR.plain(textOf(t));
  if (st.status === "error") return { error: (st.error && st.error.message) || text };
  const files = st.metadata && st.metadata.files;
  if (files && files.length) return { files };
  if (t.name === "question" && st.metadata && st.metadata.answers) {
    const given = st.metadata.answers.map(a => [].concat(a || []).join(", ") || "No answer"), all = (st.input && st.input.questions) || [];
    return { out: given.flatMap((a, i) => [...(i ? [""] : []), ...(all[i] ? [all[i].question] : []), "  " + a]), detail: given.length === 1 ? given[0] : "" };
  }
  // A subagent in the background answers with notes for the model: what it was asked says more.
  if (t.name === "subagent" && st.metadata && st.metadata.status === "running") return { out: String((st.input && st.input.prompt) || "").split("\n") };
  if (EDIT.includes(t.name) && st.input && st.input.content != null) return { lines: contentLines(t).map((text, i) => ({ k: created(t) ? "+" : " ", text, old: null, now: i + 1 })) };
  if (t.name === "read") {
    const lines = text.split("\n").map(l => l.match(/^(\d+): ?(.*)$/)).filter(Boolean).map(m => ({ k: " ", text: m[2], old: +m[1], now: +m[1] }));
    if (lines.length) return { lines, detail: many(lines.length, "line") };
    return { out: text.split("\n").slice(1) };
  }
  if (t.name === "grep") {
    const out = []; let file = "", n = 0; const seen = new Set();
    for (const l of text.split("\n")) {
      const hit = l.match(/^ {2}Line (\d+): (.*)$/);
      if (hit) { out.push(`${file}:${hit[1]}  ${hit[2].trim()}`); seen.add(file); n++; }
      else if (/:$/.test(l) && !/^ /.test(l)) file = VR.relPath(l.slice(0, -1), dir);
    }
    if (n) return { out, detail: `${many((st.metadata && st.metadata.matches) || n, "result")} in ${many(seen.size, "file")}` };
    return { out: text ? text.split("\n") : [], detail: st.status === "completed" ? "no results" : "" };
  }
  if (t.name === "glob") {
    const out = text.split("\n").filter(Boolean).map(p => VR.relPath(p, dir)), n = st.metadata && st.metadata.count;
    return { out, detail: st.status !== "completed" ? "" : n === 0 ? "no files" : n > 0 ? many(n, "file") : "" };
  }
  if (SHELL.includes(t.name)) {
    const exit = st.metadata && st.metadata.exit;
    // What a test runner counted, when it says so ("14 passed", "2 failed").
    const count = word => { const all = text.match(new RegExp(`\\b[1-9]\\d* ${word}\\b`, "g")); return all && all[all.length - 1]; };
    return { out: ["$ " + ((st.input && st.input.command) || ""), ...text.replace(/\n+$/, "").split("\n")], detail: exit ? count("failed") || "exit code " + exit : st.status === "completed" ? count("passed") || "" : "" };
  }
  return { out: text ? text.split("\n") : [] };
};
VR.toolResult = once(resultOf);
// What its line says, without the rest; n is another number once the call has changed.
let briefs = 0;
VR.toolBrief = once((dir, t) => { const { error, detail } = resultOf(dir, t); return { error, detail, n: ++briefs }; });

// A unified diff into numbered lines. Both header styles exist: "diff --git" (git) and
// "Index:" (the patch opencode puts in a tool's metadata).
VR.parsePatch = patch => {
  const out = [];
  let oldNo = 0, newNo = 0, oldLeft = 0, newLeft = 0; // a hunk says how many lines it has: "--- x" inside it is a deleted line, not a header
  for (const raw of String(patch || "").split("\n")) {
    const hunk = raw.match(/^@@ -(\d+)(?:,(\d+))? \+(\d+)(?:,(\d+))? @@/);
    if (hunk) { oldNo = +hunk[1]; newNo = +hunk[3]; oldLeft = +(hunk[2] || 1); newLeft = +(hunk[4] || 1); continue; }
    if ((oldLeft <= 0 && newLeft <= 0) || raw[0] === "\\") continue; // headers and markers
    const k = raw[0], text = raw.slice(1).replace(/\r$/, "");
    if (k === "+") { out.push({ k: "+", text, old: null, now: newNo++ }); newLeft--; }
    else if (k === "-") { out.push({ k: "-", text, old: oldNo++, now: null }); oldLeft--; }
    else { out.push({ k: " ", text, old: oldNo++, now: newNo++ }); oldLeft--; newLeft--; }
  }
  return out;
};

// How long ago, for the sidebar.
VR.ago = ts => {
  if (!ts) return "";
  const s = Math.max(0, Math.round((Date.now() - ts) / 1000));
  if (s < 60) return "now";
  const m = Math.floor(s / 60);
  if (m < 60) return m + "m";
  const h = Math.floor(m / 60);
  return h < 24 ? h + "h" : Math.floor(h / 24) + "d";
};

// The one state object the app draws from.
VR.state = VR.newState();
