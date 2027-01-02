// The window can show another computer of the person's (D70): which one, the line to it, and who may
// use this one. The page always talks to its own server, which passes the calls on.
(() => {
  const S = VR.state, h = VR.h, I = VR.icon, api = VR.api, dialogs = VR.dialogs;
  const say = text => h("p", { class: "muted" }, text), note = text => h("p", { class: "note" }, text), wrong = text => text && h("p", { class: "err" }, text);
  const button = (text, fn, primary, off) => h("button", { class: "btn" + (primary ? " primary" : " plain"), disabled: off, onclick: fn }, text);
  const line = (name, sub, control) => h("div", { class: "kv" }, h("div", { class: "grow" }, name, sub && h("div", { class: "sub" }, sub)), control);
  const put = more => VR.set({ dialog: S.dialog && { ...S.dialog, ...more } });

  // ---- which computer
  const loadHosts = async look => {
    let hosts;
    try { hosts = await api.hosts(look); } catch { return; } // this server is about to be back
    if (VR.shown == null) VR.shown = hosts.active; // for as long as the page is there
    else if (VR.shown !== hosts.active) return location.reload(); // chosen in another window
    VR.set({ hosts });
    lookAtOthers();
  };
  VR.lookAtHosts = () => loadHosts(true);

  // ---- the projects and tasks of the computers that the window doesn't show (D85), each asked on its own:
  // one that is off holds up no other.
  const looks = {}, missed = {}; // by the computer's id: when it is asked again, and how often it didn't answer
  const look = async id => {
    clearTimeout(looks[id]);
    looks[id] = 1; // under way
    const listed = () => VR.machines(S).find(c => c.id === id && !c.shown);
    let v;
    try { v = { state: "connected", ...await api.others(id) }; } catch { v = { state: "connecting" }; }
    const c = listed(), was = S.others[id];
    if (!c) { delete looks[id]; if (!VR.machines(S).some(c => c.id === id)) delete S.others[id]; return; }
    missed[id] = v.state === "connecting" ? (missed[id] || 0) + 1 : 0;
    if (missed[id] !== 1 || !was) { // one answer that is missing says nothing yet
      const now = v.state === "connected" ? v : { state: v.state, projects: [], tasks: [] };
      for (const { task, what } of VR.newsFrom(was, now)) VR.tell(VR.titleOf(task), `${what} on ${c.name}`);
      S.others[id] = now;
      if (JSON.stringify(was) !== JSON.stringify(now)) VR.set({});
    }
    looks[id] = setTimeout(look, document.hidden ? 20000 : v.state === "connected" || missed[id] === 1 ? 4000 : 15000, id);
  };
  const lookAtOthers = now => { for (const c of VR.machines(S)) if (!c.shown && (!looks[c.id] || (now && looks[c.id] !== 1))) look(c.id); };
  addEventListener("focus", () => lookAtOthers(true));

  // ---- from one computer to the other. The page is loaded again, since everything on it is the other
  // one's. What the person was writing, their terminals and the sidebar outlive that, in the window's own storage.
  const STORE = "vramless";
  const store = v => { try { sessionStorage.setItem(STORE, JSON.stringify(v)); return true; } catch { return false; } };
  let kept = {}; // by computer: {drafts, pics, picked, term, shells}
  try { const v = JSON.parse(sessionStorage.getItem(STORE)); if (v) { kept = v.kept; Object.assign(S, v.page); } } catch { /* nothing is kept */ }
  sessionStorage.removeItem(STORE);
  const save = to => {
    if (VR.shown == null || !S.hosts) return true;
    kept[VR.shown] = { drafts: S.drafts, pics: S.pics, picked: S.picked, term: S.term, shells: VR.shells() };
    const others = S.read ? { ...S.others, [VR.shown]: VR.glimpses(S) } : S.others;
    const page = { folded: S.folded, side: S.side, wide: S.wide, others, hosts: to ? { ...S.hosts, active: to.id, state: "connecting" } : S.hosts, going: to ? to.what : null };
    if (store({ kept, page })) return true;
    const light = Object.fromEntries(Object.entries(kept).map(([id, k]) => [id, { ...k, pics: {} }])); // too many pictures
    if (page.going && page.going.carry) page.going = { ...page.going, carry: { ...page.going.carry, pics: [] } };
    store({ kept: light, page });
    return false;
  };
  let leaving = false;
  addEventListener("pagehide", () => { if (!leaving) save(); });
  // The computer is known: what was kept of it is there again.
  VR.unpack = () => {
    const k = kept[VR.shown];
    if (!k) return;
    Object.assign(S, { drafts: k.drafts, pics: k.pics, picked: k.picked, term: k.term });
    VR.oldShells = k.shells;
  };
  // Shows a task, a project or just the computer: what is {task, title, project}, {project}, {add} or {}.
  VR.goTo = async (id, what = {}) => {
    if (S.going) return;
    if (!S.hosts || id === S.hosts.active) return VR.arrive(what);
    const c = VR.machines(S).find(c => c.id === id) || { name: "" };
    what = { ...what, name: c.name };
    VR.set({ going: what, menu: null, dialog: null });
    for (let i = 0; VR.starting > 0; i++) { // a message is on its way: it goes out first
      if (i === 300) { VR.set({ going: null }); return VR.toast("Your message is still on its way. Try again in a moment."); }
      await new Promise(r => setTimeout(r, 100));
    }
    try { await api.useHost(id); } catch (e) { VR.set({ going: null }); return VR.toast(e.message); }
    if (what.carry) for (const box of [S.drafts, S.pics, S.picked]) delete box.new; // it goes along
    leaving = true;
    save({ id, what });
    location.reload();
  };
  const useComputer = id => VR.goTo(id);
  VR.views.going = () => ({ title: S.going.title || (S.going.project ? "New task" : S.going.name), project: S.going.title && VR.base(S.going.project), body: h("div", { class: "body" }, h("div", { class: "start slow" }, h("div", { class: "row middle" }, h("span", { class: "spin" })))) });

  // ---- the line. While it is down the agents go on: the page waits, and then reads everything again.
  let waiting = null;
  const wait = async () => {
    for (let i = 0; ; i++) {
      await loadHosts();
      if (!VR.isAway(S)) return;
      if (i === 20) VR.set({ going: null }); // it takes long: the page says so
      await new Promise(r => setTimeout(r, i < 20 ? 100 : 1000)); // mostly the line is there at once
    }
  };
  // A call found the line down.
  VR.lineDown = () => waiting = waiting || (async () => {
    await loadHosts();
    const was = VR.isAway(S);
    await wait();
    waiting = null;
    if (was) VR.lineBack();
  })();
  // The page starts once its computer is there.
  VR.awaitHost = async () => {
    await loadHosts();
    if (!VR.isAway(S)) return;
    waiting = wait();
    await waiting;
    waiting = null;
  };
  VR.views.away = () => {
    const c = VR.hostNow(S), gone = c.state === "unpaired", back = h("button", { class: "btn", onclick: () => useComputer("") }, "Use this computer");
    return { title: c.name, body: h("div", { class: "body" }, h("div", { class: "start" },
      h("h1", {}, gone ? `${c.name} doesn't know this computer any more` : `Connecting to ${c.name}`),
      h("p", { class: "muted center" }, gone ? "It was removed there. Pair the two again to use it." : "Its tasks go on meanwhile."),
      !gone && h("div", { class: "row middle" }, h("span", { class: "spin" })), h("div", { class: "row middle" }, back))) };
  };
  VR.sayOlder = () => {
    const c = VR.hostNow(S);
    if (c && S.hosts.older) VR.toast(S.hosts.older === "here" ? `This Vramless is older than the one on ${c.name}. Update it.` : `Vramless on ${c.name} is older than this one. Update it there.`);
  };

  // ---- the settings: who may use this computer, and the computers used from here
  let timer;
  VR.loadHost = async () => {
    clearTimeout(timer);
    try {
      const was = S.host, now = await api.host(), added = was && now.paired.find(p => !was.paired.some(x => x.id === p.id));
      VR.set({ host: now });
      if (added) { VR.closeDialog("letin"); VR.toast(`${added.name} can use this computer now`); }
    } catch { /* it can't: the row stays away */ }
    if (S.host && S.host.on && (S.view === "settings" || (S.dialog || {}).kind === "letin")) timer = setTimeout(VR.loadHost, 2000);
  };
  const change = async what => { try { VR.set({ host: await api.changeHost(what) }); VR.loadHost(); return true; } catch (e) { S.dialog ? put({ error: e.message, busy: false }) : VR.toast(e.message); return false; } };
  const says = (how, p) => { const v = VR.versionSays(S, p); return p.older ? [how + ". ", h("span", { class: "due" }, v)] : v ? `${how}. ${v}` : how; };
  VR.computerRows = () => {
    const c = S.host, list = (S.hosts || {}).hosts || [];
    const byLogin = `Start Vramless when I log in to ${VR.hostNow(S) ? S.hosts.name : "this computer"}`;
    const title = `Let my other computers use ${VR.hostNow(S) ? S.hosts.name : "this one"}`; // the rest of the page is the other computer's
    return [c && line(title, c.problem || (c.on ? (VR.waysOf(c).map(w => `${w.name}: ${w.all.join(" or ")}`).join(". ") || "Looking for your network") + ". It goes on when you close the window" : "Its projects, agents, terminal and models, from your laptop"),
      VR.switch(title, c.on, () => c.on ? change({ on: false }) : VR.openDialog("letin"))),
    c && c.on && c.at_login != null && line(byLogin, c.at_login ? "Your other computers can use it after a restart, once you log in" : "After a restart, open Vramless here before you use it from elsewhere", VR.switch(byLogin, c.at_login, () => change({ at_login: !c.at_login }))),
    c && c.on && c.paired.map(p => line(p.name, p.here ? "Connected" : "Last here " + VR.when(p.seen), h("button", { class: "btn plain", "aria-label": "Remove " + p.name, onclick: () => VR.openDialog("unpair", { id: p.id, name: p.name, guest: true }) }, "Remove"))),
    c && c.on && line("Add a computer", "With a code that works once", h("button", { class: "btn", onclick: async () => { if (await change({ code: true })) VR.openDialog("letin"); } }, "Show a code")),
    list.map(p => line(p.name, !VR.hostNow(S) && (S.prefs.local || {}).computer === p.id && p.state !== "unpaired" ? says("Its model answers here", p) : says(VR.lineSays(p) || "Another computer", p), [h("button", { class: "btn plain", "aria-label": "Forget " + p.name, onclick: () => VR.openDialog("unpair", { id: p.id, name: p.name }) }, "Remove"),
      p.id === S.hosts.active ? h("button", { class: "btn", onclick: () => useComputer("") }, "Leave") : h("button", { class: "btn", "aria-label": "Open " + p.name, onclick: () => VR.openDialog("paired", { id: p.id, name: p.name }) }, "Use")])),
    line("Use another computer", "Its model for the projects here, or everything on it in this window", h("button", { class: "btn", onclick: () => VR.pairComputer() }, "Connect"))];
  };

  // why is "model" when only the other computer's model is wanted: the window then stays with this one.
  VR.pairComputer = why => VR.openDialog("pair", { address: "", code: "", why });
  dialogs.letin = d => {
    const c = S.host || {}, icon = I("monitor", 26);
    if (!c.on) return { icon, title: "Let your other computers use this one?", body: [say("Another computer of yours can then work here: with your projects, your terminal and your models. You pair it once, with a code."),
      note("Whoever has a paired computer can run any command on this one. It works on your home network, or a private one such as Tailscale, and never over the open internet."), wrong(d.error)],
    actions: [button("Cancel", () => VR.closeDialog()), button("Turn on", async () => { put({ busy: true, error: null }); await change({ on: true }); put({ busy: false }); }, true, d.busy)] };
    const ways = VR.waysOf(c), asks = /^Win/.test(navigator.platform) && note("Windows asks once whether Vramless may use private networks: allow it."); // this window is always on the host
    return { icon, title: "On your other computer", body: [say(`Open Settings, press Connect next to “Use another computer”, and enter the code and ${ways.length > 1 ? "one of these addresses" : "the address"}.`),
      ways.map(w => h("div", { class: "ask-for" }, h("b", {}, w.name), h("div", {}, w.note), w.all.map(a => h("button", { class: "code small", title: "Copy", onclick: () => VR.copy(a) }, a)))),
      c.code ? h("div", { class: "ask-for" }, "Code", h("button", { class: "code", title: "Copy", onclick: () => VR.copy(c.code) }, c.code)) : h("p", { class: "or" }, h("button", { class: "link", onclick: () => change({ code: true }) }, "Show a code")),
      c.code && note("It works once, for ten minutes."), asks, wrong(d.error || c.problem)], actions: button("Done", () => VR.closeDialog(), true) };
  };
  dialogs.pair = d => {
    const whole = x => x.address.trim() && x.code.replace(/[^0-9a-z]/gi, "").length === 16, ready = whole(d);
    const go = async () => {
      const d = S.dialog; // Enter can come before the page is drawn again
      if (!whole(d) || d.busy) return;
      put({ busy: true, error: null });
      try {
        const c = await api.pairHost(d.address.trim(), d.code);
        await loadHosts();
        if (d.why !== "model") return VR.openDialog("paired", { ...c, fresh: true });
        VR.closeDialog("pair");
        VR.findLocal();
      } catch (e) { put({ busy: false, error: e.message[0].toUpperCase() + e.message.slice(1) + "." }); }
    };
    const field = (name, key, hint) => h("label", { class: "ask-for" }, name, h("input", { class: "field", "data-key": "pair-" + key, autocomplete: "off", spellcheck: "false", placeholder: hint, value: d[key], oninput: e => put({ [key]: e.target.value }), onkeydown: e => { if (e.key === "Enter") go(); } }));
    return { icon: I("monitor", 26), title: "Use another computer", body: [say("There, open Vramless's settings and turn on “Let my other computers use this one”. It shows an address and a code."),
      field("Address", "address", "192.168.1.20"), field("Code", "code", "ABCD-EFGH-JKMN-PQRS"), /^Mac/.test(navigator.platform) && note("macOS may ask whether Vramless may find devices on your network: allow it."), wrong(d.error)],
    actions: [button("Cancel", () => VR.closeDialog()), button(d.busy ? "Connecting" : "Connect", go, true, !ready || d.busy)] };
  };
  // Paired: work with its model from here, or go there.
  dialogs.paired = d => ({ icon: I("monitor", 26), title: d.fresh ? `${d.name} is connected` : `Use ${d.name}`, body: h("div", { class: "list" },
    !VR.hostNow(S) && line("Use its model here", `Your projects, agents and terminal stay on this computer, and the model on ${d.name} answers`, h("button", { class: "btn", onclick: () => { VR.closeDialog("paired"); useModel(d.id); } }, "Use its model")),
    line("Work there", `Its projects are in the sidebar, under ${d.name}. Its own agents, terminal and models do the work`, h("button", { class: "btn", onclick: () => useComputer(d.id) }, "Open"))),
  actions: button("Not now", () => VR.closeDialog()) });
  // Its only model server at once, or the choice between them.
  const useModel = async id => {
    VR.openDialog("local", { looking: true, address: "" });
    let found = [], error = null;
    try { found = (await api.local()).filter(l => l.computer === id); } catch (e) { error = e.message; }
    if (!S.dialog || S.dialog.kind !== "local") return;
    if (found.length !== 1) return VR.openDialog("local", { found, error, address: "" });
    VR.closeDialog("local");
    VR.saveLocal(found[0]);
  };
  dialogs.unpair = d => ({ icon: I("monitor", 26), title: `Remove ${d.name}?`, body: [say(d.guest ? "It is cut off at once, also from a task it is looking at. The task goes on." : "This window can't show it any more. Its projects and tasks stay there." + (!VR.hostNow(S) && (S.prefs.local || {}).computer === d.id ? " Its model leaves the menu here." : "")), wrong(d.error)],
    actions: [button("Cancel", () => VR.closeDialog()), button("Remove", async () => {
      if (d.guest) { if (await change({ remove: d.id })) VR.closeDialog("unpair"); return; }
      const shown = d.id === S.hosts.active;
      try { VR.set({ hosts: await api.dropHost(d.id) }); delete S.others[d.id]; } catch (e) { return put({ error: e.message }); }
      if (shown) return location.reload();
      if (!VR.hostNow(S) && (S.prefs.local || {}).computer === d.id) VR.localGone(); // the server gave it up already
      VR.closeDialog("unpair");
    }, true)] });

  // ---- the folders of the computer the window shows, where the system's dialog would open on the wrong
  // screen, or there is none. Resolves with the folder, or "" when the person cancelled.
  const list = async dir => {
    put({ looking: true, error: null });
    try { const at = await api.folders(dir); put({ at, path: at.dir, looking: false }); } catch (e) { put({ looking: false, error: e.message }); }
  };
  const chooseHere = title => new Promise(done => {
    VR.openDialog("folders", { title, at: null, path: "", leave: () => done(S.dialog.chosen || "") });
    list("");
  });
  VR.chooseFolder = async title => {
    try { return (await api.pickFolder()).folder; } catch (e) { if (e.status !== 501) throw e; }
    return chooseHere(title);
  };
  dialogs.folders = d => {
    const at = d.at || { folders: [] }, row = (icon, name, path, git) => h("button", { class: "folder", onclick: () => list(path) }, I(icon, 15), h("span", { class: "grow cut" }, name), git && h("span", { class: "when" }, "git"), I("chevron-right", 13));
    return { title: d.title, body: [
      h("input", { class: "field path", "data-key": "folder-path", "aria-label": "Folder path", spellcheck: "false", value: d.path, oninput: e => put({ path: e.target.value }), onkeydown: e => { if (e.key === "Enter") list(e.target.value.trim()); } }),
      at.drives && h("div", { class: "row drives" }, at.drives.map(r => h("button", { class: "btn small", onclick: () => list(r) }, r.slice(0, 2)))),
      h("div", { class: "list folders", "data-scroll": "folders-" + (at.dir || "") }, at.parent && row("arrow-left", VR.base(at.parent), at.parent), at.folders.map(f => row("folder", f.name, f.path, f.git)),
        d.at && !at.folders.length && h("p", { class: "note" }, "No folders in here.")), wrong(d.error)],
    actions: [button("Cancel", () => VR.closeDialog()), button("Choose this folder", () => { S.dialog.chosen = at.dir; VR.closeDialog("folders"); }, true, !d.at || d.looking || d.path.trim() !== at.dir)] };
  };
})();
