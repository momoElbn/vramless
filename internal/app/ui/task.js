// A task: the conversation, the message box, the changes, the pull request and the subagents.
// The page a new task starts from is here too.
(() => {
  const S = VR.state, h = VR.h, I = VR.icon;
  const EDITS = ["edit", "write", "patch", "multiedit"];
  const ICON = { read: "eye", edit: "edit", write: "edit", patch: "edit", multiedit: "edit", grep: "search", glob: "search", search: "search", code_search: "search", websearch: "search", webfetch: "external", skill: "skill", question: "question", shell: "terminal", bash: "terminal", subagent: "agents", delete: "x" };

  const MOST = 400; // lines of one result; the rest is counted
  // Numbered lines, of a file or of a change, in the colors of its language. on is what a click on one does.
  const rows = (list, lang, on, under) => list.slice(0, MOST).map(l => [
    h("div", { class: (l.k === "+" ? "p" : l.k === "-" ? "m" : "") + (on ? " can" : ""), title: on && "Comment on this line", onclick: on && (() => { if (getSelection().isCollapsed) on(l); }) },
      h("span", {}, l.k === "-" ? l.old : l.now), h("span", {}, l.k === "-" ? "−" : l.k), h("code", {}, VR.painted(l.text, lang))), under && under(l)]);
  const lines = (list, lang) => h("div", { class: "diff" }, rows(list, lang));
  const more = n => n > MOST && h("div", { class: "more" }, `${n - MOST} more lines`);
  // Output: the command stands out, places in files line up, passed checks are green.
  function output(all) {
    const at = l => l.match(/^(\S+:\d+) {2}(.*)$/), shown = all.slice(0, MOST), wide = Math.min(60, Math.max(0, ...shown.map(l => at(l) ? at(l)[1].length : 0)));
    return h("pre", {}, shown.map((l, i) => [i > 0 && "\n", at(l) ? [h("span", { class: "loc" }, at(l)[1].padEnd(wide + 2)), at(l)[2]] : i === 0 && l.startsWith("$ ") ? [h("span", { class: "loc" }, "$ "), h("b", {}, l.slice(2))]
      : /^\s*✓/.test(l) ? [l.slice(0, l.indexOf("✓")), h("span", { class: "good" }, "✓"), l.slice(l.indexOf("✓") + 1)] : l]));
  }

  // One line for each tool call or command. It opens to show the code, the change or the output.
  // It is only made again when something it shows is another: there can be hundreds.
  function toolRow(t, p) {
    const dir = VR.dirOf(t), child = p.name === "subagent" && (p.state.metadata || {}).sessionID, on = child && VR.agentModel(S, child), open = !!S.toolOpen[p.id];
    const later = !!(child && S.working[child]), running = later || ["streaming", "running"].includes(p.state.status); // it works on after its call has ended
    return VR.still([p.id, VR.toolBrief(dir, p).n, open, running, on && on.name].join(), "div", { class: "call" + (running ? " running" : "") }, () => toolLine(t, p, dir, child, open, later, running));
  }
  function toolLine(t, p, dir, child, open, later, running) {
    const { verb, what } = VR.toolTitle(dir, later ? { ...p, state: { ...p.state, status: "running" } } : p), r = open ? VR.toolResult(dir, p) : VR.toolBrief(dir, p), d = VR.toolDelta(p);
    return [h("button", { class: "tool", "data-key": "tool-" + p.id, "aria-expanded": String(open), onclick: () => VR.set({ toolOpen: { ...S.toolOpen, [p.id]: !open }, hold: true }) },
        I(r.error != null ? "x" : ICON[p.name] || "file", 14), h("span", { class: "name cut" }, verb, what && " ", what && h("code", {}, what)),
        d ? VR.delta(d.a, d.d) : r.detail && h("span", { class: "faint", style: "white-space:nowrap" }, r.detail), h("span", { class: "turn" }, I("chevron-right", 13))),
      child && runsOn(child),
      open && VR.still(r, "div", { class: "result", tabindex: 0, role: "region", "aria-label": verb + " " + what, "data-scroll": "result-" + p.id }, () => [
        r.error != null ? h("pre", {}, r.error) : r.files ? r.files.map(f => { const l = VR.parsePatch(f.patch); return [r.files.length > 1 && h("pre", {}, h("b", {}, VR.relPath(f.file, dir))), lines(l, VR.langOf(f.file)), more(l.length)]; })
          : r.lines ? [lines(r.lines, VR.langOf((p.state.input || {}).path || (p.state.input || {}).filePath)), more(r.lines.length)] : r.out && r.out.length ? [output(r.out), more(r.out.length)] : h("pre", {}, running ? "Working" : "Nothing to show"),
        child && h("button", { class: "its-work", onclick: () => VR.openAgent(S.tasks[t.id] || t, { child, name: what, agent: (p.state.input || {}).agent }) }, "Show its work", I("chevron-right", 13))])];
  }

  // What went wrong with the model, in opencode's own words.
  const problem = (e, m) => e.type === "aborted" ? h("p", { class: "faint", style: "font-size:var(--md)" }, "Stopped")
    : h("p", { class: "err", title: e.message }, VR.errorText(m, e.message));
  const total = list => [list.reduce((n, f) => n + (f.additions || 0), 0), list.reduce((n, f) => n + (f.deletions || 0), 0)];

  // One sentence of what the agent thinks, under everything else. A sentence stays long enough
  // to be read, however fast the model is.
  const STAYS = 1800;
  const fresh = () => ({ task: null, text: "", at: 0, turn: false, timer: 0 }), ofTask = fresh(), ofSub = fresh(); // a subagent's is there at the same time
  function thought(t, seen) {
    const text = VR.thoughtOf(t), left = seen.at + STAYS - Date.now();
    clearTimeout(seen.timer);
    if (seen.task === t.id && seen.text && text && text !== seen.text && left > 0) seen.timer = setTimeout(() => VR.set({}), left);
    else if (seen.task !== t.id || text !== seen.text) Object.assign(seen, { task: t.id, text, at: Date.now(), turn: !seen.turn });
    return seen.text;
  }

  // The text of a message: the skills it asked for in blue, its pull requests in the color of their state.
  const asked = m => { let at = 0; const out = []; const refs = [...VR.skillsIn(m.text, [...(m.skills || []).map(id => ({ id })), ...VR.skillsOf()]), ...VR.pullsIn(m.text, VR.pullsOf())].sort((a, b) => a.start - b.start);
    for (const { start, end, text, pull: p } of refs) { out.push(m.text.slice(at, start), p ? h("button", { class: "ref " + VR.prKind(p), title: `${VR.prSays(p)}\n${p.title}`, onclick: () => VR.openPage(p.url) }, text) : h("span", { class: "ref" }, text)); at = end; } return [...out, m.text.slice(at)]; };
  // What the person wrote, on the right, with its pictures. Undo takes it back, and all that came after it;
  // Antigravity has none.
  const FROM = "You are a subagent spawned by another session.\n"; // opencode's own words over the task it was given
  const said = (t, m, can) => t.top ? h("div", { class: "given" }, VR.still(m.id, "div", { class: "msg" }, () => VR.renderText(m.text.startsWith(FROM) ? m.text.slice(FROM.length) : m.text))) : h("div", { class: "said" },
    h("div", { class: "you" }, m.pics && m.pics.length > 0 && VR.still(m.id + m.pics.length, "div", { class: "pics" }, () => m.pics.map(p => h("img", { src: p.uri, alt: p.name, title: p.name, onclick: e => e.currentTarget.classList.toggle("big") }))), asked(m)),
    can && [VR.copyBtn("Copy the message", m.text), !VR.byAgy(t) && VR.iconBtn("undo", "Undo from here: takes back this message and the changes after it", () => VR.undo(t, m))]);
  // One the agent hasn't read: gray and dotted until it has. It waits for the end of the work, unless it is steered with it.
  const unread = (t, m) => { const now = m.delivery === "steer" && t.running; return h("div", { class: "said unread" },
    h("div", { class: "col" }, h("div", { class: "you" }, m.pics && m.pics.length > 0 && VR.still(m.id + m.pics.length, "div", { class: "pics" }, () => m.pics.map(p => h("img", { src: p.uri, alt: p.name, title: p.name }))), asked(m)),
      h("div", { class: "row" }, now ? h("span", { class: "steering", role: "status", title: "The agent reads it as soon as what it does now is done" }, I("steer", 13), "Steering")
        : h("button", { class: "steer", title: t.running ? "The agent reads it before its next step, instead of after its work" : "Sends it to the agent", onclick: () => VR.steer(t, m) }, I("steer", 13), t.running ? "Steer" : "Send"),
      VR.iconBtn("x", "Take it back", () => VR.unsend(t, m))))); };
  // The conversation was summed up, to make room. The line opens to show the summary.
  function summed(m) {
    const open = !!S.toolOpen[m.id], failed = m.status === "failed";
    return h("div", { class: "call" }, h("button", { class: "tool", "aria-expanded": String(open), onclick: () => VR.set({ toolOpen: { ...S.toolOpen, [m.id]: !open }, hold: true }) },
      I(failed ? "x" : "compact", 14), h("span", { class: "name cut" }, failed ? "Couldn't sum up the conversation" : "Summed up the conversation, to make room"), h("span", { class: "turn" }, I("chevron-right", 13))),
    open && h("div", { class: "result", tabindex: 0, role: "region", "aria-label": "The summary", "data-scroll": "result-" + m.id }, failed ? h("pre", {}, (m.error || {}).message || "Try again.") : h("div", { class: "msg pad" }, VR.renderText(m.summary))));
  }

  // A command of the person's own, with what it says. It is open from the start: they ran it to see that.
  const withPages = l => l.split(/(https?:\/\/[^\s<>"'`]*[^\s<>"'`.,;:)\]])/).map((x, i) => i % 2 ? h("a", { role: "link", tabindex: 0, title: "Open this page", onclick: () => VR.openPage(x), onkeydown: e => { if (e.key === "Enter") VR.openPage(x); } }, x) : x);
  function ran(t, m) {
    const going = m.status === "running", open = S.toolOpen[m.id] ?? true, live = (S.shellOut[m.shell] || {}).text || "", how = VR.ranHow(m);
    const text = VR.plain(going || (m.status === "killed" && live) ? live : m.out).replace(/\n+$/, ""), all = text ? text.split("\n") : [], over = all.length - MOST;
    return h("div", { class: "call ran" + (going ? " running" : "") }, h("div", { class: "row" },
      h("button", { class: "tool", "aria-expanded": String(open), title: m.command, onclick: () => VR.set({ toolOpen: { ...S.toolOpen, [m.id]: !open }, hold: true }) },
        I(how ? "x" : "terminal", 14), h("span", { class: "name cut" }, going ? "Running " : "You ran ", h("code", {}, m.command)), how && h("span", { class: "faint", style: "white-space:nowrap" }, how), h("span", { class: "turn" }, I("chevron-right", 13))),
      going && m.shell && h("button", { class: "btn small", onclick: () => VR.stopCommand(t, m) }, "Stop")),
    open && (all.length > 0 || !going) && h("div", { class: "result", tabindex: 0, role: "region", "aria-label": "What it says", "data-scroll": "live-" + m.id },
      over > 0 && h("div", { class: "more", style: "padding:8px 13px 0" }, `${over} lines before`), h("pre", {}, all.length ? all.slice(-MOST).map((l, i) => [i > 0 && "\n", withPages(l)]) : h("span", { class: "loc" }, "It said nothing"))));
  }

  // The conversation, oldest first. Consecutive tool lines are one group. A subagent's (t.top) is read only:
  // what it changes is among its task's changes, and its questions are asked there.
  function flow(t) {
    const seen = t.top ? ofSub : ofTask;
    const out = [], msgs = VR.shownMsgs(t), undone = VR.undone(t);
    const waits = !t.top && t.asks[0] && t.asks[0].source;
    let tools = null, openText = false, answer = null, turn = [];
    const add = el => { tools = null; out.push(el); };
    // Under an answer: copy it, and who gave it.
    const foot = () => {
      const who = answer ? VR.whoAll(S, t, turn) : [];
      if (answer) add(h("div", { class: "by" }, VR.copyBtn("Copy the answer", answer), who.map((w, i) => h("span", { class: "who-did", title: w.why }, i > 0 && "then", VR.modelLogo(w.logo || "", 13), w.name))));
      answer = null; turn = [];
    };
    for (const [i, m] of msgs.entries()) {
      if (m.kind === "shell") { // in the middle of an answer, or after it
        const next = msgs.slice(i + 1).find(x => x.kind !== "shell");
        if (next ? next.kind !== "assistant" : !t.running) foot();
        add(ran(t, m));
        continue;
      }
      if (m.kind === "user") { foot(); add(said(t, m, !t.running && !t.top && t.id !== "sending")); continue; }
      if (m.kind === "compaction") { if (m.status !== "running") { foot(); add(summed(m)); } continue; }
      turn.push(m);
      for (const p of m.content) {
        if (p.type === "reasoning" || (waits && p.id === waits.id)) continue; // reasoning is one line at the end; the card shows what waits
        if (p.type === "text") { openText = openText || p.open; if (p.text.trim()) { add(VR.still(p.text + (p.open ? "\n…" : ""), "div", { class: "msg" }, () => VR.renderText(p.text, !p.open && VR.dirOf(t)))); answer = p.text; } continue; }
        if (!tools) out.push(tools = h("div", { class: "tools" }));
        tools.append(toolRow(t, p));
      }
      if (m.error) add(problem(m.error, m.model || t.model));
    }
    if (!t.running) foot();
    const last = msgs[msgs.length - 1];
    if (t.error && !undone && !(last && last.error)) add(problem(t.error, t.model));
    // While the agent runs: what it thinks. The light moves over it when nothing else moves.
    const movingTool = msgs.some(m => m.content && m.content.some(p => p.type === "tool" && ["streaming", "running"].includes(p.state.status)));
    if (t.compacting) add(h("div", { class: "working" }, h("span", { class: "name" }, "Summing up the conversation")));
    else if (t.running && !t.asks.length && !openText) {
      const thinks = t.retry ? "" : thought(t, seen);
      if (thinks) add(h("div", { class: "thought" + (movingTool ? "" : " working") + (seen.turn ? " turned" : ""), title: thinks }, I("brain", 15), h("span", { class: "name" }, thinks)));
      else if (!movingTool) add(h("div", { class: "working" }, h("span", { class: "name" }, t.retry ? VR.retryText(t, S) : t.step || "Working")));
      if (VR.awaitsAws(t)) add(h("div", { class: "row" }, h("button", { class: "btn small primary", onclick: () => VR.openConnect({ again: true }) }, "Sign in to AWS")));
    }
    if (!t.top && (!t.running || t.asks.length) && S.changes.length) add(h("button", { class: "changed", onclick: () => VR.set({ panel: "changes" }) },
      h("span", { class: "grow" }, S.changes.length === 1 ? "1 file changed" : S.changes.length + " files changed"), VR.delta(...total(S.changes)), I("chevron-right", 14)));
    if (!t.top && VR.planned(t)) add(h("div", { class: "row" }, h("button", { class: "btn primary", title: "Switches to Build and goes on", onclick: () => VR.startBuilding(t) }, "Start building"), h("span", { class: "faint", style: "font-size:var(--sm)" }, "or say what to change in the plan")));
    if (undone) add(h("div", { class: "undone" }, I("undo", 14), h("span", { class: "grow" }, undone.n === 1 ? "Undone. " : `${undone.n} messages undone. `, undone.kept ? "The files couldn't be put back: look at the changes." : undone.files ? `${undone.files === 1 ? "1 file" : undone.files + " files"} put back.` : "No files had changed.",
      h("span", { class: "faint" }, " What a command did outside these files stays.")), h("button", { class: "btn small", onclick: () => VR.redo(t) }, "Redo")));
    if (!t.top) for (const m of VR.waiting(t)) add(unread(t, m));
    return h("div", { class: "flow", "data-scroll": "flow-" + t.id }, h("div", {}, out));
  }

  const ready = p => p.state === "open" && p.draft && h("button", { class: "btn small ready", title: "Marks the pull request as ready for review", disabled: S.busy === "ready", onclick: () => VR.markReady(p) }, S.busy === "ready" ? "Marking" : "Ready");
  // ---- the task at a glance, at the top right while the side panel is closed: its branch, pull
  // request, changes and subagents. Always there for the drawing, so that the conversation keeps its place.
  const AGENTS = 3; // the rest is counted
  function glance(t) {
    const branch = VR.branchOf(S, t), p = VR.branchPull(S, t), n = S.changes.length, agents = VR.agentsOf(S, t), busy = agents.filter(a => a.state === "running").length;
    const issue = VR.issueOf(S, t);
    if (S.panel || !(branch || p || n || agents.length || issue)) return h("aside", { class: "glance none" });
    const checks = p && p.state === "open" ? p.checks : [], failed = checks.filter(c => c.state === "fail").length, wait = checks.some(c => c.state !== "fail" && c.state !== "pass");
    // A subagent's line leads to its work, in the panel. Before it has begun, to its call in the conversation.
    const show = a => { if (a.child) return VR.openAgent(t, a); VR.set({ toolOpen: { ...S.toolOpen, [a.id]: true }, hold: true }); requestAnimationFrame(() => requestAnimationFrame(() => document.querySelector(`[data-key="tool-${CSS.escape(a.id)}"]`)?.scrollIntoView({ block: "center" }))); };
    return h("aside", { class: "glance", "aria-label": "This task at a glance" },
      branch && h("div", { class: "line", title: `${branch}, ` + (VR.within(VR.dirOf(t), S.info && S.info.copies) ? "in this task's own copy of the project" : "in the project's folder") }, I("git-branch", 14), h("span", { class: "grow cut" }, branch)),
      p && h("div", { class: "of-pr" },
        h("button", { class: "line", title: `${p.title}: ${p.draft && p.state === "open" ? "draft" : p.state}` + (failed ? `, ${failed} failed` : checks.length && !wait ? ", all checks passed" : checks.length ? ", checks running" : ""), onclick: () => VR.set({ panel: "pr", confirm: null }) },
          h("span", { class: "pr " + VR.prKind(p) }, I(VR.prIcon(p), 14)), h("span", { class: "grow" }, h("span", { class: "title" }, p.title),
            h("span", { class: "faint num" }, "#" + p.n, VR.watchOf(S, t) && h("span", { class: VR.watchOf(S, t).state === "stuck" ? "bad" : "", title: "Watched: " + VR.watchOf(S, t).note }, I("eye", 13)), checks.length > 0 && VR.checkMark(VR.checksOf(checks).is)))),
        ready(p)),
      issue && h("button", { class: "line", title: `Issue #${issue.n}${issue.title && ": " + issue.title}\nOpen on GitHub`, onclick: () => VR.openPage(issue.url) }, I("issue", 14), h("span", { class: "grow cut" }, issue.title || "Issue"), h("span", { class: "faint num" }, "#" + issue.n)),
      n > 0 && h("button", { class: "line", title: n === 1 ? "1 file changed. Show it" : n + " files changed. Show them", onclick: () => VR.set({ panel: "changes" }) }, I("file-diff", 14), h("span", {}, "Changes"), h("span", { class: "grow cut faint" }, VR.against(S, t)), VR.delta(...total(S.changes))),
      agents.length > 0 && h("div", { class: "agents" },
        h("button", { class: "line top", title: "Show the subagents", onclick: VR.openAgents }, I("agents", 14), h("span", { class: "grow" }, "Subagents"), h("span", { class: "faint num" }, busy ? `${busy} working` : agents.length)),
        agents.slice(0, AGENTS).map(a => h("button", { class: "line one", title: `${a.name}: ${doing(a)}`, onclick: () => show(a) }, mark(a), named(a))),
        agents.length > AGENTS && h("button", { class: "line one faint", title: "Show all of them", onclick: VR.openAgents }, h("span", { style: "width:13px" }), `${agents.length - AGENTS} more`)));
  }
  // Under a subagent's line: whose model it runs on.
  const runsOn = child => { const m = VR.agentModel(S, child); return m && h("span", { class: "on-model", title: "Runs on " + m.name }, VR.modelLogo(m.logo || "", 12), h("span", { class: "cut" }, m.name)); };
  const named = a => h("span", { class: "grow agent-name" }, h("span", { class: "cut" }, a.name), runsOn(a.child));
  // How a subagent stands: in a word, and as a sign.
  const doing = a => a.asks ? "needs your answer" : { running: "working", done: "done", failed: "didn't finish" }[a.state];
  const mark = a => a.state === "running" ? h("span", { class: "spin" }) : h("span", { class: a.state === "done" ? "good" : "bad" }, I(a.state === "done" ? "check" : "x", 13));

  // ---- the subagents, in the panel: all of them, or the work of one
  function agentsPanel(t) {
    const all = VR.agentsOf(S, t), sub = S.sub;
    if (!sub) return h("div", { class: "in", "data-scroll": "panel-agents" }, !all.length ? note("This task has no subagents.") : h("div", { class: "agent-list" }, all.map(a =>
      h("button", { class: "agent-row", disabled: !a.child, title: a.name, onclick: () => VR.openAgent(t, a) }, mark(a), named(a), h("span", { class: a.asks ? "ask-tag" : "faint" }, a.asks ? VR.asksFor(t, a.child) : doing(a)[0].toUpperCase() + doing(a).slice(1)), I("chevron-right", 13)))));
    // One of a subagent's own isn't in the task's list: its session says how it stands.
    const a = all.find(x => x.child === sub.id) || { state: sub.running ? "running" : (sub.msgs[sub.msgs.length - 1] || {}).error ? "failed" : "done", asks: t.asks.some(r => r.sessionID === sub.id) };
    const begun = sub.msgs.length > 0;
    sub.asks = t.asks.filter(r => r.sessionID === sub.id); // it waits, and thinks nothing meanwhile
    return [h("div", { class: "agent-top" }, VR.iconBtn("arrow-left", "All subagents", VR.openAgents), h("span", { class: "grow agent-name", title: sub.name }, h("span", { class: "cut" }, sub.name), runsOn(sub.id)), begun && [mark(a), h("span", { class: "faint" }, doing(a)[0].toUpperCase() + doing(a).slice(1))]),
      sub.problem && !begun ? note(sub.problem) : !begun ? h("div", { class: "in" }, sub.loading ? h("div", { class: "pad" }, h("span", { class: "spin slow" })) : note("It hasn't begun yet.")) : flow(sub), sub.asks.length > 0 && h("div", { class: "agent-asks" }, ask(t, sub))];
  }

  // ---- the approval card, above the box, for the permission this task waits on. A subagent's is also under
  // its work (from): in a narrow window the panel lies over the box.
  function ask(t, from) {
    const req = (from || t).asks[0], by = !from && req && req.sessionID !== t.id && VR.agentsOf(S, t).find(a => a.child === req.sessionID);
    if (!req) return null;
    if (req.action === "form") return question(t, req, by);
    const dir = VR.dirOf(t), save = (req.save || []).join(", "), where = req.scope === "task" ? "task" : "project";
    // Antigravity asks for a choice of its own, which no rule can answer.
    if (req.action === "question") return h("div", { class: "ask", role: "group", "aria-label": "Question" }, h("div", { class: "grow" }, (req.resources || []).join(" ") || "Antigravity asks you to choose"),
      h("div", { class: "row wrap" }, h("button", { class: "btn plain", onclick: () => VR.reply(t, req, "reject") }, "Skip"), (req.choices || []).map(c => h("button", { class: "btn", onclick: () => VR.reply(t, req, c.id) }, c.name))));
    const tool = (from || t).msgs.flatMap(m => m.content || []).find(p => p.type === "tool" && req.source && p.id === req.source.id), input = (tool && tool.state.input) || {};
    const what = req.action === "shell" ? input.command || (req.resources || []).join(" ") : (EDITS.includes(req.action) ? (tool && tool.name === "delete" ? "Delete " : "Edit ") : req.action === "tool" ? "" : req.action + " ") + (req.resources || []).map(r => VR.relPath(r, dir)).join(" ");
    const why = input.description || (req.action === "shell" ? (input.workdir && !VR.sameFolder(input.workdir, dir) ? "Runs in " + VR.shortPath(input.workdir, S.info && S.info.home) : (VR.within(dir, S.info && S.info.copies) ? "Runs in this task's copy of " : "Runs in ") + VR.base(VR.projectOf(S, t) || dir)) : EDITS.includes(req.action) ? (tool && tool.name === "delete" ? "Deletes this file" : "Changes this file") : { external_directory: "Outside this project's folder", webfetch: "Opens a page on the internet", websearch: "Searches the internet" }[req.action] || "Needs your permission");
    return h("div", { class: "ask", role: "group", "aria-label": "Approval" },
      h("div", { class: "grow" }, h("code", { class: "mono" }, what), h("div", { class: "muted", style: "font-size:var(--sm)" }, by && `${by.name}: `, by ? why[0].toLowerCase() + why.slice(1) : why)),
      h("div", { class: "row" },
        h("button", { class: "btn plain", onclick: () => VR.reply(t, req, "reject") }, "Deny"),
        save && h("button", { class: "btn", title: `Never ask again in this ${where} for: ${save}`, onclick: () => VR.reply(t, req, "always", save) }, "Always allow"),
        h("button", { class: "btn primary", onclick: () => VR.reply(t, req, "once") }, "Allow")));
  }

  // ---- a question of the agent's: one at a time, a button for each answer. The message box takes one in the person's words.
  function question(t, req, by) {
    const a = VR.answering(req), all = VR.fieldsOf(req, a.values), at = Math.min(a.at, all.length - 1), f = all[at];
    if (!f) return null;
    const many = f.type === "multiselect", choices = VR.choicesOf(f), before = a.values[f.key], picks = a.picks || (many && before) || [], text = VR.questionText(f), head = f.title && f.title !== text ? f.title : "";
    const toggle = v => { a.picks = picks.includes(v) ? picks.filter(x => x !== v) : [...picks, v]; VR.set({}); };
    const say = v => VR.answer(t, req, v).catch(() => {});
    const typed = VR.canWrite(f) ? (S.drafts[t.id] || "").trim() : ""; // in the message box: it goes along
    const own = picks.filter(v => !choices.some(c => c.value === v));
    return h("div", { class: "ask question", role: "group", "aria-label": "Question" },
      h("div", { class: "q-top" }, h("span", { class: "grow cut" }, [by && by.name, head].filter(Boolean).join(": ") || "Question"), all.length > 1 && h("span", { class: "num" }, `${at + 1} of ${all.length}`)),
      h("div", { class: "q" }, VR.still(text, "div", { class: "msg" }, () => VR.renderText(text))),
      f.type === "external" && h("button", { class: "opt", onclick: () => VR.openPage(f.url) }, I("external", 15), h("span", { class: "grow cut" }, f.url)),
      choices.length > 0 && h("div", { class: "opts", role: many ? "group" : null }, choices.map((c, i) => {
        const on = many ? picks.includes(c.value) : before === c.value, label = String(c.label || c.value);
        return h("button", { class: "opt" + (on ? " on" : ""), role: many ? "checkbox" : null, "aria-checked": many ? String(on) : null, "data-key": `opt-${req.id}-${f.key}-${i}`, disabled: a.sending, onclick: () => many ? toggle(c.value) : say(c.value) },
          many && h("span", { class: "tick" + (on ? " on" : "") }, on && I("check", 11)),
          h("span", { class: "grow" }, h("span", {}, label.replace(VR.RECOMMENDED, "")), VR.RECOMMENDED.test(label) && h("span", { class: "tag" }, "Recommended"), c.description && h("div", { class: "sub" }, c.description.replace(/`/g, ""))));
      })),
      h("div", { class: "row" }, h("span", { class: "grow faint" }, a.sending ? "Sending" : own.length ? "Also: " + own.join(", ") : VR.canWrite(f) ? (many ? "Add your own below" : choices.length ? "Or write your own answer below" : "Write your answer below") : ""),
        at > 0 && h("button", { class: "btn plain", disabled: a.sending, onclick: () => VR.answerBack(req) }, "Back"),
        h("button", { class: "btn plain", disabled: a.sending, title: "The agent goes on without your answer", onclick: () => VR.skipQuestion(t, req, "They skipped this question. Go on with your own best judgment.") }, "Skip"),
        (many || f.type === "external") && h("button", { class: "btn primary", disabled: a.sending || (many && !picks.length && !typed), onclick: () => { if (many && typed) S.drafts[t.id] = ""; say(many ? [...picks, ...(typed ? [typed] : [])] : undefined); } }, at === all.length - 1 ? "Done" : "Next")));
  }

  // ---- a plan ran out (D89): above the box, what the task can do now.
  function limit(t) {
    const stop = VR.planStop(S, t);
    if (!stop) return null;
    const plan = stop.account.plan, who = plan.replace(/ (plan|account)$/, ""), or = VR.hasOpenRouter(S), next = or && VR.backupModel(S);
    const resets = stop.resets ? `It resets ${VR.atTime(stop.resets)}. ` : "";
    return h("div", { class: "ask out", role: "group", "aria-label": "Plan limit" },
      h("b", {}, `Your ${plan} reached its limit`),
      h("span", { class: "muted" }, resets + (or ? "The task can go on now with a model on OpenRouter, which bills what you use." : "With OpenRouter the task can go on now, on a model that bills what you use.")),
      h("div", { class: "row wrap" },
        h("button", { class: "btn plain", onclick: () => VR.set({ waited: { ...S.waited, [t.id]: stop.reply } }) }, `Wait for ${who}`),
        or ? [h("button", { class: "btn", onclick: () => VR.set({ menu: "model" }) }, "Choose another model"),
          next && h("button", { class: "btn primary", onclick: () => VR.goOnWith(t, next) }, `Go on with ${VR.modelName(next)}`)]
          : h("button", { class: "btn primary", onclick: () => VR.connectAccount("openrouter") }, "Add OpenRouter")));
  }

  // ---- the message box. Enter sends, Shift+Enter is a new line. While the agent works
  // and the box is empty, the button stops it.
  const idOf = m => m ? m.providerID + "/" + m.id : null;
  // The models under their headings. An account's newest come first, and the rest on request.
  // agy: only Antigravity's models (true) or only opencode's (false), which a task that has begun stays with.
  const modelOptions = VR.modelOptions = (chosen, agy) => {
    const g = VR.modelGroups(S.setup, agy == null ? S.models : S.models.filter(m => VR.agyModel(m) === agy)), option = (group, name, sub, brand) => m => ({ id: idOf(m), group, name: name(m) || m.name || m.id, sub: sub(m), logo: brand(m) || VR.brand(m.id) || VR.brand(m.name) });
    const own = m => VR.ownModel(S.setup, m), bed = m => VR.bedrockOf(S.setup, m), front = m => m.providerID === "vramless" && S.setup && S.setup.frontier.find(f => f.served === m.id || f.id === m.id), none = () => null;
    return [...g.vramless.map(option("Vramless", m => (own(m) || {}).family || (bed(m) || front(m) || {}).name,
      m => own(m) ? "Your GPU in AWS" + (VR.notStarted(S, m) ? ", not started" : "") : bed(m) ? "Amazon Bedrock, on your AWS bill" + (bed(m).ready ? "" : ". Needs a request to AWS") : "Frontier model", m => (own(m) || {}).brand)),
    ...g.computer.map(option(VR.localPlace(S) || "Your computer", none, () => VR.localPlace(S) ? "Your own hardware, on your other computer" : "Your own hardware: your code stays there", none)),
    ...g.accounts.flatMap(a => {
      const { main, more } = VR.mainModels(a.models, chosen, VR.picksOf(S, a.id)), all = S.allOf[a.id], head = { groupLogo: a.logo || a.id, groupNote: "Your code goes to " + (a.to || a.maker) };
      return [...(all ? a.models : main).map(m => ({ ...option(a.name, none, () => VR.priceOf(S, m) || VR.paidBy(S, m), none)(m), ...head })),
        more > 0 && !all && { id: "all:" + a.id, group: a.name, name: `Show all ${a.models.length}`, stay: true }].filter(Boolean);
    }),
    ...g.opencode.map(option("opencode", none, m => m.providerID === "opencode" ? "Hosted by opencode: your code leaves this computer" : (m.providerName || m.providerID) + ", from your opencode settings", none))];
  };
  // What a menu with these options does with a choice.
  const pickModel = VR.pickModel = choose => v => {
    if (v.startsWith("all:")) { S.allOf[v.slice(4)] = true; return VR.set({}); }
    const m = S.models.find(x => idOf(x) === v);
    if (m) choose({ providerID: m.providerID, id: m.id });
  };
  // The pictures that go with the message. It is always there, so that the text under it keeps the caret.
  const strip = (key, pics, blind, now, runs, off) => h("div", { class: "strip" }, off && h("div", { class: "row wrap off" }, h("p", { class: "note grow" }, off.text),
      h("button", { class: "btn small", onclick: () => VR.set({ menu: "model" }) }, "Choose another model"), off.go && h("button", { class: "btn small primary", onclick: () => off.go === "Start" ? VR.gpuAction("start") : VR.openSetup() }, off.go)), runs && h("p", { class: "note" }, runs), pics.map((p, i) => h("div", { class: "pic" }, VR.still(p.uri, "div", {}, () => h("img", { src: p.uri, alt: p.name })), h("button", { "aria-label": "Remove " + p.name, title: "Remove", onclick: () => { S.pics[key] = pics.filter((_, n) => n !== i); VR.set({}); } }, I("x", 11)))),
    blind && h("p", { class: "err" }, blind + " can't read pictures. Choose a model that can, or remove them."),
    !blind && now && h("p", { class: "note" }, now + " answers until your GPU is ready, and can't read pictures."));
  // What "@", "/" or "#" offers, over the box: files, skills or pull requests.
  function files(key) {
    const at = S.at;
    if (!at || at.key !== key || !(at.list.length || at.none)) return null;
    if (at.none && at.none !== "skills") return h("div", { class: "files" }, h("p", { class: "none" }, at.none === "wait" ? [h("span", { class: "spin" }), "Looking"] : at.none));
    if (at.kind === "pull") return h("div", { class: "files many", role: "listbox", "aria-label": "Pull requests", "data-scroll": "pulls" }, at.list.map((p, i) => h("button", { role: "option", tabindex: -1, "aria-selected": String(i === at.on), "aria-label": `${VR.prSays(p)}: ${p.title}`, class: i === at.on ? "on" : "", title: `${VR.prSays(p)}\n${p.title}\n${p.branch}`, onclick: () => VR.pickFile(key, p) },
      h("span", { class: "pr " + VR.prKind(p) }, I(VR.prIcon(p), 14)), h("span", { class: "num faint" }, "#" + p.n), h("span", { class: "title cut" }, p.title))));
    if (at.kind === "skill") return h("div", { class: "files many", role: "listbox", "aria-label": "Skills" }, at.none ? h("button", { onclick: () => VR.openSkills() }, I("plus", 14), h("span", { class: "grow" }, "No skills yet. Add one"))
      : at.list.map((s, i) => h("button", { role: "option", tabindex: -1, "aria-selected": String(i === at.on), class: i === at.on ? "on" : "", title: s.description, onclick: () => VR.pickFile(key, s) }, I("skill", 14), h("span", { class: "cut" }, s.id), h("span", { class: "grow cut faint" }, s.description))));
    return h("div", { class: "files", role: "listbox", "aria-label": "Files" }, at.list.map((f, i) => { const parts = f.path.replace(/[\\/]+$/, "").split(/[\\/]/), name = parts.pop(); return h("button", { role: "option", tabindex: -1, "aria-selected": String(i === at.on), class: i === at.on ? "on" : "", title: f.path, onclick: () => VR.pickFile(key, f) }, I(f.type === "directory" ? "folder" : "file", 14), h("span", { class: "cut" }, name), h("span", { class: "grow cut faint" }, parts.join("/"))); }));
  }
  function box(t, key, placeholder, onSend, under) {
    const model = t ? t.model || S.defaultModel : VR.newModel(), effort = t ? (t.model && t.model.variant) || "default" : S.prefs.effort, access = t ? VR.accessOf(t.permissions) : S.prefs.access;
    return [writing(t, key, placeholder, onSend), h("div", { class: "under" }, VR.effortMenu(model, effort, v => VR.setEffort(t, v)), VR.accessMenu(true, access, v => VR.setAccess(t, v)), under)];
  }
  // The box itself. It alone is drawn again while the person types, so nothing else may show what is in it,
  // but the agent's question.
  function writing(t, key, placeholder, onSend) {
    const hint = !S.drafts[key] && !(S.pics[key] || []).length && VR.hintNow(S, t); // gray in the empty box; Tab writes it
    const take = () => { S.drafts[key] = hint; VR.set({}); requestAnimationFrame(() => { const el = document.querySelector(`[data-key="box-${CSS.escape(key)}"]`); if (el) { el.focus(); el.setSelectionRange(hint.length, hint.length); } }); };
    const queues = t && t.running && !VR.byAgy(t) && !(t.asks.length && t.asks[0].action === "form"); // what is written then is the answer
    const value = S.drafts[key] || "", agent = t ? t.agent || "build" : S.newAgent, model = t ? t.model || S.defaultModel : VR.newModel(), who = VR.answers(S, model);
    const pics = S.pics[key] || [], command = VR.commandOf(value), runs = command != null, off = runs ? null : VR.notStarted(S, model), cant = t ? VR.byAgy(t) : VR.agyModel(model), blind = !runs && pics.length && model && S.models.length && !VR.seesPictures(S, model) ? who.text : null, ready = (runs ? command && !cant : value.trim() || pics.length) && onSend && !blind && !off;
    const where = t && (VR.within(VR.dirOf(t), S.info && S.info.copies) ? "this task's copy of " : "") + VR.base(VR.projectOf(S, t) || VR.dirOf(t)), far = VR.hostNow(S);
    const note = !runs ? null : cant ? "Antigravity's tasks can't take commands. Use the terminal." : t ? `A command. It runs in ${where}${far ? ", on " + far.name : ""}, and the agent sees what it says with your next message.` : "A command. It starts a task and runs there.";
    const go = async now => {
      const text = (S.drafts[key] || "").trim(), mine = S.pics[key] || [], picked = S.picked[key], command = VR.commandOf(S.drafts[key]), skills = VR.skillsOf(), pulls = VR.pullsOf();
      if (!onSend || (command != null ? !command || cant : !(text || mine.length) || blind || off)) return;
      S.toEnd = true;
      if (command) { // what goes with a message stays for the next one
        S.drafts[key] = ""; S.at = null; VR.set({});
        try { await onSend(text, { command }); } catch { S.drafts[key] ||= text; }
        return VR.set({});
      }
      S.drafts[key] = ""; S.pics[key] = []; S.picked[key] = null; S.at = null; // at once: a second Enter must not send it twice
      VR.set({});
      try { await onSend(text, { pics: mine, paths: VR.mentions(text, Object.keys(picked || {})), skills: VR.skillsIn(text, skills), pulls: VR.pullsIn(text, pulls), now }); }
      catch { if (!S.drafts[key]) { S.drafts[key] = text; S.picked[key] = picked; } if (!(S.pics[key] || []).length) S.pics[key] = mine; } // the caller shows the error; the message comes back
      VR.set({});
    };
    const look = el => VR.lookFor(key, el);
    return h("div", { class: "box" + (runs ? " runs" : "") + (hint ? " hints" : "") }, strip(key, pics, blind, !runs && pics.length > 0 && who.blind ? who.now : null, note, off),
      h("textarea", { rows: 1, "data-key": "box-" + key, "aria-label": "Message", placeholder: hint || placeholder, title: hint ? "Tab writes: " + hint : null, value,
        oninput: e => { S.drafts[key] = e.target.value; look(e.target); if (t && t.asks.length) VR.set({}); else VR.redraw(e.target.closest(".box"), () => writing(t, key, placeholder, onSend)); },
        onclick: e => look(e.currentTarget),
        onpaste: e => { const c = e.clipboardData, all = [...c.files]; if (all.length && !c.types.includes("text/plain")) { e.preventDefault(); VR.addPictures(key, all); } },
        onkeydown: e => {
          if (e.isComposing) return;
          if (S.at && S.at.key === key && S.at.list.length) {
            const n = S.at.list.length, step = { ArrowDown: 1, ArrowUp: -1 }[e.key];
            if (step) { e.preventDefault(); VR.set({ at: { ...S.at, on: (S.at.on + step + n) % n } }); return requestAnimationFrame(() => requestAnimationFrame(() => document.querySelector(".files .on")?.scrollIntoView({ block: "nearest" }))); }
            if (e.key === "Enter" || e.key === "Tab") { e.preventDefault(); return VR.pickFile(key, S.at.list[S.at.on]); }
            if (e.key === "Escape") { e.stopPropagation(); return VR.set({ at: null }); }
          }
          if (hint && e.key === "Tab" && !e.shiftKey && !VR.mod(e) && !e.altKey && !e.currentTarget.value) { e.preventDefault(); return take(); }
          if (/^(Arrow(Left|Right)|Home|End)$/.test(e.key)) { const el = e.currentTarget; requestAnimationFrame(() => look(el)); }
          if (e.key === "Enter" && !e.shiftKey) { e.preventDefault(); go(VR.mod(e)); }
        } }),
      hint && h("button", { class: "tab-key", tabindex: -1, title: "Write this", "aria-label": "Write: " + hint, onclick: take }, "Tab"),
      h("div", { class: "tools-row" },
        VR.seg("Mode", [["build", "Build"], ["plan", "Plan"]], agent, v => VR.setAgent(t, v)), h("span", { class: "grow" }),
        VR.menu({ key: "model", label: "Model", title: who.why, who: true, text: who.text, aside: who.now && who.now + " for now", logo: who.logo, value: idOf(model),
          options: modelOptions(model, t ? VR.byAgy(t) : null), note: t && S.models.some(m => VR.agyModel(m) !== VR.byAgy(t)) && (VR.byAgy(t) ? "Antigravity runs this task. Other models need a new one." : "The models of your Google account need a new task."), pick: pickModel(m => VR.setModel(t, m)) }),
        t && t.running && !t.asks.length && !value.trim() && !pics.length ? h("button", { class: "send", "aria-label": "Stop", title: "Stop the agent", onclick: () => VR.stopTask(t) }, I("stop", 16))
          : h("button", { class: "send", "aria-label": runs ? "Run" : "Send", title: runs ? "Run the command (Enter)" : queues ? `Send for after its work (Enter), or steer it now (${VR.keyName("Enter")})` : "Send (Enter)", disabled: !ready, onclick: () => go() }, I("arrow-up", 16))), files(key));
  }
  // A picture dropped anywhere on the conversation goes into its box.
  const drop = key => e => { const all = [...e.dataTransfer.files]; if (all.length) { e.preventDefault(); VR.addPictures(key, all); } };
  // How full the model's memory is, and the way to make room.
  function room(t) {
    const c = VR.contextOf(S, t), pc = c && Math.round(100 * c.share);
    return c && VR.menu({ key: "context", label: "Context", title: `The conversation fills ${pc}% of what the model can hold`, bare: true, ring: c.share, text: pc + "%", value: null,
      options: VR.byAgy(t) ? [] : [{ id: "compact", name: "Compact the conversation", sub: "The agent sums it up and goes on from the summary", disabled: t.running || !!t.compacting }], pick: () => VR.compact(t),
      note: `${VR.tokens(c.used)} of ${VR.tokens(c.limit)} tokens.${VR.byAgy(t) ? "" : " When it is nearly full, opencode does this by itself."}` });
  }

  // ---- the right panel
  const patches = new Map(); // read once: the panel is drawn with every word of the agent
  const parsed = patch => { let l = patches.get(patch); if (!l) { if (patches.size > 200) patches.clear(); patches.set(patch, l = VR.parsePatch(patch)); } return l; };
  // A comment on a line of the changes. It goes to the agent as a message.
  function remark(r) {
    const close = () => { S.drafts.remark = ""; VR.set({ remark: null }); };
    const send = async () => {
      const text = (S.drafts.remark || "").trim(), t = S.tasks[S.open];
      if (!text || !t) return;
      close();
      try { await VR.sendPrompt(t, VR.remarkText(r, text)); } catch { S.drafts.remark = text; VR.set({ remark: r }); }
    };
    return h("div", { class: "remark" }, h("textarea", { class: "field", rows: 2, "data-key": "remark", "aria-label": `Comment on line ${r.line}`, placeholder: "What should change here?", value: S.drafts.remark || "", oninput: e => { S.drafts.remark = e.target.value; },
      onkeydown: e => { if (e.isComposing) return; if (e.key === "Enter" && !e.shiftKey) { e.preventDefault(); send(); } else if (e.key === "Escape") { e.stopPropagation(); close(); } } }),
    h("div", { class: "row" }, h("button", { class: "btn small plain", onclick: close }, "Cancel"), h("button", { class: "btn small primary", onclick: send }, "Send to the agent")));
  }
  function changes() {
    if (!S.changes.length) return h("p", { class: "note", style: "padding:10px 18px" }, "No changes yet.");
    return S.changes.map(f => {
      const shut = !!S.closed[f.file], l = shut ? [] : parsed(f.patch), mine = S.remark && S.remark.file === f.file ? S.remark : null, at = f.file.split("/");
      return [h("button", { class: "file", "aria-expanded": String(!shut), title: f.file, onclick: () => VR.set({ closed: { ...S.closed, [f.file]: !shut } }) },
        h("span", { class: "faint" }, I(shut ? "chevron-right" : "chevron-down", 13)), h("span", { class: "grow cut" }, at.pop(), h("span", { class: "faint" }, "  " + at.join("/"))), VR.delta(f.additions || 0, f.deletions || 0)),
        !shut && (l.length ? VR.still(f.patch + "\0" + (mine ? mine.side + mine.line : ""), "div", { class: "diff" }, () => rows(l, VR.langOf(f.file), x => VR.remarkOn({ file: f.file, side: x.k, line: x.k === "-" ? x.old : x.now, code: x.text }), x => mine && x.k === mine.side && (x.k === "-" ? x.old : x.now) === mine.line && remark(mine))) : h("p", { class: "note", style: "padding:0 18px 10px" }, f.additions || f.deletions ? "Too large to show." : "No lines to show.")), !shut && more(l.length)];
    });
  }
  const note = text => h("p", { class: "note", style: "padding:10px 18px" }, text);
  // The switches that have the app look after a pull request, and how it stands.
  function watching(t, p) {
    if (!S.watches) return null;
    const w = VR.watchOf(S, t), mine = w && w.n === p.n, busy = S.busy === "watch";
    const row = (name, sub, on, fn) => h("div", { class: "row" }, h("div", { class: "grow" }, name, h("div", { class: "sub" }, sub)), VR.switch(name, on, busy ? null : fn));
    const asks = VR.accessOf(t.permissions) !== "full";
    return h("div", { class: "watch" },
      row("Watch this pull request", "The agent fixes failed checks and conflicts, and works on what reviewers write", mine, () => VR.watchPull(t, p, !mine, false)),
      mine && row("Merge when it's ready", "Once every check passed and no review is missing", w.merge, () => VR.watchPull(t, p, true, !w.merge)),
      mine && h("div", { class: "row at " + w.state, role: "status" }, I(w.state === "stuck" || w.state === "asks" ? "alert" : "eye", 14), h("span", { class: "grow" }, w.note),
        w.state === "stuck" && h("button", { class: "btn small", disabled: busy, onclick: () => VR.watchPull(t, p, true, w.merge) }, "Try again")),
      mine && h("p", { class: "sub" }, "It goes on when you close the window, as long as this computer is on." + (asks ? " The agent asks before it runs commands; with Full access it works by itself." : "")));
  }
  function pull(t) {
    const p = VR.branchPull(S, t), gh = S.github, project = VR.projectOf(S, t);
    if (p) return h("div", { class: "pad" }, h("div", {}, VR.prState(p), h("h2", {}, p.title), h("div", { class: "faint pr-at" }, h("button", { class: "quiet", title: "Open on GitHub", onclick: () => VR.openPage(p.url) }, "#" + p.n), VR.copyLink(p), `${p.branch} into ${p.into}`)), VR.checksBox(p),
      p.state === "open" && h("div", { class: "row" }, ready(p) || VR.mergeButton(p), h("span", { class: "faint" }, p.review)), p.state === "open" && watching(t, p),
      VR.editing(p) ? VR.pullEditor(p) : VR.pullText(p, "muted"));
    if (!gh) return note("Asking GitHub…");
    if (gh.problem) return [note(gh.problem), h("div", { style: "padding:0 8px" }, VR.githubFix(gh))];
    if (!gh.repos.some(r => VR.sameFolder(r.folder, project))) return note("This project isn't on GitHub.");
    if (!S.changes.length) return note("There is nothing to put in a pull request yet.");
    const k = "pr-" + t.id, bk = "prb-" + t.id, issue = t.metadata && t.metadata.vramless && t.metadata.vramless.issue, n = issue && issue.split("/").pop();
    S.drafts[k] ??= VR.titleOf(t); S.drafts[bk] ??= n ? `Closes #${n}.` : "";
    const g = S.gits[VR.dirOf(t)] || {}, busy = S.busy === "pull", own = g.branch && g.branch !== g.default;
    return h("div", { class: "pad" },
      h("label", {}, "Title", h("input", { class: "field", "data-key": k, value: S.drafts[k], oninput: e => { S.drafts[k] = e.target.value; } })),
      h("label", {}, "Description", h("textarea", { class: "field", rows: 4, "data-key": bk, value: S.drafts[bk], oninput: e => { S.drafts[bk] = e.target.value; } })),
      h("div", { class: "row" }, h("button", { class: "btn primary", disabled: busy || t.running, title: t.running ? "The agent is still working" : "Commits the changes, pushes the branch and opens the pull request", onclick: () => VR.createPull(t, S.drafts[k].trim() || VR.titleOf(t), S.drafts[bk]) }, busy ? "Creating" : "Create pull request"),
        h("span", { class: "faint cut" }, own ? `${g.branch} into ${g.default || "main"}` : "On a new branch")));
  }

  // Whether the message box holds the answer to a question now.
  const writes = t => { const req = t.asks[0]; if (!req || req.action !== "form") return false; const a = VR.answering(req), f = VR.fieldsOf(req, a.values)[a.at]; return !!f && VR.canWrite(f); };

  VR.views.task = () => {
    const t = S.tasks[S.open], branch = VR.branchOf(S, t), cost = VR.costOf(t), u = S.usage && S.usage.tasks[t.id];
    const tab = (id, name) => h("button", { class: "tab" + (S.panel === id ? " on" : ""), "aria-pressed": String(S.panel === id), onclick: () => VR.set({ panel: id, sub: null, confirm: null }) }, name);
    return {
      project: VR.base(VR.projectOf(S, t) || VR.dirOf(t)), title: VR.titleOf(t), mark: VR.prMark(VR.pullOf(S, t)),
      toggle: [VR.statusOf(t) === "idle" && (VR.isSettled(S, t) ? VR.iconBtn("undo", "Take this task up again", () => VR.settle(t, false)) : VR.iconBtn("check", "Settle this task", () => VR.settle(t, true))),
        VR.iconBtn("panel-right", S.panel ? "Hide the panel" : "Show the changes", () => VR.set({ panel: S.panel ? null : "changes", sub: null }), !!S.panel)],
      body: h("div", { class: "chat", ondrop: drop(t.id) }, glance(t), flow(t), h("div", { class: "dock" }, limit(t), ask(t),
        box(t, t.id, writes(t) ? "Write your own answer" : "Ask for a change", (v, more) => VR.writeAnswer(t, v, more), [
          room(t),
          S.panel && branch && h("span", {}, I("git-branch", 13), h("span", { class: "cut", title: branch }, branch)), h("span", { class: "grow" }),
          h("button", { class: "num", title: u ? `${Math.round(u.minutes)} min of GPU` + (u.frontier == null ? "" : ` and ${VR.usd(u.frontier)} of frontier tokens`) : "What this task cost", onclick: () => VR.openUsage() }, cost == null ? "Usage" : VR.usd(cost))]))),
      panel: S.panel && h("aside", { class: "panel", style: `--wide:${VR.panelWide(S)}px`, "aria-label": "Changes, pull request and subagents" }, h("div", { class: "grip", role: "separator", tabindex: 0, "aria-orientation": "vertical", "aria-label": "Width of the panel", title: "Drag to change the width. Double-click to reset it" }), h("div", { class: "tabs" }, tab("changes", "Changes"), tab("pr", "Pull request"), (S.panel === "agents" || VR.agentsOf(S, t).length > 0) && tab("agents", "Subagents"), h("span", { class: "grow" }),
        S.panel === "changes" && S.changes.length > 0 && h("span", { style: "padding-right:8px" }, VR.delta(...total(S.changes))), VR.iconBtn("x", "Close", () => VR.set({ panel: null, sub: null }))),
        S.panel === "agents" ? agentsPanel(t) : h("div", { class: "in", "data-scroll": "panel-" + S.panel }, S.panel === "pr" ? pull(t) : changes()))
    };
  };

  // A new task on its way, drawn as the task it becomes: what is typed meanwhile goes along.
  const sending = t => ({ project: VR.base(t.folder), title: "New task",
    body: h("div", { class: "chat", ondrop: drop("next") }, h("aside", { class: "glance none" }), flow(t), h("div", { class: "dock" }, ask(t), box(null, "next", "Ask for a change", null, [h("span", { class: "grow" })]))) });

  // Where a new task can go: the projects of this computer, and of the others that are there.
  const places = home => {
    const all = VR.machines(S), mine = c => S.projects.map(x => ({ id: x, name: VR.base(x), sub: VR.shortPath(x, home), group: c && c.name }));
    if (!all.length) return mine();
    return all.flatMap(c => c.shown ? mine(c) : ((S.others[c.id] || {}).projects || []).map(x => ({ id: "at|" + c.id + "|" + x, name: VR.base(x), sub: VR.shortPath(x, S.others[c.id].home), group: c.name })));
  };
  const pickPlace = id => {
    const [at, computer, ...path] = id.split("|");
    if (at !== "at" || S.projects.includes(id)) return VR.openNew(id);
    VR.goTo(computer, { project: path.join("|"), carry: { text: S.drafts.new || "", pics: S.pics.new || [] } }); // what is written goes along
  };

  VR.views.new = () => {
    if (S.sending) return sending(S.sending);
    // The box is where a task has it, so that it does not move down when the task begins.
    const page = (over, dock) => ({ title: "New task", body: h("div", { class: "chat", ondrop: drop("new") }, h("div", { class: "first", "data-scroll": "new" }, h("div", {}, h("h1", {}, "What should we work on?"), over)), dock && h("div", { class: "dock" }, dock)) });
    if (!S.projects.length) return page(h("div", { class: "row middle" }, h("button", { class: "btn primary", disabled: S.picking, onclick: () => VR.pickProject() }, S.picking && h("span", { class: "spin" }), "Add a project")));
    const folder = S.project || S.projects[0], home = S.info && S.info.home, gh = S.github;
    const issues = ((gh && !gh.problem && gh.issues) || []).filter(i => !VR.taskOfIssue(S, i)).slice(0, 3);
    return page(
      issues.length > 0 && h("section", {}, h("p", { class: "faint" }, "Start from an issue, or describe a change below"), h("div", { class: "list" }, issues.map(i => h("button", { class: "pick", disabled: S.busy === "issue", onclick: () => VR.fromIssue(i) }, I("issue", 14), h("span", { class: "grow cut" }, i.title), h("span", { class: "faint" }, `${i.repo.split("/")[1]} #${i.n}`))))),
      [VR.needsOpencode(), S.newError && h("p", { class: "err" }, S.newError), box(null, "new", "Describe a change or a bug", (v, more) => VR.sendNewTask(v, folder, null, more), [
        h("span", { class: "grow" }), VR.menu({ key: "project", label: "Project", icon: "folder", bare: true, value: folder, options: places(home), pick: pickPlace })])]);
  };
})();
