// Settings.
(() => {
  const S = VR.state, h = VR.h;
  const line = (name, sub, control) => h("div", { class: "kv" }, h("div", { class: "grow" }, name, sub && h("div", { class: "sub" }, sub)), control);
  const sect = (name, ...rows) => h("section", { class: "sect" }, h("div", { class: "row" }, h("h2", {}, name)), h("div", { class: "list" }, rows));

  // The menus that are here and elsewhere: a task's own, or what new tasks start with.
  VR.effortMenu = (model, value, pick) => {
    const efforts = VR.effortsOf(S.models, model);
    if (efforts && !efforts.length) return h("span", { class: "fixed", title: "This model has no effort setting: it always thinks as much as it does by itself" }, VR.icon("gauge", 14), "Fixed effort");
    if (!efforts) return null; // the models are on their way
    const f = S.setup && VR.frontierOf(S.setup, S.setup.fallback);
    const meanwhile = VR.ownModel(S.setup, model) && f && (S.gpu || {}).state !== "ready" && f.efforts && !f.efforts.length;
    return VR.menu({ key: "effort", label: "Effort", icon: "gauge", bare: true, value: efforts.some(e => e.id === value) ? value : "default", options: efforts, pick,
      text: VR.effortText(efforts, value), note: meanwhile && `${f.name} answers until your GPU is ready, and its effort is fixed.` });
  };
  VR.accessMenu = (bare, value, pick) => VR.menu({ key: bare ? "access" : "access-set", label: "Permissions", icon: bare && "shield", bare, value, text: value ? null : "opencode's own rules", options: VR.ACCESS, pick });

  const leave = () => line("Work without a GPU", "Your own hardware or an AI account answers instead", h("button", { class: "btn", onclick: () => VR.openDialog("noGpu", { stays: true }) }, "Use no GPU"));
  const drop = s => s.deployed && !s.team && line("Delete from AWS", "Everything Vramless made in your account", h("button", { class: "btn plain", onclick: () => VR.openDialog("remove") }, "Delete"));
  function gpuRows(s) {
    if (!s) return [line(S.setupError || "Reading your setup…")];
    if (S.prefs.no_gpu) {
      const now = VR.otherNow(S), waits = s.configured && (s.team || s.gpu && s.deployed);
      return [line("No GPU", now.name === "No GPU" ? now.sub : `${now.name} answers new tasks`, !waits && h("button", { class: "btn", disabled: (S.gpu || {}).state === "stopping", onclick: () => VR.openSetup() }, "Set up a GPU")),
        waits && line(VR.placeName(s), s.team ? "Your team's GPU, which waits for you" : "Still set up in AWS, which bills its storage", h("button", { class: "btn", onclick: () => VR.backToGpu().then(() => VR.toast("Your GPU answers new tasks again"), e => VR.toast(e.message)) }, "Use it again")), drop(s)];
    }
    const m = s.models.find(x => x.id === s.model), tier = m && s.tiers.find(t => t.id === m.tier), r = s.regions.find(x => x.id === s.region);
    if (s.team) {
      const t = VR.teamNow(S), at = s.own && VR.placeName({ ...s, ...s.own });
      return [line(`Your team's GPU in ${r ? r.city : s.region}`, m && `${m.family} on ${tier.gpu}. ` + (t ? VR.whoIsOn(t) : "")),
        t && line("Your context", "What you reserve on the team's GPU", VR.menu({ key: "team-context", label: "Your context", value: t.context, options: VR.contexts(t), pick: v => VR.saveTeam({ context: v }) })),
        line("Your own GPU", at ? `${at}. Moving to it leaves your place to your teammates` : "A GPU that only you use", h("button", { class: "btn", onclick: () => VR.openSetup("own") }, at ? "Use it" : "Set up")), leave()];
    }
    const join = VR.teamToJoin(S, s.canada), team = join && line(join.member ? "Your team" : "Your AWS account has a team", `${join.name} in ${join.city}. Its GPU is ${join.on ? "on" : "off"}. ${VR.whoIsOn(join)}`, h("button", { class: "btn primary", onclick: () => VR.openSetup("team") }, join.member ? "Use it" : "Join"));
    if (!s.gpu || !s.configured) return [team, line("No GPU", s.gpu ? "Choose one to start" : "A frontier model answers everything", h("button", { class: "btn", onclick: VR.openSetup }, "Add a GPU"))];
    const times = [5, 15, 30, 60];
    if (!times.includes(s.idle)) times.push(s.idle);
    return [team, line(tier && r ? `${tier.name} in ${r.city}` : s.model, m && `${m.family}, ${m.context} context`, h("button", { class: "btn", onclick: VR.openSetup }, "Change")),
      line("Turn off after", "Without a request", VR.menu({ key: "idle", label: "Turn off after", value: s.idle, options: times.sort((a, b) => a - b).map(n => ({ id: n, name: n + " minutes" })), pick: v => VR.saveSetup({ idle: v }) })),
      leave(), drop(s)];
  }
  function limitRows(p) {
    const limits = [0, 2, 5, 10, 20, 50, 100];
    if (!limits.includes(p.limit)) limits.push(p.limit);
    return [line("Daily limit", "For your GPU and frontier models, by UTC day. Watched while the app is open", VR.menu({ key: "limit", label: "Daily limit", value: p.limit, options: limits.sort((a, b) => a - b).map(n => ({ id: n, name: n ? VR.usd(n) : "No limit" })), pick: v => VR.setPref({ limit: v }) })),
      p.limit > 0 && line("At the limit", p.limit_stop ? "The GPU and the tasks on your AWS bill stop, until you choose to go on" : "You get a notification, and everything goes on", VR.menu({ key: "atlimit", label: "At the limit", value: p.limit_stop, options: [{ id: false, name: "Warn me" }, { id: true, name: "Stop" }], pick: v => VR.setPref({ limit_stop: v }) }))];
  }
  function awsRows(a, p) {
    const how = { console: "Signed in with AWS", company: "Signed in through your company", other: "Credentials on this computer" };
    const names = (a && a.profiles) || [];
    return [line(!a ? "Account" : a.account ? "Account ········" + a.account : "Not connected", !a ? "Asking AWS…" : S.prefs.no_gpu && !a.account ? "Only a GPU in AWS needs it" : a.problem || how[a.style] || "Credentials on this computer",
      a && h("button", { class: "btn" + (a.account || S.prefs.no_gpu ? "" : " primary"), onclick: () => VR.openConnect() }, a.account ? "Change" : "Connect")),
    names.length > 1 && line("Profile", "From the AWS command line's settings", VR.menu({ key: "profile", label: "AWS profile", value: a.profile, options: names.map(n => ({ id: n, name: n })), pick: VR.setProfile }))];
  }
  // The programs the app works with, and what is missing.
  function programRows() {
    const oc = VR.program("opencode"), git = VR.program("git"), gh = S.github;
    const busy = p => h("span", { class: "row faint" }, h("span", { class: "spin" }), p.state === "installing" ? "Installing" : "Starting");
    const install = (p, name) => p.state === "installing" || p.state === "starting" ? busy(p) : h("button", { class: "btn", onclick: () => name === "opencode" ? VR.openDialog("opencode") : VR.installProgram(name) }, p.state === "failed" ? "Fix" : "Install");
    return [oc && line("opencode", oc.state === "ready" ? `Version ${oc.version}, runs your tasks` : oc.state === "failed" ? "It didn't start" : "Runs your tasks", oc.state !== "ready" && install(oc, "opencode")),
      line("GitHub", gh && !gh.sign_in ? gh.problem || "Connected" : "For pull requests and issues", gh && gh.sign_in && h("button", { class: "btn", onclick: VR.connectGitHub }, "Connect")),
      git && git.state !== "ready" && line("git", git.error || "For branches, and a separate copy for each task", install(git, "git"))];
  }
  function frontierRows(s) {
    if (!s || !s.configured || S.prefs.no_gpu) return null;
    const help = VR.helpOf(s), provider = s.providers.find(p => p.id === s.provider);
    const f = VR.frontierOf(s, s.fallback !== "off" ? s.fallback : s.hybrid), id = f ? f.id : s.default_frontier;
    return sect("Frontier model",
      line("Model", VR.frontierNote(s), VR.frontierMenu(s, VR.saveSetup)),
      s.gpu && help !== "none" && line("What it does", VR.HELP.find(x => x.id === help).sub, VR.helpMenu(s, id, VR.saveSetup)),
      help !== "none" && !s.canada && !s.team && line("Runs on", provider && provider.line, VR.menu({ key: "provider", label: "Runs on", value: s.provider, options: s.providers.map(p => ({ id: p.id, name: p.name, sub: p.line })), pick: v => VR.saveSetup({ provider: v }) })));
  }

  // Shown when there is something to free.
  function copiesRow() {
    const c = VR.spareCopies(S), n = c.dirs.length;
    return n > 0 && line("Copies of settled tasks", `${n === 1 ? "1 copy takes" : n + " copies take"} ${VR.size(c.bytes)}. Branches stay, and a task you take up again gets its copy back. Files git ignores in them are deleted`,
      h("button", { class: "btn", disabled: S.busy === "copies", onclick: VR.freeCopies }, S.busy === "copies" ? "Removing…" : "Remove"));
  }

  // What else goes with a GPU that is deleted from AWS. put changes the dialog d.
  VR.alsoDelete = (d, put) => h("div", { class: "list" },
    line("Delete the model's files too", d.weights ? "They are downloaded again next time" : "AWS bills their storage while they stay", VR.switch("Delete the model's files too", !!d.weights, () => put({ weights: !d.weights }))),
    line("Save my GPU settings", d.save ? "The model, the region and the rest are chosen already next time" : "You choose a GPU from the start next time", VR.switch("Save my GPU settings", !!d.save, () => put({ save: !d.save }))));

  // ---- working without a GPU: who answers instead, and what happens to the one in AWS
  VR.dialogs.noGpu = d => {
    const s = S.setup, say = text => h("p", { class: "muted" }, text), cancel = h("button", { class: "btn plain", onclick: () => VR.closeDialog() }, "Cancel"), wrong = d.error && h("p", { class: "err" }, d.error);
    const put = more => VR.set({ dialog: S.dialog && { ...S.dialog, ...more } });
    const frontier = !s.team && !s.canada && h("p", { class: "or" }, h("button", { class: "link", disabled: d.busy, onclick: () => { VR.closeDialog(); VR.saveSetup({ gpu: false, hybrid: "off", fallback: s.fallback === "off" ? s.default_frontier : s.fallback }); } }, "Use only a frontier model in AWS, billed by use"));
    if (!VR.hasOther(S) && !d.busy) return { title: "Choose what answers instead", body: [say("Your tasks need a model. Connect one that you have, and your GPU can go."),
      h("div", { class: "list" }, VR.localRow(), VR.accountRows()),
      frontier, wrong], actions: cancel };
    const on = ["ready", "starting"].includes((S.gpu || {}).state), then = VR.otherNow({ ...S, models: VR.withoutGpu(S.models), prefs: { ...S.prefs, no_gpu: true } });
    const card = (drop, name, sub) => h("button", { class: "way" + (!!d.drop === drop ? " on" : ""), role: "radio", "aria-checked": String(!!d.drop === drop), disabled: d.busy, onclick: () => put({ drop, error: null }) }, h("b", {}, name), h("span", { class: "muted" }, sub));
    const go = async () => {
      put({ busy: true, error: null });
      try {
        if (d.drop) await VR.api.removeSetup(!!d.weights, !d.save);
        await VR.leaveGpu();
      } catch (e) { if (!VR.connects(e, () => { VR.openSettings(); VR.openDialog("noGpu", { ...d, under: null, busy: true }); go(); })) put({ busy: false, error: e.message }); return; } // signed in, it goes on: they have said yes
      VR.closeDialog("noGpu");
      VR.toast(d.drop ? "Deleting it from AWS" : "Your tasks work without a GPU now");
      if (on && !d.drop) await VR.gpuAction("stop"); else VR.refreshGpu();
    };
    return { title: "Work without a GPU?", body: [say(`${then.name === "No GPU" ? "Your AI account" : then.name} answers your tasks from now on.` + (s.team ? " Your place on the team's GPU goes to your teammates." : on ? " Your GPU turns off." : "")),
      s.deployed && !s.team && h("div", { class: "ways", role: "radiogroup", "aria-label": "Your setup in AWS" },
        card(false, "Keep the setup in AWS", "You can go back to your GPU at any time. AWS bills the storage of the model's files."),
        card(true, "Delete it from AWS", "Everything Vramless made in your account. A GPU later starts from zero.")),
      d.drop && VR.alsoDelete(d, put),
      !d.drop && s.deployed && (S.gpu || {}).sign_in && h("p", { class: "note" }, `You're signed out of AWS, so Vramless can't turn your GPU off. If it's on, it turns itself off after ${s.idle} minutes without a request.`), !d.drop && frontier, wrong],
    actions: [cancel, h("button", { class: "btn " + (d.drop ? "danger" : "primary"), disabled: d.busy, onclick: go }, d.busy ? "One moment" : d.drop ? "Delete and use no GPU" : "Use no GPU")] };
  };

  // ---- everything that Vramless made, in AWS and here (D79)
  VR.dialogs.erase = d => {
    const s = S.setup || {}, busy = Object.values(S.tasks).some(t => t.running), others = s.team ? (VR.teamNow(S) || {}).others : [];
    const say = (...text) => h("p", { class: "muted", style: "margin-top:10px" }, text), put = more => VR.set({ dialog: S.dialog && { ...S.dialog, ...more } });
    const go = async () => {
      put({ busy: true, error: null });
      try { await VR.api.erase(); } catch (e) { if (!VR.connects(e, () => { VR.openSettings(); VR.openDialog("erase"); })) { VR.refreshGpu(); put({ busy: false, error: e.message }); } return; }
      location.reload(); // nothing of before is left on the page
    };
    return { title: "Are you sure you want to delete everything?", body: [
      s.configured && say(h("b", {}, "In AWS: "), !s.team ? "your GPU and everything else Vramless made, with the model's files."
        : !others ? "your team's GPU and the model's files, unless someone else has joined the team. Then it stays for them, and you leave."
        : others.length ? `${others.length === 1 ? others[0] + " is" : others.length + " others are"} in your team too, so its GPU stays for them. You leave the team.` : "your team's GPU and the model's files. Nobody else has joined it.",
        s.team && s.own && " Your own GPU is deleted."),
      say(h("b", {}, "On this computer: "), "your settings, your list of projects, your usage and the computers you paired."),
      say("Your code, your conversations and the accounts you signed in to stay."),
      h("p", { class: "note" }, d.busy ? "Deleting. Keep Vramless open: AWS takes a few minutes." : busy ? "A task is working. Stop it first, or wait until it's done." : "This can't be undone."), d.error && h("p", { class: "err" }, d.error)],
    actions: [h("button", { class: "btn plain", disabled: d.busy, onclick: () => VR.closeDialog() }, "No"), h("button", { class: "btn danger", disabled: d.busy || busy, onclick: go }, d.busy && h("span", { class: "spin" }), d.busy ? "Deleting" : "Yes, delete everything")] };
  };

  VR.helperLine = () => { const at = S.prefs.helper;
    return line("Helpers", at ? "A task's model hands them well-defined work, and checks it. Ask for it with /delegate" : "Name a model to let a strong one lead and another do the work", VR.menu({ key: "helper", label: "Helpers", value: at ? at.providerID + "/" + at.id : "", text: at ? VR.modelName(at) : "None",
      options: [{ id: "", name: "None", sub: "The task's model does everything" }, ...VR.modelOptions(at, false)], pick: v => v ? VR.pickModel(m => VR.setPref({ helper: m }))(v) : VR.setPref({ helper: null }) })); };
  VR.views.settings = () => {
    const s = S.setup, a = S.account, p = S.prefs;
    return { title: VR.hostNow(S) ? "Settings of " + VR.hostNow(S).name : "Settings", body: h("div", { class: "body", "data-scroll": "settings" }, h("div", { class: "page" },
      sect("GPU", gpuRows(s)),
      frontierRows(s),
      s && s.configured && !s.team && sect("Spending", limitRows(p)),
      sect("AI accounts", VR.accountRows()),
      sect("Your own hardware", VR.localRow()),
      sect("AWS", awsRows(a, p)),
      sect("Agents",
        VR.helperLine(),
        line("Permissions", VR.accessById(p.access).sub, VR.accessMenu(false, p.access || "commands", v => VR.setAccess(null, v))),
        line("Work in a separate copy", "Each new task gets its own git worktree of the latest default branch", VR.switch("Work in a separate copy", !p.inplace, () => VR.setPref({ inplace: !p.inplace }))),
        copiesRow(),
        line("Suggest what to write next", p.suggest === "never" ? "The message box stays empty" : p.suggest === "always" ? "Tab writes it. Asks the task's model after each answer, also one that is billed by use" : "Tab writes it. Asks your GPU, your own hardware, or your Claude or ChatGPT plan",
          VR.seg("Suggest what to write next", [["free", "When free"], ["always", "Always"], ["never", "Never"]], p.suggest, v => VR.setPref({ suggest: v })))),
      sect("Other computers", VR.computerRows()),
      sect("This app", line("Notifications", "When a task finishes or needs you, and when your GPU is ready or about to turn off", VR.switch("Notifications", !p.quiet, () => VR.setPref({ quiet: !p.quiet }))),
        !VR.hostNow(S) && [line("Start over", "Go through the setup steps again. Nothing is deleted", h("button", { class: "btn", onclick: VR.startOver }, "Start over")),
          line("Delete everything", "What Vramless made in AWS, and your settings on this computer", h("button", { class: "btn danger", onclick: () => VR.openDialog("erase") }, "Delete"))]),
      S.projects.length > 0 && sect("Projects", S.projects.map(f => line(VR.base(f), VR.shortPath(f, S.info && S.info.home), h("button", { class: "btn plain", title: "The folder stays on your computer", "aria-label": "Remove " + VR.base(f) + " from the list", onclick: () => VR.removeProject(f) }, "Remove")))),
      sect("Connected", programRows()),
      sect("Your own editor", line("The vramless command", S.info && S.info.command === false ? "Use the same GPU with opencode in your editor or terminal" : "Run vramless up in a project folder: it opens opencode there, on the same GPU", S.info && S.info.command === false && h("button", { class: "btn", onclick: VR.installCommand }, "Install"))),
      h("p", { class: "note", style: "margin-top:32px" }, `Vramless ${(S.info && S.info.version) || ""}`, VR.hostNow(S) && ` on ${VR.hostNow(S).name}, ${S.hosts.version} on ${S.hosts.name}`, S.update && [". ", (({ text, does }) => h("button", { class: "link", disabled: !does, onclick: () => VR.update(does) }, text))(VR.updateRow(S.update))]))) };
  };
})();
