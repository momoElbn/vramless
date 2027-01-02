// Starting the app and everything that talks to the server: the loads, the event
// stream, and the actions the views call.
(() => {
  const S = VR.state, h = VR.h, api = VR.api, dirOf = VR.dirOf;
  const q = folder => api.dirQuery(folder);
  // The folder on screen: answers for another one come too late and are dropped.
  const here = () => S.view === "task" ? dirOf(S.tasks[S.open]) : S.project;

  // An action failed: say so once. Only when the server or opencode itself is gone (502) does the whole app say so.
  const fail = e => {
    if (e.away) return; // the page says "Connecting"
    if (e instanceof TypeError || e.status === 502) lost();
    VR.toast(e.message);
    VR.set({});
  };

  VR.views.down = () => {
    const p = VR.program("opencode"), wait = !p || p.state === "starting" || p.state === "installing", ok = p && p.state === "ready";
    return { title: "Vramless", body: h("div", { class: "body" }, h("div", { class: "start" },
      h("h1", {}, wait ? "Starting opencode" : ok ? "opencode doesn't answer" : p.state === "missing" ? "Tasks need opencode" : "opencode didn't start"),
      h("div", { style: "display:flex;justify-content:center" }, wait ? h("span", { class: "spin" }) : h("button", { class: "btn", onclick: () => ok ? VR.retry() : VR.openDialog("opencode") }, ok ? "Retry" : p.state === "missing" ? "Install" : "Fix it")))) };
  };

  // ---- the loads of the app's own server
  const loadInfo = async () => { try { S.info = await api.info(); } catch { /* not fatal */ } };
  const takePrefs = p => {
    S.prefs = p;
    S.projects = p.projects || [];
    if (!S.projects.includes(S.project)) S.project = S.projects[0] || null;
  };
  const savePrefs = async patch => takePrefs(await api.savePrefs({ ...S.prefs, ...patch })); // the server's answer holds the cleaned paths
  VR.savePrefs = savePrefs;
  let known; // the projects have been read once: tasks are looked for in them
  const loadPrefs = VR.loadPrefs = async () => { try { takePrefs(await api.prefs()); } catch (e) { fail(e); } };
  VR.loadSetup = async () => { try { S.setup = await api.setup(); S.setupError = null; } catch (e) { S.setupError = e.message; } VR.set({}); };
  VR.loadScores = async (fresh, ahead) => {
    VR.set({ scoresError: null, ...(fresh ? { scores: null } : {}) });
    try { S.scores = await api.scores(fresh); VR.suggestRegion(); } catch (e) { if (ahead) return; if (VR.connects(e, () => VR.loadScores())) return; S.scoresError = e.message; }
    VR.set({});
  };
  // The teams in the account. It is asked ahead of the setup, which then needn't wait; only the last question counts.
  let teamAsk = 0;
  VR.loadTeams = async () => {
    const mine = ++teamAsk;
    try { const teams = await api.teams(); if (mine !== teamAsk) return; S.teams = teams; S.teamsError = null; VR.suggestTeam(); } catch (e) { if (mine !== teamAsk) return; S.teamsError = e.message; }
    VR.set({});
  };
  // What the GPU step needs from AWS, while the person is still at the steps before it.
  VR.lookAhead = () => { if (S.account && S.account.account) { VR.loadTeams(); VR.loadScores(false, true); } };
  const loadUsage = async () => { try { S.usage = await api.usage(30); S.usageError = null; } catch (e) { S.usageError = e.message; } VR.set({}); };
  const loadAccount = VR.loadAccount = async () => { try { S.account = await api.account(); } catch (e) { S.account = { account: "", profile: S.prefs.profile || "default", profiles: [S.prefs.profile || "default"], problem: e.message }; } VR.set({}); };
  const loadGitHub = VR.loadGitHub = async fresh => { try { const g = await api.github(fresh); S.github = { ...g, prs: VR.withEdits(S, g.prs) }; } catch (e) { S.github = S.github || { repos: [], prs: [], issues: [], problem: e.message }; } VR.set({}); };
  // The branches and changed lines of the projects and of the tasks' own copies.
  const loadGits = async only => {
    const copies = S.info && S.info.copies, mine = Object.values(S.tasks).filter(t => !t.archived).sort((a, b) => b.updated - a.updated).map(dirOf).filter(d => VR.within(d, copies));
    const dirs = only || [...new Set([...S.projects, ...mine])].slice(0, 100);
    if (!dirs.length) return;
    try { const g = await api.git(dirs); S.gits = only ? { ...S.gits, ...g } : g; } catch { /* no git: paths are shown */ }
    VR.set({});
  };

  // ---- the loads of opencode
  const takeSession = s => {
    const t = S.tasks[s.id] || (S.tasks[s.id] = { id: s.id, msgs: [], asks: [], syncedAt: 0, running: false });
    t.location = s.location;
    t.title = s.title || null;
    t.agent = s.agent || t.agent;
    t.model = s.model || t.model;
    t.permissions = s.permissions || [];
    t.metadata = s.metadata || t.metadata || {};
    t.cost = s.cost || 0;
    t.revert = s.revert || null;
    t.updated = (s.time && s.time.updated) || t.updated || 0;
    t.archived = (s.time && s.time.archived) || 0;
    return t;
  };
  // A project's tasks: those in its folder, and those in the copies the app made of it, which
  // opencode knows by the repository.
  const loadSessions = async folder => {
    if (!VR.ocReady()) return; // they come when it has started
    // The settled ones apart, or many of them would leave no room for the others.
    const list = query => Promise.all(["false", "true"].map(archived => api.oc("/session", query + "&parentID=null&limit=50&order=desc&archived=" + archived).then(r => r.data.forEach(takeSession))));
    try {
      const [, at] = await Promise.all([list(q(folder)), api.oc("/location", q(folder))]), id = at.project && at.project.id;
      await (id && id !== "global" && list("?project=" + encodeURIComponent(id)));
    } catch (e) { fail(e); }
  };
  const loadActive = async () => { // which sessions are working right now
    try {
      const active = (await api.oc("/session/active")).data || {};
      for (const t of Object.values(S.tasks)) t.running = t.id in active;
      S.working = Object.fromEntries(Object.keys(active).map(id => [id, true]));
    } catch { /* the events will tell us */ }
  };

  // A subagent's session has a parent: its questions belong to the task on top.
  const taskOf = async sessionID => {
    let id = sessionID;
    for (let i = 0; id && i < 8; i++) {
      const known = S.tasks[id] ? id : S.children[id];
      if (known) { if (known !== sessionID) S.children[sessionID] = known; return S.tasks[known]; }
      id = (await api.oc("/session/" + id)).data.parentID;
    }
    return null;
  };
  // "git switch -c fix/total" in a copy nothing was done in: the app agrees by itself. The rest is asked.
  const answered = new Set(); // requests that are over: a list read just before still has them
  const agreed = {}; // request -> the answer under way: it can come as an event and in a list
  const branches = (t, req) => agreed[req.id] = agreed[req.id] || askBranch(t, req);
  const askBranch = async (t, req) => {
    const command = VR.accessOf(t.permissions) !== "ask" && VR.within(dirOf(t), S.info && S.info.copies) && VR.branchAsk(t, req);
    if (!command) return false;
    try {
      if (!(await api.mayBranch(dirOf(t), command)).ok) return false;
      await api.ocPost(`/session/${req.sessionID}/permission/${req.id}/reply`, { decision: "once" });
      return true;
    } catch { return false; }
  };
  const loadAsks = async folder => {
    try {
      const [approvals, forms] = await Promise.all([api.oc("/permission/request", q(folder)), api.oc("/form", q(folder)).catch(() => ({}))]);
      const list = [...(approvals.data || []), ...(forms.data || []).map(VR.askOfForm)];
      const owners = await Promise.all(list.map(async r => { const t = await taskOf(r.sessionID).catch(() => null); return t && await branches(t, r) ? null : t; }));
      for (const t of Object.values(S.tasks)) if (VR.sameFolder(dirOf(t), folder)) t.asks = list.filter((r, i) => owners[i] === t && !answered.has(r.id));
    } catch { /* leave what the events said */ }
  };
  const loadAll = async () => {
    await known;
    const ready = VR.ocReady();
    await Promise.all(S.projects.map(loadSessions));
    await loadActive();
    if (ready) S.read = true;
    VR.set({});
    const working = Object.values(S.tasks).filter(t => t.running).map(dirOf);
    await Promise.all([loadGits(), ...[...new Set([...S.projects, ...working])].map(loadAsks)]);
    VR.set({});
    // The lines a task changed in a shared folder come from its messages: read those of the latest.
    // Those of a working task say which command runs.
    const unread = Object.values(S.tasks).filter(t => !t.syncedAt && !t.archived).sort((a, b) => b.updated - a.updated);
    for (const t of [...unread.filter(t => t.running), ...unread.filter(t => !t.running && S.projects.some(f => VR.sameFolder(dirOf(t), f))).slice(0, 8)]) try { await loadMessages(t); } catch { /* the row shows no lines */ }
    VR.set({});
  };

  const mapMsg = m => {
    if (m.type === "user") return VR.userMsg(m.id, m);
    if (m.type === "shell") return VR.ranMsg(m.id, m);
    if (m.type === "compaction") return { kind: "compaction", id: m.id, status: m.status, summary: m.summary || "", error: m.error || null, content: [] };
    if (m.type !== "assistant") return null; // idle and anything unknown: ignored
    const count = { reasoning: 0, text: 0 };
    const content = (m.content || []).map(p => {
      if (p.type in count) return { type: p.type, ord: count[p.type]++, text: p.text || "", open: false };
      if (p.type === "tool") return { type: "tool", id: p.id, name: p.name,
        state: { status: p.state.status, input: p.state.input, content: p.state.content || [], metadata: p.state.metadata || null, error: p.state.error } };
      return null;
    }).filter(Boolean);
    return { kind: "assistant", id: m.id, content, error: m.error || null, agent: m.agent, model: m.model || null, tokens: m.tokens || null, time: m.time || {} };
  };
  const loadMessages = async t => {
    // First what waits: a message that is read meanwhile is then in both, and not in neither.
    const inbox = VR.byAgy(t) ? [] : await api.oc(`/session/${t.id}/inbox`).then(r => r.data || [], () => []);
    const list = (await api.oc(`/session/${t.id}/message`, "?limit=200&order=desc")).data; // newest first
    Object.assign(t, VR.waitingOf(inbox, list.map(mapMsg).filter(Boolean).reverse()));
    t.syncedAt = Date.now(); // events older than this are already in the fetch
    hear();
    askModels(t);
  };
  // What the person's own commands say while they run, in the task on screen: a sign-in's code is no use at the end.
  const hearOne = async (t, m) => {
    const was = S.shellOut[m.shell] || { text: "", at: 0 };
    try {
      const o = (await api.oc(`/shell/${m.shell}/output`, q(dirOf(t)) + "&cursor=" + was.at)).data;
      if (!o.output || (S.shellOut[m.shell] || was) !== was) return; // nothing new, or read already
      S.shellOut[m.shell] = { text: (was.text + o.output).slice(-200000), at: o.cursor };
      VR.set({});
    } catch (e) { if (e.status === 404 && m.status === "running") { m.status = "killed"; VR.set({}); } } // opencode ended, and it too
  };
  let hearing = false;
  const hear = async () => {
    if (hearing) return;
    hearing = true;
    try {
      for (;;) {
        const t = S.view === "task" && S.tasks[S.open], all = t ? t.msgs.filter(m => m.shell && m.status === "running") : [];
        if (!all.length) return;
        for (const m of all) await hearOne(t, m);
        await new Promise(r => setTimeout(r, 500));
      }
    } finally { hearing = false; }
  };
  // What its subagents run on, for those whose beginning this page didn't see.
  const askModels = async t => {
    const unknown = VR.agentsOf(S, t).filter(a => a.child && S.runsOn[a.child] === undefined);
    if (!unknown.length) return;
    for (const a of unknown) S.runsOn[a.child] = null; // asked once
    try { for (const s of (await api.oc("/session", q(dirOf(t)) + `&parentID=${t.id}&limit=100&order=desc`)).data || []) S.runsOn[s.id] = s.model || null; VR.set({}); } catch { for (const a of unknown) delete S.runsOn[a.child]; }
  };

  // opencode answers about a new folder before it has read its settings: at first nothing, then only the
  // models it hosts itself, with one of them as the default. The list counts once the person's own are in it.
  const listed = new Set(), asking = {}; // folders whose list is whole, and the ones being asked about
  const loadModels = folder => VR.ocReady() ? asking[folder] = asking[folder] || readModels(folder).finally(() => { delete asking[folder]; }) : Promise.resolve();
  const readModels = async folder => {
    const off = S.prefs.no_gpu, setup = off ? null : S.setup, own = VR.expectsOwn(setup), until = Date.now() + (own ? 10000 : 5000);
    // The person's own GPU first, opencode's hosted models last.
    const rank = m => m.providerID === "vramless" ? 0 : m.providerID === "opencode" ? 2 : 1;
    try {
      for (;;) {
        const [all, def] = await Promise.all([api.oc("/model", q(folder)), api.oc("/model/default", q(folder))]), list = off ? VR.withoutGpu(all.data || []) : all.data || [];
        const whole = VR.modelsWhole(setup, list), done = whole || listed.has(folder) || Date.now() >= until;
        if (whole || (!own && done)) listed.add(folder); // else it is asked again the next time
        if (off !== S.prefs.no_gpu) return readModels(folder); // it changed meanwhile
        if (folder === here() && (done || (!own && list.length))) VR.set({
          models: VR.privateOnly(S, list.filter(m => m.enabled !== false)).sort((a, b) => rank(a) - rank(b)),
          defaultModel: def.data ? { providerID: def.data.providerID, id: def.data.id } : null
        });
        if (done) return;
        await new Promise(r => setTimeout(r, 150));
      }
    } catch { /* what is known stays */ }
  };
  // A copy's changes are those since the task started; a shared folder's are its branch's, or the uncommitted ones.
  const loadChanges = async folder => {
    let changes = [];
    try { changes = await api.changes(folder) || []; } catch { /* not a repository */ }
    if (folder === here()) VR.set({ changes });
  };
  let changesTimer; // several tools can finish at once
  const changesSoon = folder => { clearTimeout(changesTimer); changesTimer = setTimeout(() => { loadGits([folder]); if (folder === here()) loadChanges(folder); }, 400); };

  // Who really answered: only the gateway knows.
  const loadAnswered = async t => { if (t.msgs.some(m => m.model && m.model.providerID === "vramless")) try { t.answered = await api.answered(t.id); } catch { /* the names it needs aren't shown */ } };
  const refreshTask = async t => {
    if (!t) return;
    const folder = dirOf(t);
    try { await loadMessages(t); } catch (e) { return fail(e); }
    VR.set({});
    await Promise.all([loadModels(folder), loadChanges(folder), loadAsks(folder), loadGits([folder]), loadAnswered(t)]);
    await replan(t).catch(() => {}); // tried again before a message is sent
    VR.set({});
  };

  // ---- what to write next (D100): the task's model is asked once per answer, and not any longer once the person sends something.
  let hinting = null;
  const hint = async t => {
    const id = VR.hintFor(S, t, Date.now());
    if (!id || (S.hints[t.id] || {}).for === id) return;
    S.hints[t.id] = { for: id, text: "" };
    dropHint();
    const mine = hinting = new AbortController(), late = setTimeout(() => mine.abort(), 45e3);
    try { S.hints[t.id] = { for: id, text: VR.cleanHint((await api.ocPost(`/session/${t.id}/generate`, { prompt: VR.HINT }, mine.signal)).data.text) }; } catch { /* then there is none */ }
    clearTimeout(late);
    if (hinting === mine) hinting = null;
    VR.set({});
  };
  const dropHint = () => { if (hinting) hinting.abort(); hinting = null; };

  // ---- what is said when the person is in another program, and the daily limit
  VR.tell = (title, body) => { if (!S.prefs.quiet && !document.hasFocus()) api.notify(title, body).catch(() => {}); }; // where there are none, there are none
  const finished = (t, e) => {
    if (e.type === "session.execution.interrupted" || t.archived) return; // the person did it
    const d = VR.deltaOf(S, t), where = VR.projectOf(S, t);
    VR.tell(VR.titleOf(t), e.type === "session.execution.failed" ? "It stopped with an error" : VR.planned(t) ? "The plan is ready" : `Finished${where ? " in " + VR.base(where) : ""}` + (d.a + d.d > 0 ? `, +${d.a} −${d.d} lines` : ""));
  };
  const wants = (t, req) => VR.tell(VR.titleOf(t), req.action === "form" ? "Asks: " + req.resources[0] : "Needs your approval" + ((req.resources || []).length ? ": " + req.resources[0] : ""));
  let warned = null; // the day the limit was said
  VR.watchLimit = () => {
    const l = VR.limitOf(S), day = VR.today();
    if (!l.over) return;
    if (warned !== day) {
      warned = day;
      const text = `Today cost ${VR.usd(l.spent)}, and your limit is ${VR.usd(l.limit)}.`;
      if (document.hasFocus() && !l.blocks) VR.toast(text);
      VR.tell("You reached today's limit", text + (l.blocks ? " Your GPU is turning off." : ""));
      if (l.blocks) VR.openDialog("limit");
    }
    if (!l.blocks) return;
    if (["ready", "starting"].includes((S.gpu || {}).state)) VR.gpuAction("stop");
    for (const t of Object.values(S.tasks)) if (t.running && VR.costs(t.model)) VR.stopTask(t);
  };
  VR.goOnToday = () => { S.passed = VR.today(); };
  // Over the limit a message for a model that costs doesn't go out.
  const within = model => {
    const off = VR.notStarted(S, model);
    if (off) throw new Error(off.text);
    if (VR.costs(model) && VR.limitOf(S).blocks) { VR.openDialog("limit"); throw new Error("You reached today's limit."); }
  };

  // ---- the screens
  VR.openTask = (id, panel) => {
    if (dirOf(S.tasks[id]) !== here()) S.changes = [];
    VR.go("task", { open: id, project: VR.projectOf(S, S.tasks[id]) || S.project, panel: panel || null, sub: null, confirm: null });
    return refreshTask(S.tasks[id]).then(() => { if (S.view === "task" && S.open === id) hint(S.tasks[id]); });
  };
  // origin's default branch is fetched while the person writes, so that sending needn't wait for it.
  const freshen = folder => { if (!S.prefs.inplace) api.fetch(folder).catch(() => {}); };
  VR.openNew = folder => {
    const project = folder || S.project || S.projects[0] || null;
    VR.go("new", { project, guide: null, panel: null, newError: null, changes: [] });
    if (project) { loadModels(project); freshen(project); }
  };
  VR.openGitHub = tab => { VR.go("github", { tab, confirm: null }); loadGitHub(); };
  VR.openUsage = () => { VR.go("usage"); loadUsage(); if (VR.hasClaudePlan(S)) VR.loadPlans(); };
  VR.openSettings = () => { VR.go("settings"); VR.lookAtHosts(); VR.loadHost(); VR.loadAccounts(); if (!S.teams || (S.setup && S.setup.team)) VR.loadTeams(); loadCopies(); if (!S.setup) VR.loadSetup(); if (!S.account || S.account.problem) loadAccount(); if (S.project && !S.models.length) loadModels(S.project); };
  // ---- a new version
  const lookForUpdate = async () => { try { const u = await api.update(); VR.set({ update: u && u.version ? u : null }); } catch { /* offline, or not a release */ } };
  // What a restart would lose or cut off.
  const busyNow = () => !!S.edit || Object.values(S.tasks).some(t => t.running) || Object.values(S.drafts).some(d => (d || "").trim()) || Object.values(S.pics).some(p => (p || []).length);
  VR.update = async does => {
    if (does === "open") return VR.openPage(S.update.url);
    if (does === "restart") { try { await api.restart(); VR.toast("Restarting…"); } catch (e) { fail(e); } return; }
    if (does !== "install") return;
    try { await api.installUpdate(); } catch (e) { return fail(e); }
    for (;;) {
      await lookForUpdate();
      const u = S.update || {};
      if (u.state === "installed") { if (!busyNow()) VR.update("restart"); return; }
      if (u.state === "failed") { VR.toast(`The update didn't install: ${u.problem}`); return; }
      await new Promise(r => setTimeout(r, 500));
    }
  };
  VR.openPage = url => api.openPage(url).catch(e => VR.toast(e.message));

  // ---- tasks
  const knownModel = m => m && S.models.find(x => x.providerID === m.providerID && x.id === m.id);
  VR.newModel = () => VR.newModelFor(S, S.newAgent);
  const withEffort = (m, effort) => VR.withEffort(S.models, m, effort);
  // A message for the person's own GPU starts it when it's off.
  const wake = model => {
    if (!VR.answers(S, model).own || !S.gpu || S.gpu.state !== "off") return;
    VR.toast("Starting your GPU");
    VR.gpuAction("start");
  };
  let spare = null; // a copy made for a message that then failed, for the next try
  // Waits while opencode starts or is installed: the message goes out by itself. False when it isn't coming.
  const ocThere = async say => {
    while (!VR.ocReady()) {
      const p = VR.program("opencode");
      if (p && !["starting", "installing"].includes(p.state)) return false;
      say(p && p.state === "installing" ? "Installing opencode" : "Starting opencode");
      await new Promise(r => setTimeout(r, 100));
    }
    return true;
  };
  // A message with /delegate needs a model for the helpers, and an opencode that has it: it starts again with a new one
  // as soon as no task works.
  const helperThere = async folder => {
    const want = S.prefs.helper;
    for (let i = 0; i < 40; i++) {
      try { const a = ((await api.oc("/agent", q(folder))).data || []).find(a => a.id === "helper"); if (a && a.model && a.model.providerID === want.providerID && a.model.id === want.id) return true; } catch { /* it is starting */ }
      await new Promise(r => setTimeout(r, 400));
    }
    return false;
  };
  const leads = async (skills, model, folder, box, say = () => {}) => {
    if (!VR.delegates(S, skills)) return;
    if (VR.agyModel(model)) throw new Error("Antigravity can't lead helpers. Start a new task with another model for /delegate.");
    if (!S.prefs.helper) { VR.openDialog("helper", { box }); throw new Error("Choose a model for your helpers first."); }
    say("Getting your helpers ready");
    if (!await helperThere(folder)) throw new Error("Your helpers aren't ready: opencode takes their model once no other task works. Try again then.");
  };
  VR.starting = 0; // the messages on their way: the page isn't left before they are out
  const outFirst = send => async (...a) => { VR.starting++; try { return await send(...a); } finally { VR.starting--; } };
  // The task is on the screen at once, and says what it waits for.
  VR.sendNewTask = outFirst(async (text, folder, issue, more = {}) => {
    const { command } = more; // "! " and a command, instead of a message
    const mine = { id: "sending", folder, step: "Working", msgs: [command ? VR.ranMsg("sending", { command, status: "running" }) : { kind: "user", id: "sending", text, pics: more.pics }], asks: [], running: true, location: { directory: folder } };
    const say = step => { if (mine.step !== step) { mine.step = step; VR.set({}); } };
    VR.set({ sending: mine, newError: null });
    let copy = null;
    try {
      if (!await ocThere(say)) { VR.openDialog("opencode"); throw new Error("Tasks need opencode."); }
      // Sent as soon as the page was there: what it depends on may still be on its way.
      const has = () => { const g = S.gits[folder] || {}; return !!(g.branch || g.detached); }, repository = async () => has() || (await loadGits([folder]), has());
      const picked = S.prefs.model && knownModel(S.prefs.model), ready = S.models.length > 0 && (listed.has(folder) || (picked && picked.providerID === "opencode"));
      if (!ready) say("Looking for your models");
      const [isRepo] = await Promise.all([repository(), ready ? null : loadModels(folder)]);
      const chosen = VR.newModel();
      // Never without one: opencode would pick a model it hosts, and the code would leave this computer.
      if (!chosen) throw new Error(!S.prefs.no_gpu && VR.expectsOwn(S.setup) ? "Your models aren't there yet. Try again in a moment, or choose another model." : "Choose a model first, or set up your GPU.");
      within(chosen);
      await leads(more.skills, chosen, folder, "new", say);
      const agent = S.newAgent, model = withEffort(chosen, S.prefs.effort), own = {};
      let directory = folder;
      if (!S.prefs.inplace && isRepo) {
        say(`Getting the latest ${(S.gits[folder] || {}).default || "code"}`);
        try {
          copy = spare && spare.folder === folder ? spare : { folder, ...await api.copy(folder, issue ? `${issue.n} ${issue.title}` : command || text) };
          spare = null; directory = copy.directory;
          if (copy.stale) VR.toast(`Couldn't get the latest from GitHub. This task starts from the ${copy.from} of the last time.`);
        } catch (e) { VR.toast("Working in the project's folder: " + e.message); }
      }
      say("Working");
      if (issue) own.issue = issue.url;
      if (agent === "plan" && VR.hybridNow(S) !== "off") own.planner = VR.hybridNow(S);
      // An issue's text is someone else's: a task that starts from one asks before it runs a command.
      const access = issue && S.prefs.access === "full" ? "commands" : S.prefs.access;
      const body = { location: { directory }, agent, model, permissions: VR.rulesOf(access), metadata: { vramless: own } };
      if (issue) body.title = issue.title;
      const s = (await api.ocPost("/session", body)).data;
      try {
        if (copy) await api.ocPost(`/session/${s.id}/synthetic`, { text: VR.branchNote(copy.from), description: "Starts from " + copy.from, resume: false });
        // What the project tells agents, in files that this one wouldn't read: a task is better off without them than not begun.
        const rules = await api.rules(folder, directory, VR.agyModel(model)).catch(() => null);
        if (rules && rules.text) await api.ocPost(`/session/${s.id}/synthetic`, { text: rules.text, description: rules.names.length ? "Read " + rules.names.join(", ") : "", resume: false });
        await (command ? api.ocPost(`/session/${s.id}/shell`, { command }) : prompt(s.id, directory, text, more));
      } catch (e) { api.ocDelete("/session/" + s.id).catch(() => {}); throw e; } // no empty task is left behind
      const t = takeSession(s);
      if (!command) {
        t.running = true;
        if (!t.msgs.length) t.msgs = mine.msgs; // until opencode's own are read
        wake(model);
      }
      if (S.sending !== mine) return VR.set({}); // the person went on to something else
      for (const what of [S.drafts, S.pics, S.picked]) if (what.next) { what[s.id] = what.next; delete what.next; }
      await VR.openTask(s.id);
    } catch (e) {
      spare = copy || spare;
      if (S.sending === mine) VR.set({ sending: null, newError: e.message }); // the text goes back into the box, the error over it
      else VR.toast(e.message);
      throw e;
    }
  });
  VR.fromIssue = async i => {
    if (S.busy) return;
    VR.set({ busy: "issue", project: i.folder });
    try {
      if (!S.models.length) await loadModels(i.folder);
      await VR.sendNewTask(`Issue #${i.n}: ${i.title}\n\n${i.body || ""}`.trim(), i.folder, i);
    } catch (e) { VR.toast(e.message); }
    VR.set({ busy: null });
  };
  // A message with what goes with it: the files it mentions, and the pictures.
  // delivery: "queue" waits for the end of the agent's work.
  const prompt = async (id, dir, text, { pics = [], paths = [], skills = [], pulls = [], delivery } = {}) => {
    if (pulls.length) await api.ocPost(`/session/${id}/synthetic`, { text: VR.pullNote(pulls), description: pulls.map(p => p.text).join(", "), resume: false });
    const files = [...paths.map(m => ({ uri: VR.fileURL(dir, m.path), name: m.path, mention: { start: m.start, end: m.end, text: m.text } })), ...pics.map(p => ({ uri: p.uri, name: p.name }))];
    const body = { text };
    if (delivery) body.delivery = delivery;
    if (files.length) body.files = files;
    if (skills.length) body.skills = skills.map(s => ({ id: s.skill.id, mention: { start: s.start, end: s.end, text: s.text } }));
    try { return await api.ocPost(`/session/${id}/prompt`, body); }
    catch (e) {
      if (e.status !== 400) throw e;
      // A skill of the project that isn't committed isn't in the task's own copy: the agent gets its text.
      const gone = skills.find(s => e.message === "Skill not found: " + s.skill.id);
      if (gone) {
        const { id: name, path, content } = gone.skill;
        await api.ocPost(`/session/${id}/synthetic`, { text: `<skill_content name="${name}">\n${content}\n\nBase directory for this skill: ${path.replace(/[\\/][^\\/]*$/, "")}\n</skill_content>`, description: "The skill " + name, resume: false });
        return prompt(id, dir, text, { pics, paths, skills: skills.filter(s => s !== gone), delivery });
      }
      // A mentioned file that isn't in the copy either: its name goes alone.
      if (paths.length) return prompt(id, dir, text, { pics, skills, delivery });
      throw e;
    }
  };
  VR.sendPrompt = outFirst(async (t, text, more) => {
    dropHint();
    if (S.prefs.no_gpu && !VR.byAgy(t) && t.model && t.model.providerID === "vramless" && !VR.replan(S, t)) { const e = new Error("This task's model needs your GPU. Start a new task to go on with another."); fail(e); throw e; }
    try { within(VR.replan(S, t) || t.model || S.defaultModel); } catch (e) { if (!S.dialog) fail(e); throw e; }
    try { await leads(more && more.skills, VR.byAgy(t) ? { providerID: "antigravity" } : null, dirOf(t), t.id); } catch (e) { if (!S.dialog) fail(e); throw e; }
    t.error = null;
    if (t.revert) { t.msgs = VR.shownMsgs(t); t.revert = null; } // the message takes the place of what was undone
    if (VR.isSettled(S, t)) VR.settle(t, false); // it goes on
    try {
      await comeBack(t);
      await replan(t);
      const may = !VR.byAgy(t) && VR.mayAsk(t.permissions);
      if (may) { await api.ocPatch("/session/" + t.id, { permissions: may }); t.permissions = may; }
      const m = t.model;
      if (m && m.variant && knownModel(m) && !withEffort(m, m.variant).variant) await useModel(t, withEffort(m)); // chosen when the model had it
      await prompt(t.id, dirOf(t), text, { ...more, delivery: t.running && !VR.byAgy(t) && !(more && more.now) ? "queue" : undefined });
    } catch (e) { fail(e); refreshTask(t); throw e; }
    wake(t.model || S.defaultModel);
  });
  // A message that waits goes to the agent before its next step, or starts it when it stopped.
  VR.steer = async (t, m) => {
    t.waiting = VR.waiting(t).map(x => x.id === m.id ? { ...x, delivery: "steer" } : x);
    VR.set({});
    try { await api.ocPatch(`/session/${t.id}/inbox/${m.id}`, { delivery: "steer" }); } catch (e) { fail(e); refreshTask(t); }
  };
  // Takes one back before the agent reads it. Its text goes back into the box.
  VR.unsend = async (t, m) => {
    try { await api.ocDelete(`/session/${t.id}/inbox/${m.id}`); } catch (e) { return fail(e); }
    if (t.msgs.some(x => x.id === m.id)) return VR.toast("The agent has read it already.");
    t.waiting = VR.waiting(t).filter(x => x.id !== m.id);
    backInBox(t, m);
  };
  const backInBox = (t, m) => {
    if (!(S.drafts[t.id] || "").trim()) {
      S.drafts[t.id] = m.text; S.pics[t.id] = m.pics || [];
      S.picked[t.id] = Object.fromEntries((m.files || []).map(f => [f, true]));
    }
    VR.set({});
    document.querySelector(`[data-key="box-${CSS.escape(t.id)}"]`)?.focus();
  };
  // "! " and a command: it runs in the task's folder, and the agent hears what it said with the next message.
  VR.runCommand = async (t, command) => {
    dropHint();
    t.error = null;
    try {
      if (t.revert) throw new Error("Press Redo, or send a message, before you run a command.");
      if (VR.isSettled(S, t)) VR.settle(t, false); // it goes on
      await comeBack(t);
      await api.ocPost(`/session/${t.id}/shell`, { command });
    } catch (e) { fail(e); throw e; }
  };
  // opencode forgets what a stopped one said, so it is read first.
  VR.stopCommand = async (t, m) => { await hearOne(t, m); try { await api.ocDelete(`/shell/${m.shell}${q(dirOf(t))}`); } catch (e) { if (e.status !== 404) fail(e); } };
  // The plan is good: Build takes over.
  VR.startBuilding = async t => {
    await VR.setAgent(t, "build");
    if (t.agent === "build") await VR.sendPrompt(t, "The plan is good. Go ahead and build it.").catch(() => {});
  };
  // Takes back a message and all that came after it, the changed files too. The text goes back into the box.
  VR.undo = async (t, m) => {
    try { t.revert = (await api.ocPost(`/session/${t.id}/revert/stage`, { messageID: m.id, files: true })).data; } catch (e) { return fail(e); }
    backInBox(t, m);
    loadGits([dirOf(t)]); loadChanges(dirOf(t));
  };
  VR.redo = async t => {
    const m = t.msgs[VR.shownMsgs(t).length];
    try { await api.ocDelete(`/session/${t.id}/revert`); } catch (e) { return fail(e); }
    t.revert = null;
    if (m && S.drafts[t.id] === m.text) { S.drafts[t.id] = ""; S.pics[t.id] = []; } // the text Undo put there
    VR.set({});
    loadGits([dirOf(t)]); loadChanges(dirOf(t));
  };
  VR.compact = async t => { t.compacting = true; VR.set({}); try { await api.ocPost(`/session/${t.id}/compact`); } catch (e) { t.compacting = false; fail(e); } };
  VR.remarkOn = r => {
    VR.set({ remark: S.remark && S.remark.file === r.file && S.remark.line === r.line && S.remark.side === r.side ? null : r });
    requestAnimationFrame(() => requestAnimationFrame(() => document.querySelector("[data-key=remark]")?.focus()));
  };

  // ---- skills
  // opencode knows them a moment after it first sees a folder: until then its list is empty, or has only its own.
  // The app's is always there in the end, or one of the person's with its name.
  const loadSkills = async folder => {
    for (let i = 0; folder && i < 5; i++) {
      try { const list = (await api.oc("/skill", q(folder))).data || []; if (list.length) S.skills[folder] = VR.ownSkills(list); if (list.some(s => s.id === "delegate")) break; } catch { break; }
      await new Promise(r => setTimeout(r, 400));
    }
    return S.skills[folder] || [];
  };
  // A task's copy has the committed ones only, so its project's are there too.
  const skillPlaces = () => { const t = S.view === "task" && S.tasks[S.open]; return [...new Set([here(), t && VR.projectOf(S, t)].filter(Boolean))]; };
  VR.skillsOf = () => VR.ownSkills(skillPlaces().flatMap(f => S.skills[f] || []).filter((s, i, all) => all.findIndex(x => x.id === s.id) === i));
  VR.openSkills = async () => {
    const folder = S.project || S.projects[0] || null;
    VR.go("skills", { project: folder, skillOpen: null });
    if (folder && await ocThere(() => {})) { await loadSkills(folder); VR.set({}); }
  };
  VR.showSkill = s => api.skills({ show: s.path }).catch(e => VR.toast(e.message));
  // A new message that asks for the skill.
  VR.useSkill = s => { VR.openNew(S.project); S.drafts.new = `/${s.id} ${S.drafts.new || ""}`; VR.set({}); focusBox("new", s.id.length + 2); };
  // opencode sees a new file by itself, a moment later.
  const added = async names => {
    const folder = S.project;
    for (let i = 0; folder && i < 8 && !names.every(n => (S.skills[folder] || []).some(s => s.id === n)); i++) { await new Promise(r => setTimeout(r, 300)); await loadSkills(folder); }
    VR.toast(names.length === 1 ? `Added. Type /${names[0]} in a message to use it.` : `${names.length} skills added`);
    VR.set({});
  };
  VR.newSkill = async skill => { const { names } = await api.skills(skill); added(names); };
  VR.addSkills = async () => {
    if (S.picking) return;
    VR.set({ picking: true });
    try { const folder = await VR.chooseFolder("The skill's folder"); if (folder) await added((await api.skills({ folder })).names); }
    catch (e) { VR.toast(e.message); }
    finally { VR.set({ picking: false }); }
  };

  // ---- "#": the project's pull requests, the latest at once and then all of them
  const pullPlace = () => S.view === "task" ? VR.projectOf(S, S.tasks[S.open]) : S.project;
  VR.pullsOf = () => { const f = pullPlace(); return (S.pulls[f] || {}).list || ((S.github && S.github.prs) || []).filter(p => VR.sameFolder(p.folder, f)); };
  const loadPulls = async () => {
    const f = pullPlace(), have = S.pulls[f];
    if (!f || (have && Date.now() - have.at < 60000)) return;
    S.pulls[f] = { at: Date.now(), list: have && have.list };
    try { S.pulls[f] = { at: Date.now(), list: await api.pulls(f) }; }
    catch (e) { S.pulls[f] = have; S.pullsWhy = (S.github && S.github.problem) || (/git remotes/.test(e.message) ? "This project isn't on GitHub" : e.message); }
  };

  // ---- "@", "/", "#" and pictures
  const boxOf = key => document.querySelector(`[data-key="box-${CSS.escape(key)}"]`);
  const caretAt = (el, caret) => { if (el) { el.focus(); el.setSelectionRange(caret, caret); } };
  VR.focusBox = key => focusBox(key, (S.drafts[key] || "").length);
  const focusBox = (key, caret) => requestAnimationFrame(() => requestAnimationFrame(() => caretAt(boxOf(key), caret)));
  let asks = 0;
  VR.lookFor = async (key, el) => {
    const word = VR.commandOf(el.value) == null && el.selectionStart === el.selectionEnd && VR.wordAt(el.value, el.selectionStart), folder = here(), mine = ++asks;
    if (!word || !folder || (word.kind !== "pull" && !VR.ocReady())) { if (S.at) VR.set({ at: null }); return; }
    const was = S.at && S.at.key === key && S.at.start === word.start && S.at.kind === word.kind ? S.at : null;
    if (was && was.query === word.query) return;
    if (word.kind !== "file") { // the known ones at once, then what there is now
      const pull = word.kind === "pull", offer = ready => {
        const all = pull ? VR.pullsOf() : VR.skillsOf(), list = pull ? VR.findPulls(all, word.query) : VR.findSkills(all, word.query), on = S.at && list.findIndex(x => x === S.at.list[S.at.on] || (pull && S.at.list[S.at.on] && x.n === S.at.list[S.at.on].n));
        VR.set({ at: { key, ...word, list, on: ready && on > 0 ? on : 0, none: all.length ? null : !ready && !was ? "wait" : !ready ? was.none : pull ? S.pullsWhy || "This project has no pull requests yet" : "skills" } });
      };
      offer(false);
      if (!was) {
        S.pullsWhy = null;
        await (pull ? loadPulls() : Promise.all(skillPlaces().map(loadSkills)));
        if (S.at && S.at.kind === word.kind && S.at.key === key && S.at.start === word.start) { word.query = S.at.query; offer(true); }
      }
      return;
    }
    S.at = { key, ...word, list: was ? was.list : [], on: 0 };
    if (!was) await new Promise(r => setTimeout(r, 60)); // more may be typed
    if (mine !== asks) return;
    try {
      const list = (await api.oc("/fs/find", q(folder) + "&limit=8&query=" + encodeURIComponent(word.query))).data || [];
      if (mine === asks && S.at) VR.set({ at: { ...S.at, list, on: 0 } });
    } catch { /* it's only a help */ }
  };
  VR.pickFile = (key, f) => {
    const { start, query, kind } = S.at, text = S.drafts[key] || "", path = kind === "skill" ? f.id : kind === "pull" ? String(f.n) : f.path.replace(/\\/g, "/"), rest = text.slice(start + 1 + query.length), caret = start + path.length + 2;
    S.drafts[key] = text.slice(0, start) + { skill: "/", pull: "#", file: "@" }[kind] + path + (/^\s/.test(rest) ? "" : " ") + rest;
    if (kind === "file" && f.type !== "directory") S.picked[key] = { ...S.picked[key], [path]: true }; // a folder's name is enough for the agent
    asks++;
    const el = boxOf(key);
    if (el) { el.value = S.drafts[key]; caretAt(el, caret); } // at once: more may be typed before the page is drawn
    VR.set({ at: null });
  };
  const SIDE = 2000, HEAVY = 3e6, MOST_PICS = 8, ALL = 15e6; // models take no more, Bedrock refuses a heavy picture, and the server a message over 20 MB
  const readPicture = async file => {
    const uri = await new Promise((ok, no) => { const r = new FileReader(); r.onload = () => ok(r.result); r.onerror = () => no(r.error); r.readAsDataURL(file); });
    const img = await createImageBitmap(file), scale = Math.min(1, SIDE / Math.max(img.width, img.height));
    if (scale === 1 && file.size < HEAVY && /^image\/(png|jpeg|webp|gif)$/.test(file.type)) return uri;
    const c = h("canvas", { width: Math.max(1, Math.round(img.width * scale)), height: Math.max(1, Math.round(img.height * scale)) }), to = c.getContext("2d");
    to.fillStyle = "#fff"; to.fillRect(0, 0, c.width, c.height); to.drawImage(img, 0, 0, c.width, c.height);
    const png = c.toDataURL("image/png");
    return png.length < HEAVY ? png : c.toDataURL("image/jpeg", .85);
  };
  VR.addPictures = async (key, files) => {
    const all = files.filter(f => /^image\//.test(f.type));
    if (!all.length) return VR.toast("Only pictures can be added. Type @ to mention a file of the project.");
    for (const f of all) {
      if ((S.pics[key] || []).length >= MOST_PICS) { VR.toast(`${MOST_PICS} pictures are the most for one message`); break; }
      try { const uri = await readPicture(f), sum = (S.pics[key] || []).reduce((n, p) => n + p.uri.length, uri.length); if (sum > ALL) { VR.toast("These pictures are too large for one message"); break; } S.pics[key] = [...(S.pics[key] || []), { name: f.name || "Picture", uri }]; } catch { VR.toast(`Couldn't read ${f.name || "the picture"}`); }
      VR.set({});
    }
  };

  // Checks a task off, or takes it up again. opencode keeps it (an archived session).
  VR.settle = async (t, on) => {
    const before = [t.archived, t.metadata], metadata = { ...t.metadata, vramless: { ...(t.metadata || {}).vramless, active: !on } };
    Object.assign(t, { archived: on ? Date.now() : 0, metadata });
    VR.set({});
    try { await api.ocPatch("/session/" + t.id, { archived: on, metadata }); } catch (e) { [t.archived, t.metadata] = before; return fail(e); }
    if (!on) comeBack(t).catch(fail).then(() => loadGits([dirOf(t)]));
  };
  // A settled task whose copy was removed gets it back before it goes on.
  const coming = {}; // folder -> the restore that is under way
  const comeBack = async t => {
    const dir = dirOf(t);
    if (!VR.within(dir, S.info && S.info.copies)) return;
    if (!S.gits[dir]) await loadGits([dir]);
    if (!(S.gits[dir] || {}).gone) return;
    await (coming[dir] = coming[dir] || api.restoreCopy(dir).finally(() => delete coming[dir]));
    await loadGits([dir]);
  };
  const loadCopies = async () => { try { VR.set({ copies: await api.copies() }); } catch { /* the row stays away */ } };
  VR.freeCopies = async () => {
    VR.set({ busy: "copies" });
    try {
      const r = await api.removeCopies(VR.spareCopies(S).dirs), many = (n, w) => `${n} ${w}${n === 1 ? "" : "s"}`;
      VR.toast([r.removed && `Freed ${VR.size(r.bytes)}.`, r.kept.length && `Kept ${many(r.kept.length, "copy").replace("copys", "copies")}: ${[...new Set(r.kept.map(k => k.why))].join("; ")}.`].filter(Boolean).join(" "));
      for (const k of r.kept) delete S.gits[k.dir];
    } catch (e) { fail(e); }
    VR.set({ busy: null });
    loadCopies();
  };
  // Deletes a settled task for good. Answers what is only in its copy: then nothing was deleted, until it is asked with force.
  VR.deleteTask = async (t, force) => {
    const folder = VR.projectOf(S, t), said = await api.deleteTask(t.id, force);
    if (said && said.why) return said.why;
    VR.applyEvent(S, { type: "session.deleted", data: { sessionID: t.id } });
    for (const box of [S.drafts, S.pics, S.picked]) delete box[t.id];
    leaveDeleted(t.id, folder);
    VR.set({});
    return null;
  };
  // The page doesn't stay on a task that is gone, here or in another window.
  const leaveDeleted = (id, folder) => { if (S.open === id) { S.open = null; if (S.view === "task") VR.openNew(S.projects.includes(folder) ? folder : null); } };

  // ---- the subagents, in the panel
  VR.openAgents = () => VR.set({ panel: "agents", sub: null, confirm: null });
  // The work of one: its messages and commands, as they come.
  VR.openAgent = async (t, a) => {
    const sub = { id: a.child, top: t.top || t.id, name: a.name, agent: a.agent, location: t.location, msgs: [], asks: [], syncedAt: 0, running: !!S.working[a.child], loading: true };
    VR.set({ panel: "agents", sub, confirm: null });
    await loadSub();
  };
  const loadSub = async () => {
    const sub = S.sub;
    if (!sub) return;
    try { await loadMessages(sub); sub.problem = null; } catch (e) { sub.problem = e.message; }
    sub.loading = false;
    VR.set({});
    loadAnswered(sub).then(() => VR.set({}));
  };
  // An agent that changed files without making a branch: the task's title names one.
  const giveBranch = async t => {
    const dir = dirOf(t), g = S.gits[dir];
    if (!g || !g.copy || !g.detached || !(g.add + g.del) || t.running) return;
    const first = t.msgs.find(m => m.kind === "user");
    try { await api.branch(dir, t.title || (first && first.text) || "work"); await loadGits([dir]); } catch { /* git is in the middle of something: the pull request makes one */ }
  };
  VR.stopTask = async t => { try { await api.ocPost(`/session/${t.id}/interrupt`); } catch (e) { fail(e); } };
  // The task's planner was chosen under the hybrid mode there is now.
  const planned = async t => {
    const own = (t.metadata || {}).vramless || {}, planner = VR.hybridNow(S);
    if (!S.setup || (own.planner || "off") === planner) return;
    t.metadata = { ...t.metadata, vramless: { ...own, planner } };
    await api.ocPatch("/session/" + t.id, { metadata: t.metadata });
  };
  // Another choice of who plans reaches the tasks that are in Plan already.
  const replan = async t => {
    const model = VR.replan(S, t);
    if (model) { await useModel(t, withEffort(model, t.model.variant || S.prefs.effort)); await planned(t); }
  };
  const useModel = async (t, model) => { await api.ocPost(`/session/${t.id}/model`, { model }); t.model = model; };
  VR.setAgent = async (t, agent) => {
    if (!t) return VR.set({ newAgent: agent });
    try {
      const from = t.agent || "build", now = t.model || S.defaultModel, model = VR.switchModel(S, t, agent);
      await api.ocPost(`/session/${t.id}/agent`, { agent });
      t.agent = agent;
      t.models = { ...t.models, [from]: now };
      if (model && !(now && now.providerID === model.providerID && now.id === model.id)) await useModel(t, model.variant ? model : withEffort(model, (now && now.variant) || S.prefs.effort));
      if (agent === "plan") await planned(t);
    } catch (e) { return fail(e); }
    VR.set({});
  };
  // A plan ran out: the task goes on with another model, which stays this task's alone (D89).
  VR.goOnWith = async (t, model) => {
    try {
      await useModel(t, withEffort(model, (t.model && t.model.variant) || S.prefs.effort));
      if (t.agent === "plan") await planned(t);
    } catch (e) { return fail(e); }
    await VR.sendPrompt(t, "Go on where you stopped.").catch(() => {});
  };
  VR.setModel = async (t, model) => {
    try {
      const plan = (t ? t.agent : S.newAgent) === "plan";
      if (t) await useModel(t, withEffort(model, (t.model && t.model.variant) || S.prefs.effort));
      if (t && plan) await planned(t);
      await savePrefs(plan ? { plan: model, plan_at: VR.hybridNow(S) } : { model }); // remembered for new tasks, for this mode
    } catch (e) { return fail(e); }
    VR.set({});
  };
  // In a task a choice is that task's alone: "Full access" given once must not follow to the next one.
  VR.setEffort = async (t, effort) => {
    try { if (t) await useModel(t, withEffort(t.model || S.defaultModel, effort)); else await savePrefs({ effort }); } catch (e) { return fail(e); }
    VR.set({});
  };
  VR.setAccess = async (t, id) => {
    try {
      if (t) { const permissions = VR.rulesOf(id); await api.ocPatch("/session/" + t.id, { permissions }); t.permissions = permissions; }
      else await savePrefs({ access: id });
    } catch (e) { return fail(e); }
    VR.set({});
  };
  VR.reply = async (t, req, decision, save) => {
    try {
      await api.ocPost(`/session/${req.sessionID}/permission/${req.id}/reply`, { decision });
      answered.add(req.id);
      t.asks = t.asks.filter(r => r.id !== req.id);
      if (decision === "always") VR.toast(`Won't ask again in this ${req.scope === "task" ? "task" : "project"} for: ${save}`);
    } catch (e) { fail(e); }
    await loadAsks(dirOf(t)); // "always" can answer others too
    VR.set({});
  };

  // ---- a question of the agent's. Its answers so far are in S.answers: {at, values, picks}
  VR.answering = req => S.answers[req.id] = S.answers[req.id] || { at: 0, values: {}, picks: null, sending: false };
  const over = (t, req) => { answered.add(req.id); delete S.answers[req.id]; t.asks = t.asks.filter(r => r.id !== req.id); };
  // Takes the answer to the question on screen, and goes to the next one. After the last they go to the agent.
  VR.answer = async (t, req, value) => {
    const a = VR.answering(req), f = VR.fieldsOf(req, a.values)[a.at];
    if (a.sending || !f) return;
    a.values = { ...a.values };
    if (value === undefined) delete a.values[f.key]; else a.values[f.key] = value;
    a.picks = null; a.at++;
    const left = VR.fieldsOf(req, a.values);
    if (a.at < left.length) return VR.set({});
    const answer = Object.fromEntries(left.filter(x => a.values[x.key] !== undefined).map(x => [x.key, a.values[x.key]]));
    a.sending = true;
    VR.set({});
    try { await api.ocPost(`/session/${req.sessionID}/form/${req.id}/reply`, { answer }); over(t, req); }
    catch (e) { a.sending = false; a.at = Math.max(0, left.length - 1); if (e.status !== 400) await loadAsks(dirOf(t)); fail(e); throw e; }
    VR.set({});
  };
  VR.answerBack = req => { const a = VR.answering(req); if (!a.at) return; a.at--; a.picks = null; VR.set({}); };
  // The agent goes on without an answer. why is told to it.
  VR.skipQuestion = async (t, req, why) => {
    try { await api.ocDelete(`/session/${req.sessionID}/form/${req.id}` + (why ? "?message=" + encodeURIComponent(why) : "")); over(t, req); }
    catch (e) { fail(e); await loadAsks(dirOf(t)); }
    VR.set({});
  };
  // What is written in the message box while a question waits is the answer to it, if it can be one.
  VR.writeAnswer = async (t, text, more = {}) => {
    if (more.command) return VR.runCommand(t, more.command); // a question goes on waiting
    const req = t.asks[0], a = req && req.action === "form" && VR.answering(req), f = a && VR.fieldsOf(req, a.values)[a.at];
    if (!f) return VR.sendPrompt(t, text, more);
    if (!VR.canWrite(f) || (more.pics || []).length || (more.skills || []).length) { await VR.skipQuestion(t, req, "They answer in a message instead."); return VR.sendPrompt(t, text, { ...more, now: true }); }
    const value = VR.written(f, text);
    if (value === undefined) { VR.toast(f.type === "integer" ? "Write a whole number." : "Write a number."); throw new Error("not a number"); }
    return VR.answer(t, req, f.type === "multiselect" ? [...(a.picks || []), ...value] : value);
  };

  // ---- pull requests
  VR.createPull = async (t, title, body) => {
    VR.set({ busy: "pull" });
    try {
      const { n } = await api.createPull(dirOf(t), title, body);
      const metadata = { ...t.metadata, vramless: { ...(t.metadata || {}).vramless, pr: n } };
      t.metadata = metadata;
      VR.toast(`Opened pull request #${n}`);
      await Promise.all([api.ocPatch("/session/" + t.id, { metadata }), loadGitHub(true), loadGits([dirOf(t)])]);
    } catch (e) { VR.toast(e.message); }
    VR.set({ busy: null });
  };
  VR.merge = async (p, key) => {
    VR.set({ busy: key });
    try { await api.mergePull(p.folder, p.n); VR.toast(`Merged pull request #${p.n}`); await loadGitHub(true); } catch (e) { VR.toast(e.message); }
    VR.set({ busy: null, confirm: null });
  };

  // The app's server looks after it, every minute; the page only asks how it stands.
  let watchTimer = 0;
  const loadWatches = VR.loadWatches = async () => {
    clearTimeout(watchTimer);
    try { takeWatches(await api.watches()); } catch (e) { if (e.status === 404) S.watches = null; }
    watchTimer = setTimeout(loadWatches, (S.watches || []).some(w => w.note === "Looking at it") ? 2000 : (S.watches || []).length ? (document.hidden ? 30000 : 10000) : 120000);
  };
  const takeWatches = now => {
    const { calls, over } = VR.watchNews(S.watches || [], now), moved = JSON.stringify(now) !== JSON.stringify(S.watches);
    for (const w of calls) VR.tell(`Pull request #${w.n}`, w.note);
    if (moved) VR.set({ watches: now });
    if (moved && (over.length || now.length)) loadGitHub(true).then(() => {
      for (const w of over) { const t = S.tasks[w.task], p = t && VR.branchPull(S, t); if (p && p.state === "merged") VR.tell(`Pull request #${w.n}`, "It is merged"); }
    });
  };
  VR.watchPull = async (t, p, on, merge) => {
    VR.set({ busy: "watch" });
    try { S.watches = await api.watch({ task: t.id, n: p.n, on, merge: !!merge }); } catch (e) { VR.toast(e.message); }
    VR.set({ busy: null });
    loadWatches();
  };

  VR.markReady = async p => {
    VR.set({ busy: "ready" });
    try { await api.readyPull(p.folder, p.n); VR.toast(`Pull request #${p.n} is ready for review`); await loadGitHub(true); } catch (e) { VR.toast(e.message); }
    VR.set({ busy: null });
  };

  // ---- a pull request's title and description (D105), and its checks while they run
  const find = id => ((S.github && S.github.prs) || []).find(p => VR.ghId(p) === id);
  const put = p => { const was = find(VR.ghId(p)); if (!was) return; const [now] = VR.withEdits(S, [p]); if (JSON.stringify(now) !== JSON.stringify(was)) VR.set({ github: { ...S.github, prs: S.github.prs.map(x => x === was ? now : x) } }); };
  const readPull = async p => { try { put(await api.pull(p)); } catch { /* the next read of everything has it */ } };
  // Changes show at once and go to GitHub one after the other. was is what GitHub has, steps what is still to
  // come: make gives the new text from the old one, or null. from: only when nothing else changed since.
  const queues = {};
  const sameText = (a, b) => a.title === b.title && a.body === b.body;
  const change = (p, step) => new Promise((done, fail) => {
    const id = VR.ghId(p), on = queues[id] || { was: { title: p.title, body: p.body }, steps: [] };
    const show = () => { S.edits[id] = on.steps.reduce((text, s) => s.make(text) || text, on.was); const now = find(id); if (now) put(now); };
    on.steps.push({ ...step, done, fail });
    show();
    if (queues[id]) return;
    queues[id] = on;
    (async () => {
      while (on.steps.length) {
        const s = on.steps[0], now = s.make(on.was);
        try {
          if (s.from && !sameText(s.from, on.was)) throw Object.assign(new Error("the pull request was changed on GitHub meanwhile"), { status: 412 });
          if (now && !sameText(now, on.was)) { await api.editPull(p, now, on.was); on.was = now; }
          s.done();
        } catch (e) {
          if (e.status === 412) try { const { title, body } = await api.pull(p); on.was = { title, body }; } catch { s.again = true; }
          if (e.status === 412 && !s.from && !s.again) { s.again = true; show(); continue; } // on what is there now
          s.fail(e);
        }
        on.steps.shift();
        show();
      }
      delete queues[id];
      delete S.edits[id];
      const now = find(id);
      if (now) { put({ ...now, ...on.was }); readPull(now); }
    })();
  });
  // A box of its checklist. Its words find it again when the text was changed on GitHub meanwhile.
  VR.tickPull = (p, at, on) => {
    const words = l => VR.tickAt(l, 0, true), what = words(p.body.split("\n")[at]);
    const make = was => { const all = was.body.split("\n"), i = words(all[at]) === what ? at : all.findIndex(l => words(l) === what); return i < 0 ? null : { title: was.title, body: VR.tickAt(was.body, i, on) }; };
    return change(p, { make }).catch(e => VR.toast(e.message[0].toUpperCase() + e.message.slice(1)));
  };
  VR.editPull = p => { VR.set({ edit: { id: VR.ghId(p), title: p.title, body: p.body, was: { title: p.title, body: p.body } } }); requestAnimationFrame(() => requestAnimationFrame(() => document.querySelector('[data-key="edit-body"]')?.focus())); };
  VR.savePull = async p => {
    const e = S.edit;
    if (!e || e.busy || !e.title.trim()) return;
    VR.set({ edit: { ...e, busy: true, error: null } });
    const now = { title: e.title.trim(), body: e.body };
    try { await change(p, { make: () => now, from: e.was }); if (S.edit && S.edit.id === e.id) VR.set({ edit: null }); } catch (x) {
      if (S.edit && S.edit.id === e.id) VR.set({ edit: { ...S.edit, busy: false, error: x.status === 412 ? "It was changed on GitHub meanwhile, so nothing was saved. Copy what you wrote, cancel and edit it again." : x.message } });
    }
  };
  // The checks on screen are looked at often while they run, and their seconds count.
  let asked = false;
  setInterval(async () => {
    const p = VR.pullShown(S);
    if (document.hidden || asked || S.going || !VR.pullMoves(p, Date.now())) return;
    asked = true;
    await readPull(p);
    asked = false;
  }, 10000);
  setInterval(() => { if (!document.hidden) document.querySelectorAll("[data-since]").forEach(el => { const now = VR.took(Date.now() - Number(el.dataset.since)); if (el.textContent !== now) el.textContent = now; }); }, 1000);

  // ---- the settings
  // After an account is connected its models take a moment: opencode loads them for each folder.
  VR.awaitModels = async has => {
    for (const until = Date.now() + 25000; Date.now() < until; await new Promise(r => setTimeout(r, 700))) {
      if (here()) await loadModels(here());
      if (S.models.some(m => has.includes(m.providerID))) return true;
    }
    return false;
  };
  VR.keepPref = patch => savePrefs(patch).catch(() => {}); // an older Vramless on the other computer doesn't know it
  VR.setPref = async patch => { try { await savePrefs(patch); } catch (e) { return fail(e); } VR.set({}); };
  // Without their GPU: other models answer, and what is in AWS stays as it is until they come back (D75).
  VR.leaveGpu = async () => {
    const p = S.prefs, keep = m => m && m.providerID === "vramless" ? null : m;
    await savePrefs({ no_gpu: true, model: keep(p.model), plan: keep(p.plan), helper: keep(p.helper) });
    VR.set({ models: VR.withoutGpu(S.models) });
    if (here()) loadModels(here());
  };
  // And back: new tasks go to it again.
  VR.backToGpu = async () => {
    await savePrefs({ no_gpu: false, model: null, plan: null });
    VR.refreshGpu();
    VR.set({});
    VR.awaitModels(["vramless"]);
  };
  VR.saveSetup = async patch => {
    const before = S.setup, team = VR.teamNow(S);
    if (before.team && !team) return VR.toast(S.teamsError || "Looking for your team. Try again in a moment");
    VR.set({ setup: { ...before, ...patch } }); // at once; the server's answer follows
    try { S.setup = before.team ? await api.join(VR.teamChange(team, { context: team.context, ...S.setup })) : await api.saveSetup({ ...VR.changeOf(S.setup), start: false }); if (before.team) VR.loadTeams(); VR.toast("Saved"); } catch (e) { S.setup = before; VR.connects(e, () => VR.saveSetup(patch)) || VR.toast(e.message); }
    VR.set({});
  };
  VR.setProfile = async name => {
    try { await savePrefs({ profile: name }); } catch (e) { return fail(e); }
    VR.set({ account: null, scores: null, teams: null });
    VR.refreshGpu();
    loadAccount().then(VR.lookAhead);
  };
  VR.addProject = async path => {
    const p = String(path || "").trim().replace(/^"(.*)"$/, "$1"); // Windows' "Copy as path" adds quotes
    if (!p) return;
    const before = S.projects;
    try { await savePrefs({ projects: [...before, p] }); }
    catch (e) { return VR.toast(e.message); }
    const added = S.projects.find(f => !before.includes(f)) || S.projects.find(f => VR.sameFolder(f, p)) || p;
    VR.openNew(added);
    await Promise.all([loadSessions(added), loadGits(), loadGitHub(true)]);
    VR.set({});
  };
  // The system's folder dialog; a list of folders where there is none.
  VR.pickProject = async () => {
    if (S.picking) return; // a second click would open a second dialog after the first
    VR.set({ picking: true }); // the dialog can take a moment
    try { const folder = await VR.chooseFolder("Add a project"); if (folder) await VR.addProject(folder); }
    catch (e) { VR.toast(e.message); }
    finally { VR.set({ picking: false }); }
  };
  VR.removeProject = async folder => {
    try { await savePrefs({ projects: S.projects.filter(f => f !== folder) }); } catch (e) { return fail(e); }
    VR.set({});
  };
  VR.installCommand = async () => {
    try { await api.command(); await loadInfo(); VR.toast("Installed. Open a new terminal to use it."); } catch (e) { VR.toast(e.message); }
    VR.set({});
  };
  // A request was cut off. opencode starts again after some settings, and is there a moment later:
  // only when it still isn't does the page say so.
  let looking = null, cameBack = 0;
  const lost = () => {
    if (S.ocDown || looking || VR.isAway(S)) return;
    if (Date.now() - cameBack < 3000) { S.ocDown = true; return; }
    looking = setTimeout(async () => {
      try { await api.oc("/session/active"); cameBack = Date.now(); VR.retry(); } catch { S.ocDown = true; }
      looking = null;
      VR.set({});
    }, 800);
  };
  VR.retry = () => { S.ocDown = false; loadAll(); if (S.view === "task") { refreshTask(S.tasks[S.open]); loadSub(); } else if (S.project) loadModels(S.project); };

  // ---- the event stream. On (re)connect, everything on screen is fetched again.
  const ENDS = ["session.execution.succeeded", "session.execution.failed", "session.execution.interrupted"];
  let es = null;
  const connect = () => {
    if (es && es.readyState !== EventSource.CLOSED) return;
    es = new EventSource("/api/oc/event");
    es.onopen = () => VR.retry();
    // opencode starts again after a new setup. When it doesn't, the programs say why.
    es.onerror = () => { if (S.hosts && S.hosts.active) VR.lineDown(); VR.pollPrograms(); if (es.readyState === EventSource.CLOSED) setTimeout(() => VR.ocReady() && connect(), 2000); };
    es.onmessage = m => {
      let e;
      try { e = JSON.parse(m.data); } catch { return; }
      const id = e.data && (e.data.sessionID || (e.data.form || {}).sessionID);
      const question = e.type === "form.created" && e.data.form && VR.askOfForm(e.data.form), asks = question || (e.type === "permission.asked" && e.data);
      if (e.type === "permission.replied") answered.add(e.data.requestID);
      if (e.type === "form.replied" || e.type === "form.cancelled") { answered.add(e.data.id); delete S.answers[e.data.id]; }
      if (e.type === "permission.asked" && S.tasks[id] && VR.branchAsk(S.tasks[id], e.data)) {
        branches(S.tasks[id], e.data).then(done => { if (!done) { VR.applyEvent(S, e); wants(S.tasks[id], e.data); VR.set({}); } });
        return;
      }
      const gone = e.type === "session.deleted" && S.tasks[id] && VR.projectOf(S, S.tasks[id]), summing = S.tasks[id] && S.tasks[id].compacting;
      VR.applyEvent(S, e);
      if (e.type === "session.deleted") leaveDeleted(id, gone);
      // A task of the Claude plan ended: its use has grown, and at a limit Claude Code says when it is back.
      if (ENDS.includes(e.type) && ((S.tasks[id] || {}).model || {}).providerID === "claude-agent") VR.loadPlans(e.type === "session.execution.failed");
      const t = S.tasks[id], shown = t && S.view === "task" && S.open === t.id, sub = S.sub && S.sub.id === id && S.panel === "agents" ? S.sub : null;
      if (sub && (ENDS.includes(e.type) || e.type === "session.step.ended")) loadSub(); // as for a task: whole again
      if (asks && !t && !S.children[id]) taskOf(id).then(o => { if (o) { wants(o, asks); return loadAsks(dirOf(o)).then(() => VR.set({})); } }).catch(() => {});
      else if (asks) wants(t || S.tasks[S.children[id]], asks);
      if (ENDS.includes(e.type)) { if (t) (shown ? refreshTask(t) : loadGits([dirOf(t)])).then(() => { if (!summing) finished(t, e); if (shown && !summing && e.type === ENDS[0]) hint(t); if (VR.usedGitHub(t)) loadGitHub(true); return giveBranch(t); }); loadUsage(); } // the conversation and the changes come back whole
      else if (shown && e.type === "session.step.ended") loadMessages(t).then(() => VR.set({}), () => {}); // heals an event lost during a fetch
      if (t && /^session\.(compaction\.(ended|failed)|revert\.(committed|cleared))$/.test(e.type) && shown) loadMessages(t).then(() => VR.set({}), () => {});
      if (e.type === "vcs.branch.updated") loadGits();
      if (e.type === "model.updated" && here() && e.location && VR.sameFolder(e.location.directory, here())) loadModels(here());
      if (t && e.type === "session.tool.success") changesSoon(dirOf(t));
      if (shown && e.type === "session.shell.started") hear();
      if (t && e.type === "session.shell.ended") { changesSoon(dirOf(t)); loadGits([dirOf(t)]); if (VR.pushes(e.data.shell.command)) loadGitHub(true); }
      // Words of a hidden conversation change nothing on screen, and those of the reasoning only
      // once they make a sentence.
      if (/\.delta$/.test(e.type) && !shown && !sub) return;
      if (e.type === "session.reasoning.delta") { const x = t || sub, now = VR.thoughtOf(x); if (now === x.thought) return; x.thought = now; }
      VR.set({});
    };
  };

  // The other computer is there again: what happened meanwhile is read whole.
  VR.lineBack = () => { VR.pollPrograms(); loadInfo(); loadPrefs().then(() => { VR.loadSetup(); VR.refreshGpu(); loadUsage(); loadGitHub(); VR.retry(); connect(); }); };

  // opencode is there: at the start, or once it was installed.
  VR.ocStarted = () => {
    listed.clear(); // it reads every folder again
    loadInfo().then(() => VR.set({})); connect(); VR.loadAccounts();
  };

  // What the person chose in the sidebar, on the computer that has it.
  VR.arrive = async what => {
    const { task, project, add, carry } = what;
    if (carry && (carry.text || carry.pics.length)) { S.drafts.new = carry.text; S.pics.new = carry.pics; }
    if (!task) { VR.set({ going: null }); VR.openNew(S.projects.includes(project) ? project : null); if (add) VR.pickProject(); return; }
    if (!S.tasks[task]) {
      VR.set({ going: what });
      try {
        if (!await ocThere(() => {})) { VR.set({ going: null }); return VR.openNew(); } // the page says what is wrong
        takeSession((await api.oc("/session/" + task)).data);
        await loadGits([project]); // where its copies are
      } catch (e) { VR.set({ going: null }); if (!e.away) VR.toast(e.status === 404 ? "That task isn't there any more." : e.message); return VR.openNew(); }
    }
    VR.set({ going: null });
    return VR.openTask(task);
  };

  (async () => {
    const what = S.going;
    VR.mount();
    await VR.awaitHost();
    VR.unpack();
    VR.sayOlder();
    known = Promise.all([loadInfo(), loadPrefs()]);
    VR.pollPrograms();
    if (what) known.then(() => VR.arrive(what));
    await Promise.all([known, VR.loadSetup()]);
    if (S.view === "new" && !what) VR.openNew(); // or the person was faster
    if (S.view === "new" && !what && VR.isNew(S) && !VR.hostNow(S)) { VR.guide("hello"); loadAccount().then(VR.lookAhead); }
    S.settled = true;
    VR.startGpu();
    loadUsage();
    VR.localAgain();
    lookForUpdate();
    loadGitHub();
    loadWatches();
    // What changes outside the app: read again when the person comes back to it, and now and then.
    const again = () => { if (!document.hidden) { if (!(S.update || {}).state) lookForUpdate(); loadGitHub(); loadGits(); VR.localAgain(); if (VR.hasClaudePlan(S)) VR.loadPlans(); if (S.view === "task") loadChanges(here()); if (S.view === "new" && S.project) freshen(S.project); } };
    addEventListener("focus", again);
    setInterval(again, 2 * 60 * 1000);
    setInterval(() => { if (!document.hidden && S.view === "new" && S.project && (S.drafts.new || "").trim()) freshen(S.project); }, 45 * 1000); // a long message
  })();
})();
