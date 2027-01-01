// The terminal: a shell of opencode in the project's folder, drawn by xterm.js (vendor/xterm).
(() => {
  const S = VR.state, h = VR.h, I = VR.icon, api = VR.api;
  const shells = new Map(); // folder -> {term, fit, el, ws, id}
  VR.shells = () => Object.fromEntries([...shells].filter(([, s]) => s.id).map(([folder, s]) => [folder, s.id]));
  VR.oldShells = {}; // folder -> the shell that was open here before the window went to another computer
  const size = s => ({ size: { rows: s.term.rows, cols: s.term.cols } });

  async function open(folder) {
    const style = getComputedStyle(document.documentElement), color = n => style.getPropertyValue(n).trim();
    const term = new Terminal({ fontFamily: color("--mono"), fontSize: 12, lineHeight: 1.25, cursorBlink: true, scrollback: 5000,
      theme: { background: color("--bg"), foreground: color("--ink"), cursor: color("--ink"), cursorAccent: color("--bg"), selectionBackground: "#3d3d3d", green: color("--good"), red: color("--bad"), yellow: color("--warn"), blue: color("--busy"), magenta: color("--merged") } });
    const s = { term, fit: new FitAddon.FitAddon(), el: h("div", { class: "shell" }), ws: null, id: null };
    shells.set(folder, s);
    term.loadAddon(s.fit);
    term.attachCustomKeyEventHandler(e => {
      const mod = VR.mod(e), k = e.key.toLowerCase();
      if (mod && (k === "j" || k === "k" || k === "v")) return false; // the app's own keys, and the browser's paste
      if (mod && k === "c" && term.hasSelection()) { if (e.type === "keydown") { navigator.clipboard.writeText(term.getSelection()); term.clearSelection(); } return false; }
      return true;
    });
    const query = api.dirQuery(folder);
    try {
      // The shell doesn't need the password of the opencode that runs it.
      const start = async () => { s.id = (await api.ocPost("/pty" + query, { cwd: folder, env: { OPENCODE_SERVER_PASSWORD: "" } })).data.id; };
      let old = VR.oldShells[folder]; // it went on meanwhile, with what runs in it
      delete VR.oldShells[folder];
      if (old) s.id = old; else await start();
      const end = () => { // the shell ended
        shells.delete(folder);
        s.el.remove();
        term.dispose();
        VR.set({ term: false });
      };
      const join = () => {
        let there = false; // this connection reached the shell
        s.ws = new WebSocket(`ws://${location.host}` + api.checked(`/api/oc/pty/${s.id}/connect${query}`));
        s.ws.binaryType = "arraybuffer";
        s.ws.onopen = () => { there = true; term.reset(); api.ocPut(`/pty/${s.id}${query}`, size(s)).catch(() => {}); }; // the shell says again what is on it
        s.ws.onmessage = e => { if (typeof e.data === "string") term.write(e.data); }; // a binary frame is only the position
        // On another computer the shell goes on when the line drops: once it is back, so is the shell. One that ended refuses.
        s.ws.onclose = async e => {
          if (there) tries = 0;
          else if (old) { old = null; try { await start(); } catch { return end(); } return join(); } // it ended
          if (e.wasClean || !VR.hostNow(S) || ++tries > 5) return end();
          await new Promise(r => setTimeout(r, 500));
          await VR.lineDown();
          join();
        };
      };
      let tries = 0;
      join();
      term.onData(d => { if (s.ws.readyState === WebSocket.OPEN) s.ws.send(d); });
      term.onResize(() => api.ocPut(`/pty/${s.id}${query}`, size(s)).catch(() => {}));
    } catch (e) {
      shells.delete(folder);
      VR.set({ term: false });
      VR.toast("The terminal didn't open: " + e.message);
    }
  }

  VR.toggleTerm = () => {
    if (!["task", "new", "github"].includes(S.view)) return;
    VR.set({ term: !S.term });
    if (S.term) requestAnimationFrame(() => requestAnimationFrame(() => { const s = shells.get(shown()); if (s) s.term.focus(); }));
    else document.querySelector(".box textarea")?.focus();
  };
  VR.termPicked = () => { const s = shells.get(shown()); return s ? s.term.getSelection() : ""; };
  const shown = () => document.querySelector(".term .out")?.dataset.keep;
  VR.terminal = folder => h("div", { class: "term" },
    h("div", { class: "bar-top" }, I("terminal", 14), h("span", { class: "grow cut" }, VR.shortPath(folder, S.info && S.info.home)), VR.iconBtn("x", "Close the terminal", () => VR.set({ term: false }))),
    h("div", { class: "out", "data-keep": folder }));
  // After a draw: the shell of the folder on screen, in its place.
  VR.placeTerminal = () => {
    const host = document.querySelector(".term .out");
    if (!host) return;
    if (!shells.has(host.dataset.keep)) open(host.dataset.keep);
    const s = shells.get(host.dataset.keep);
    if (!s || host.firstChild === s.el) return;
    host.replaceChildren(s.el);
    sizes.disconnect();
    sizes.observe(host);
    if (!s.term.element) { s.term.open(s.el); s.fit.fit(); s.term.focus(); }
    else s.fit.fit();
  };
  // The window and the sidebar change its width.
  let timer;
  const sizes = new ResizeObserver(() => { clearTimeout(timer); timer = setTimeout(() => { const s = shells.get(shown()); if (s && s.term.element) s.fit.fit(); }, 80); });
})();
