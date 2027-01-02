// The frame: the sidebar, the header and the view's body, drawn again on every change.
(() => {
  const h = VR.h = (tag, props, ...kids) => {
    const el = document.createElement(tag);
    for (const [k, v] of Object.entries(props || {})) {
      if (v == null || v === false) continue;
      if (k.startsWith("on")) el[k] = v; // a property, so that a redraw can replace it
      else if (k === "class") el.className = v;
      else if (k === "value" || k === "checked" || k === "disabled" || k === "selected") el[k] = v;
      else el.setAttribute(k, v === true ? "" : v);
    }
    el.append(...kids.flat(9).filter(k => k != null && k !== false).map(k => k.nodeType ? k : String(k)));
    return el;
  };
  const I = VR.icon, S = VR.state;
  const app = document.getElementById("app"), layer = h("div", { id: "menus" });
  VR.views = {};
  // On a Mac the shortcuts use Command, and Control stays the terminal's own.
  const mac = /^Mac/.test(navigator.platform);
  VR.mod = e => mac ? e.metaKey : e.ctrlKey;
  VR.keyName = k => mac ? "⌘" + k : "Ctrl " + k;
  // The window isn't a browser: no Reload in a menu, and a file dropped on it doesn't replace the page.
  for (const e of ["dragover", "drop"]) document.addEventListener(e, x => x.preventDefault());
  // A right click copies what is selected, or the code under the pointer. A text field has the system's own menu, which has no Reload.
  let copying = null;
  const copied = () => { if (copying) copying.remove(); copying = null; };
  document.addEventListener("contextmenu", e => {
    copied();
    const on = e.target.closest ? e.target : document.body;
    if (on.closest("textarea, input")) return;
    e.preventDefault();
    const code = on.closest("pre, code"), text = (on.closest(".term") ? VR.termPicked() : getSelection().toString()) || (code && !code.closest(".term") ? code.textContent : "");
    if (!text.trim()) return;
    copying = h("div", { class: "layer copying", role: "menu", "aria-label": "Copy" }, h("button", { role: "menuitem", onclick: () => { copied(); VR.copy(text); } }, I("copy", 14), "Copy"));
    copying.onmousedown = x => x.preventDefault(); // what is selected stays so
    document.body.append(copying);
    const box = copying.getBoundingClientRect();
    copying.style.left = Math.min(e.clientX, innerWidth - 8 - box.width) + "px";
    copying.style.top = Math.min(e.clientY, innerHeight - 8 - box.height) + "px";
  });
  document.addEventListener("mousedown", e => { if (copying && !copying.contains(e.target)) copied(); }, true);
  for (const e of ["keydown", "scroll", "resize", "blur"]) addEventListener(e, copied, true);

  // One draw per animation frame, never more. Typing only draws the message box again (D104): a long
  // conversation would hold every letter back.
  let queued = false, whole = false, part = null;
  const schedule = () => {
    if (queued) return;
    queued = true;
    requestAnimationFrame(() => {
      const all = whole, one = part;
      queued = whole = false; part = null;
      if (all) render(); else if (one && one.el.isConnected) renderPart(one);
    });
  };
  VR.set = patch => { Object.assign(S, patch); whole = true; schedule(); };
  VR.redraw = (el, make) => { part = { el, make }; schedule(); };
  VR.go = (view, extra) => VR.set(Object.assign({ view, menu: null, sending: null }, extra));

  // An element whose inside depends on key alone. It is only filled when the page doesn't show it yet:
  // a long conversation isn't made again for every word that comes in.
  VR.still = (key, tag, props, fill) => { const el = h(tag, { ...props, "data-still": true }); el.still = key; el.fill = fill; return el; };
  VR.copy = async (text, button) => {
    try { await navigator.clipboard.writeText(text); }
    catch { // a window that doesn't give the clipboard to a page
      const box = h("textarea", { style: "position:fixed;opacity:0", value: text });
      document.body.append(box); box.select();
      const ok = document.execCommand("copy");
      box.remove();
      if (!ok) return VR.toast("Couldn't copy");
    }
    if (!button) return VR.toast("Copied");
    button.classList.add("done"); setTimeout(() => button.classList.remove("done"), 1400);
  };

  VR.iconBtn = (icon, label, fn, on) => h("button", { class: "icon" + (on ? " on" : ""), "aria-label": label, title: label, onclick: fn }, I(icon, 16));
  VR.switch = (label, on, fn) => h("button", { class: "switch" + (on ? " on" : ""), role: "switch", "aria-checked": String(on), "aria-label": label, onclick: fn });
  VR.seg = (label, options, value, fn) => h("div", { class: "seg", role: "group", "aria-label": label },
    options.map(([v, name]) => h("button", { class: v === value ? "on" : "", "aria-pressed": String(v === value), onclick: () => fn(v) }, name)));
  VR.usd = n => "$" + n.toLocaleString("en-US", { minimumFractionDigits: 2, maximumFractionDigits: 2 });
  VR.clock = s => Math.floor(s / 60) + ":" + String(s % 60).padStart(2, "0");
  VR.delta = (a, d) => h("span", { class: "delta" }, h("span", { class: "good" }, "+" + a), d > 0 && h("span", { class: "bad" }, "−" + d));
  // A model's logo when we know its brand: logos/<brand>.svg, else nothing.
  VR.modelLogo = (model, size) => {
    const brand = typeof model === "string" ? model : VR.brand(model && model.id);
    if (!brand) return null;
    const name = VR.BRANDS[brand][0];
    return h("img", { class: "mlogo", src: `logos/${brand}.svg`, width: size, height: size, alt: name, title: name });
  };
  // The name a folder goes by: its last part.
  VR.base = dir => { const parts = String(dir || "").replace(/\\/g, "/").split("/").filter(Boolean); return parts[parts.length - 1] || String(dir || ""); };

  const toast = h("div", { class: "toast", role: "status" });
  let toastTimer;
  VR.toast = text => { toast.textContent = text; toast.classList.add("on"); clearTimeout(toastTimer); toastTimer = setTimeout(() => toast.classList.remove("on"), 2600); };

  // ---- menus. One is open at a time; it is drawn over the page, next to its button.
  // iconOnly is a filter's icon, bare has no border, who is the name and logo of the model that answers.
  let shown = null;
  VR.menu = m => {
    const now = m.options.find(o => o.id === m.value), open = S.menu === m.key;
    if (open) shown = m;
    const cls = m.iconOnly ? "icon" + (open || m.value !== m.options[0].id ? " on" : "") : m.who ? "who" : "pick-menu" + (m.bare ? " bare" : "");
    return h("button", { class: cls, "data-key": "menu-" + m.key, "aria-label": m.label, title: m.title || m.label, "aria-haspopup": "menu", "aria-expanded": String(open), disabled: m.disabled,
      onclick: () => { if (!open && m.open) m.open(); VR.set({ menu: open ? null : m.key }); } },
      m.icon && I(m.icon, m.iconOnly ? 16 : 14), m.ring != null && h("span", { class: "ring" + (m.ring > .85 ? " full" : ""), style: `--at:${Math.round(100 * m.ring)}%` }), !m.who && !m.iconOnly && now && VR.modelLogo(now.logo || "", 15),
      !m.iconOnly && [h("span", { class: "cut" }, m.text || (now ? now.name : "…")), m.aside && h("span", { class: "aside cut" }, m.aside), m.who ? VR.modelLogo(m.logo, 17) : I("chevron-down", 12)]);
  };
  const closeMenu = () => { const key = S.menu; VR.set({ menu: null }); app.querySelector(`[data-key="menu-${key}"]`)?.focus(); };
  // Where a list of models comes to another place: this computer, an account, opencode.
  const groupHead = VR.groupHead = (o, before) => o.group && o.group !== (before || {}).group && h("div", { class: "group", role: "presentation" }, o.group === "Vramless" ? h("img", { src: "logo.svg", width: 14, height: 14, alt: "" }) : VR.modelLogo(o.groupLogo || "", 14), o.group, o.groupNote && h("span", { class: "goes" }, o.groupNote));
  function drawMenu() {
    const m = shown, opening = !layer.firstChild;
    if (!m) { S.menu = null; return layer.replaceChildren(); }
    const el = h("div", { class: "layer", role: "menu", "aria-label": m.label, onkeydown: e => {
      const all = [...layer.firstChild.querySelectorAll("button:not(:disabled)")], d = { ArrowDown: 1, ArrowUp: -1 }[e.key];
      if (d && all.length) { e.preventDefault(); all[(all.indexOf(document.activeElement) + d + all.length) % all.length].focus(); }
    } }, m.options.map((o, i) => [groupHead(o, m.options[i - 1]), h("button", { role: "menuitemradio", "aria-checked": String(o.id === m.value), disabled: o.disabled, onclick: () => { if (!o.stay) closeMenu(); m.pick(o.id); } },
      I("check", 14), h("span", { class: "grow" }, o.name, o.sub && h("small", {}, o.sub)), VR.modelLogo(o.logo || "", 16))]),
      !m.options.length && !m.note && h("p", { class: "note" }, "Nothing to choose from."), m.note && h("p", { class: "note" }, m.note));
    const rows = el.querySelectorAll("button");
    m.options.forEach((o, i) => { if (o.id !== m.value) rows[i].firstChild.classList.add("no"); });
    morph(layer, h("div", { id: "menus" }, el));
    const now = layer.firstChild, at = app.querySelector(`[data-key="menu-${m.key}"]`).getBoundingClientRect(), box = now.getBoundingClientRect();
    const under = at.bottom + 4 + box.height < innerHeight - 8;
    now.style.top = Math.max(8, under ? at.bottom + 4 : at.top - 4 - box.height) + "px";
    now.style.left = Math.max(8, Math.min(m.bare || m.iconOnly || m.left ? at.left : at.right - box.width, innerWidth - 8 - box.width)) + "px";
    if (opening) (now.querySelector("[aria-checked=true]:not(:disabled)") || now.querySelector("button:not(:disabled)"))?.focus({ preventScroll: true });
  }
  document.addEventListener("mousedown", e => { if (S.at && !e.target.closest(".files, .box")) VR.set({ at: null }); if (S.menu && !e.target.closest(".layer, [aria-haspopup]")) VR.set({ menu: null }); });

  // ---- the GPU card: its state, Start or Stop, the meter and what today cost.
  const cellWidth = g => 6 * Math.ceil(42 * Math.max(0, Math.min(1, (g.full ? g.left / g.full : 0)))) + "px";
  VR.gpuAction = async what => {
    if (what === "start" && VR.limitOf(S).blocks) return VR.openDialog("limit", { go: () => VR.gpuAction(what) });
    try { await (what === "start" ? VR.api.gpuStart() : VR.api.gpuStop()); }
    catch (e) { return VR.connects(e, () => VR.gpuAction(what)) || VR.toast(e.message); }
    pollGpu(); // the answer comes fast while it starts or stops
  };
  VR.keepGpu = async () => {
    try { await VR.api.gpuKeep(); VR.toast(`On for ${Math.round((S.gpu.full || 0) / 60)} more minutes`); } catch (e) { VR.toast(e.message); }
    pollGpu();
  };
  // What the person should hear about: the GPU is ready, or about to turn off, or the day costs more than they want.
  let soon = false;
  const gpuNews = was => {
    const g = S.gpu, now = VR.soonOff(g);
    if (was && was.state === "starting" && g.state === "ready") VR.tell("Your GPU is ready", "Your own model answers from now on.");
    if (now && !soon) { VR.tell("Your GPU turns off soon", `In ${Math.max(1, Math.round(g.left / 60))} min, unless you keep it on in Vramless.`); VR.set({}); }
    soon = now;
    VR.watchLimit();
  };
  let gpuTimer;
  const pollGpu = async () => {
    clearTimeout(gpuTimer);
    // Nobody looks at a hidden window: it asks only while there can be news, and more slowly.
    const news = S.gpu && (!["off", "none", "not_deployed"].includes(S.gpu.state) || Object.values(S.tasks).some(t => t.running));
    if (!document.hidden || !S.gpu || news) {
      const was = S.gpu;
      try {
        const g = await VR.api.gpu();
        VR.set({ gpu: Object.assign({}, g, { bar: g.boot ? VR.bootFill(S.gpu && S.gpu.bar, g.boot) : null, left: g.idle_left || 0, full: g.idle_full || 0, at: Date.now() }) });
        if (was && was.state === "stopping" && g.state !== "stopping") VR.loadSetup(); // it may be deleted
        gpuNews(was);
      } catch { /* keep the last status and try again */ }
    }
    const busy = S.gpu && ["starting", "stopping"].includes(S.gpu.state);
    gpuTimer = setTimeout(() => pollGpu(), document.hidden ? 30000 : busy ? 3000 : 15000);
  };
  // The meter counts down each second between answers.
  setInterval(() => {
    const g = S.gpu;
    if (!g || document.hidden || g.state !== "ready" || g.left <= 0) return;
    g.left--;
    if (VR.soonOff(g) !== soon) gpuNews(g);
    document.querySelectorAll("[data-left]").forEach(el => { el.textContent = VR.clock(g.left); });
    document.querySelectorAll("[data-cells]").forEach(el => { el.style.width = cellWidth(g); });
  }, 1000);
  VR.refreshGpu = () => pollGpu();
  VR.startGpu = () => { pollGpu(); document.addEventListener("visibilitychange", () => { if (!document.hidden) pollGpu(); }); };

  // The one place that shows the GPU: its state, Start or Stop, what today cost, and the settings.
  VR.gpuBox = () => {
    const g = S.gpu || { state: "wait" }, s = S.setup, frontier = VR.frontierOf(s, s && s.fallback);
    const saved = g.state === "not_deployed" && s && s.configured && s.gpu; // set up, and never started
    // Another model does it: the person chose so, or never set up a GPU.
    const mine = (S.prefs.no_gpu && g.state === "none") || (g.state === "not_deployed" && !saved && VR.hasOther(S)), other = mine && VR.otherNow(S);
    const state = g.state === "not_deployed" ? "off" : ["unknown", "wait"].includes(g.state) ? "none" : g.state;
    const word = mine ? other.name : { none: "No GPU", off: "GPU off", starting: g.team ? "Connecting" : "Starting", ready: "GPU ready", stopping: s && s.team ? "Disconnecting" : "Turning off", not_deployed: saved ? "GPU off" : "No GPU yet", unknown: g.sign_in ? "Not connected" : "Can't see your GPU", wait: "GPU", away: "Not connected" }[g.team === "away" && g.state === "off" ? "away" : g.state] || g.state;
    const place = mine ? other.sub : g.state === "none" ? (frontier ? frontier.name + " answers" : "") : g.state === "not_deployed" && !saved ? "Choose one to start" : g.sign_in ? g.problem : g.place || VR.placeName(s);
    const button = (text, label, fn, main) => h("button", { class: "btn small" + (main ? " primary" : ""), "aria-label": label, onclick: fn }, text);
    const action = g.sign_in ? button("Sign in", "Sign in to AWS", () => VR.openConnect({ again: true }), true) : mine ? !S.prefs.no_gpu && button("Add GPU", "Add a GPU", VR.openSetup) : g.state === "none" ? button("Add", "Add a GPU", VR.openSetup) : g.state === "not_deployed" && !saved ? button("Set up", "Set up a GPU", VR.openSetup, true)
      : g.state === "off" || saved ? button(g.team === "away" ? "Connect" : "Start", g.team === "away" ? "Connect to your team's GPU" : "Start the GPU", () => VR.gpuAction("start"), true) : ["ready", "starting"].includes(g.state) && button(g.team ? "Disconnect" : "Stop", g.team ? "Disconnect from your team's GPU" : "Stop the GPU", () => VR.gpuAction("stop"));
    const counts = g.state === "ready" && g.idle_left != null;
    const note = g.state === "starting" ? (frontier ? frontier.name + " answers until then" : "Requests wait for it")
      : counts && VR.soonOff(g) ? [h("span", { class: "grow" }, "Off in ", h("span", { "data-left": true, class: "num" }, VR.clock(g.left))), h("button", { class: "btn small", onclick: VR.keepGpu }, "Keep it on")]
      : counts ? ["Off in ", h("span", { "data-left": true, class: "num" }, VR.clock(g.left)), " without a request"] : g.state === "ready" && g.note ? g.note[0].toUpperCase() + g.note.slice(1) : null;
    const bar = g.state === "starting" && g.bar;
    const cells = bar ? h("div", { class: "cells boot", role: "progressbar", "aria-label": "Starting the GPU", "aria-valuemin": 0, "aria-valuemax": 100, "aria-valuenow": Math.round(100 * bar.fill) }, h("i", { style: `width:${6 * Math.floor(41 * bar.fill)}px` }), h("b", {}))
      : g.state === "starting" ? h("div", { class: "cells moving", "aria-hidden": "true" }, h("i", {}))
      : h("div", { class: "cells", "aria-hidden": "true" }, h("i", { "data-cells": true, style: "width:" + (counts ? cellWidth(g) : "252px") }));
    return h("section", { class: "gpu " + state, "aria-label": "GPU", title: g.state === "starting" && g.note ? g.note : null },
      h("div", { class: "row" }, h("span", { class: "lamp" }), h("div", { class: "grow", role: "status" }, h("div", { class: "word" }, word), place && h("div", { class: "l2 cut" }, place)), action),
      note && [cells, bar && h("div", { class: "l2 step" }, h("span", { class: "grow cut" }, bar.text), bar.step > 1 && h("span", { class: "num" }, `${bar.step}/${bar.of}`)), h("div", { class: "l2 cut" + (counts && VR.soonOff(g) ? " soon" : "") }, note)],
      g.problem && !g.sign_in && h("div", { class: "l2 prob" }, g.problem[0].toUpperCase() + g.problem.slice(1)),
      planLine(),
      h("div", { class: "foot" },
        h("button", { class: S.view === "usage" ? "on" : "", "aria-label": "Usage", title: "Usage", onclick: () => VR.openUsage() }, g.today_usd != null ? [h("b", { class: "num" }, VR.usd(g.today_usd)), " today"] : "Usage"),
        VR.iconBtn("settings", "Settings", () => VR.openSettings(), S.view === "settings")));
  };

  // What is used of the Claude plan, in one line; the Usage page says it whole.
  function planLine() {
    const list = (VR.hasClaudePlan(S) && ((S.plans || {}).claude || {}).limits) || [], two = list.filter(l => l.id === "session" || l.id === "week");
    return two.length > 0 && h("button", { class: "l2 plan cut" + (two.some(l => l.used >= 90) ? " high" : ""), title: "Your Claude plan", onclick: () => VR.openUsage() },
      "Claude plan: ", h("span", { class: "num" }, two.map(l => `${VR.PLAN_WINDOWS[l.id][1]} ${Math.round(l.used)}%`).join(", ")), " used");
  }

  // ---- drawing. The page is described whole on every change, and only what differs is touched:
  // focus, a selection, a click under way and a moving light must survive the agent's words streaming in.
  // What data-keep marks belongs to someone else (the terminal) and is left alone.
  const HANDLERS = ["onclick", "oninput", "onkeydown", "onpaste", "ondrop"];
  const fill = el => { if (el.fill) { el.append(...[el.fill()].flat(9).filter(k => k != null && k !== false)); el.fill = null; } };
  const filled = n => { // before it goes into the page
    if (n.nodeType === Node.ELEMENT_NODE) [n, ...n.querySelectorAll("[data-still]")].forEach(fill);
    return n;
  };
  function morph(old, now) {
    if (old.nodeName !== now.nodeName || now.itself) return old.replaceWith(filled(now)); // itself: something goes into that very element later
    if (old.nodeType === Node.TEXT_NODE) { // words that come after the others leave a selection as it is
      if (old.data !== now.data) { if (now.data.startsWith(old.data)) old.appendData(now.data.slice(old.data.length)); else old.data = now.data; }
      return;
    }
    for (const { name } of [...old.attributes]) if (!now.hasAttribute(name)) old.removeAttribute(name);
    for (const { name, value } of now.attributes) if (old.getAttribute(name) !== value) old.setAttribute(name, value);
    for (const k of HANDLERS) old[k] = now[k];
    if (now.hasAttribute("data-keep")) return;
    if (now.fill && old.still === now.still) return;
    fill(now); old.still = now.still; // only this one: what is in it may be skipped
    if ("value" in now && old.value !== now.value) old.value = now.value;
    const was = [...old.childNodes], want = [...now.childNodes];
    want.forEach((n, i) => was[i] ? morph(was[i], n) : old.append(filled(n)));
    was.slice(want.length).forEach(n => n.remove());
  }
  // The side panel's edge: dragged, moved with the arrow keys, or double-clicked to have the first size back.
  const widen = (wide, keep) => { S.wide = VR.fitPanel(wide, innerWidth); const p = app.querySelector(".panel"); if (p) p.style.setProperty("--wide", S.wide + "px"); if (keep) { const first = S.wide === VR.fitPanel(0, innerWidth); VR.keepPref({ panel: first ? 0 : S.wide }); } };
  const grip = e => e.target.closest && e.target.closest(".panel > .grip");
  document.addEventListener("pointerdown", e => {
    const on = grip(e);
    if (!on || e.button) return;
    e.preventDefault(); // no text is selected on the way
    const from = e.clientX, was = on.parentElement.offsetWidth, move = x => widen(was + from - x.clientX);
    let moved = false;
    const drag = x => { moved = true; move(x); }, end = () => { on.removeEventListener("pointermove", drag); on.removeEventListener("pointerup", end); on.removeEventListener("pointercancel", end); document.body.classList.remove("sizing"); if (moved) widen(S.wide, true); };
    on.setPointerCapture(e.pointerId); // also over a page or the terminal
    document.body.classList.add("sizing");
    on.addEventListener("pointermove", drag); on.addEventListener("pointerup", end); on.addEventListener("pointercancel", end);
  });
  document.addEventListener("dblclick", e => { if (grip(e)) widen(0, true); });
  document.addEventListener("keydown", e => { const on = grip(e), by = { ArrowLeft: 24, ArrowRight: -24 }[e.key]; if (on && by) { e.preventDefault(); widen(on.parentElement.offsetWidth + by, true); } });
  const isFlow = key => /^(flow|live)-/.test(key); // live: what a command says
  const FULL = ["setup", "connect", "welcome"]; // the screens without the sidebar
  const atEnd = el => el.scrollHeight - el.scrollTop - el.clientHeight < 40;
  const heldIn = () => { const s = getSelection(); return !s.isCollapsed && s.anchorNode; }; // what someone selects doesn't move away
  // The message box is as tall as its text.
  const fit = el => { el.style.height = "auto"; el.style.height = Math.min(el.scrollHeight, 160) + "px"; };
  function renderPart({ el, make }) {
    const was = el.offsetHeight, held = heldIn(), ends = [...app.querySelectorAll("[data-scroll^='flow-']")].filter(f => atEnd(f) && !(held && f.contains(held)));
    morph(el, make());
    el.querySelectorAll("textarea").forEach(fit);
    if (el.offsetHeight !== was) for (const f of ends) f.scrollTop = f.scrollHeight;
  }
  function render() {
    // A conversation stays at its end while the person is there.
    const lists = new Map([...app.querySelectorAll("[data-scroll]")].map(el => [el, { key: el.dataset.scroll, end: atEnd(el) }]));
    shown = null;
    let view = S.view === "task" && !S.tasks[S.open] ? "new" : S.view;
    if ((S.ocDown || (view === "task" && !VR.ocReady())) && ["task", "new"].includes(view)) view = "down"; // opencode doesn't answer
    if (S.going) view = "going";
    else if (VR.isAway(S) && view !== "settings") view = "away";
    const v = VR.views[view]();
    if (FULL.includes(view)) morph(app, h("div", { id: "app" }, v.body));
    else {
      const far = VR.hostNow(S), folder = ["task", "new", "github"].includes(view) && (view === "task" ? VR.dirOf(S.tasks[S.open]) : S.project);
      const shell = folder && ((view === "task" && VR.projectOf(S, S.tasks[S.open])) || folder); // the project's, not the task's copy
      const side = VR.sidebar();
      if (!S.side) side.style.display = "none"; // still there, so that the rest keeps its place
      morph(app, h("div", { id: "app" }, side,
        h("main", { class: "main" },
          h("div", { class: "mid" }, h("div", { class: "page-col" },
            h("header", { class: "head" },
              VR.iconBtn("panel-left", S.side ? "Hide the sidebar" : "Show the sidebar", () => VR.set({ side: !S.side })),
              far && [h("span", { class: "crumb up far", title: "Everything on this page is on " + far.name }, I("monitor", 14), far.name), h("span", { class: "sep", "aria-hidden": "true" }, "/")],
              v.project && [h("span", { class: "crumb up" }, v.project), h("span", { class: "sep", "aria-hidden": "true" }, "/")],
              h("span", { class: "crumb cut" }, v.title), v.mark,
              h("span", { class: "grow" }), v.actions,
              folder && VR.iconBtn("panel-bottom", `Terminal (${VR.keyName("J")})`, () => VR.toggleTerm(), S.term),
              v.toggle),
            v.body), v.panel), // the panel is as tall as the window, down to the terminal
          folder && S.term && VR.terminal(shell))));
      VR.placeTerminal();
    }
    app.querySelectorAll("[data-draw]").forEach(el => VR.drawChart(el));
    const held = heldIn();
    app.querySelectorAll(".box textarea").forEach(fit);
    app.querySelectorAll("[data-scroll]").forEach(el => {
      const key = el.dataset.scroll, old = lists.get(el), same = old && old.key === key;
      if (isFlow(key) ? !same || (old.end && !S.hold && !(held && el.contains(held))) || (S.toEnd && key.startsWith("flow-")) : !same) el.scrollTop = isFlow(key) ? el.scrollHeight : 0;
    });
    S.hold = S.toEnd = false; // a line that opens keeps its place
    VR.drawDialog(morph);
    drawMenu();
  }

  document.addEventListener("keydown", e => {
    const mod = VR.mod(e), k = e.key.toLowerCase();
    if (S.dialog) { if (e.key === "Escape") VR.closeDialog(); return; }
    if (S.menu) { if (e.key === "Escape" || e.key === "Tab") { e.preventDefault(); closeMenu(); } return; }
    if (mod && k === "k" && !FULL.includes(S.view)) {
      e.preventDefault();
      if (!S.side) { VR.set({ side: true }); requestAnimationFrame(() => app.querySelector("[data-key=search]")?.focus()); }
      else app.querySelector("[data-key=search]")?.focus();
    }
    if (S.guide && FULL.includes(S.view)) return; // the first run is left with its button
    if (S.view === "connect") { if (e.key === "Escape") VR.leaveConnect(); return; }
    if (S.view === "setup") { if (e.key === "Escape") VR.closeSetup(); return; }
    if (mod && k === "j") { e.preventDefault(); VR.toggleTerm(); }
    if (e.key === "Escape" && !e.target.closest?.(".term")) { if (S.panel && innerWidth < 1000) VR.set({ panel: null, sub: null }); else if (S.term) VR.set({ term: false }); }
  });

  addEventListener("resize", () => { if (S.menu) VR.set({ menu: null }); });
  VR.mount = () => { document.body.append(layer, toast); render(); };
})();
