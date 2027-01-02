// Talking to the server: JSON in, JSON out. An error is {"error"} (ours) or {"message"} (opencode's).
globalThis.VR = globalThis.VR || {};
VR.api = (() => {
  // The ids in a path may come from another computer. One such as "../../app/update" would lead the
  // call elsewhere, and this page may call things here that a host may not: it is refused.
  const checked = url => {
    if (new URL(url, location.origin).pathname !== url.split(/[?#]/)[0]) throw new Error("that isn't a path of Vramless's");
    return url;
  };
  const send = async (url, method, body, signal) => {
    const headers = {};
    if (VR.shown != null) headers["X-Vramless-Computer"] = VR.shown || "here"; // what is on this page is that computer's
    if (body !== undefined) headers["Content-Type"] = "application/json";
    const res = await fetch(checked(url), { method: method || "GET", headers, body: body === undefined ? undefined : JSON.stringify(body), signal });
    if (res.status === 204) return null;
    let out = null;
    try { out = await res.json(); } catch { /* an empty body is fine */ }
    if (!res.ok) {
      const err = new Error((out && (out.error || out.message)) || res.statusText || ("HTTP " + res.status));
      err.status = res.status;
      if (out && (out.away || out.unpaired)) { err.away = true; VR.lineDown(); } // the line to the other computer is down
      if (out && out.moved && !VR.state.going) location.reload(); // another window chose another computer
      err.needs = out && out.needs; // "aws" or "openrouter": connecting it fixes this
      throw err;
    }
    // The answer takes a while: ask for it again. macOS drops a request that waits for a minute.
    if (res.status === 202 && out && out.wait) return send("/api/app/wait?id=" + encodeURIComponent(out.wait));
    return out;
  };
  // opencode takes the folder as location[directory]; the proxy at /api/oc adds its password.
  const dir = folder => "?location[directory]=" + encodeURIComponent(folder);
  return {
    info: () => send("/api/app/info"),
    gpu: () => send("/api/app/gpu"),
    gpuStart: () => send("/api/app/gpu/start", "POST"),
    gpuStop: () => send("/api/app/gpu/stop", "POST"),
    gpuKeep: () => send("/api/app/gpu/keep", "POST"),
    answered: id => send("/api/app/answered?task=" + encodeURIComponent(id)),
    notify: (title, body) => send("/api/app/notify", "POST", { title, body }),
    prefs: () => send("/api/app/prefs"),
    savePrefs: prefs => send("/api/app/prefs", "PUT", prefs),
    setup: () => send("/api/app/setup"),
    saveSetup: change => send("/api/app/setup", "PUT", change),
    teams: () => send("/api/app/teams"),
    join: change => send("/api/app/team", "POST", change),
    scores: fresh => send("/api/app/scores" + (fresh ? "?fresh" : "")),
    usage: days => send("/api/app/usage?days=" + days),
    account: () => send("/api/app/account"),
    git: dirs => send("/api/app/git?" + dirs.map(d => "dir=" + encodeURIComponent(d)).join("&")),
    changes: dir => send("/api/app/changes?dir=" + encodeURIComponent(dir)),
    fetch: folder => send("/api/app/fetch", "POST", { folder }),
    branch: (folder, name) => send("/api/app/branch", "POST", { folder, name }),
    mayBranch: (folder, command) => send("/api/app/branch", "POST", { folder, command }),
    rules: (folder, dir, all) => send(`/api/app/rules?folder=${encodeURIComponent(folder)}&dir=${encodeURIComponent(dir)}` + (all ? "&all=1" : "")),
    watches: () => send("/api/app/watch"),
    watch: change => send("/api/app/watch", "PUT", change),
    show: (dir, path) => send("/api/app/show", "POST", { dir, path }),
    reveal: (dir, path) => send("/api/app/show", "POST", { dir, path, reveal: true }),
    copy: (folder, name) => send("/api/app/copy", "POST", { folder, name }),
    deleteTask: (id, force) => send("/api/app/task", "DELETE", { id, force }),
    copies: () => send("/api/app/copies"),
    removeCopies: remove => send("/api/app/copies", "POST", { remove }),
    restoreCopy: restore => send("/api/app/copies", "POST", { restore }),
    github: fresh => send("/api/app/github" + (fresh ? "?fresh" : "")),
    pulls: dir => send("/api/app/github/pulls?dir=" + encodeURIComponent(dir)),
    createPull: (folder, title, body) => send("/api/app/github/pr", "POST", { folder, title, body }),
    mergePull: (folder, n) => send("/api/app/github/merge", "POST", { folder, n }),
    editPull: (p, now, was) => send("/api/app/github/edit", "POST", { folder: p.folder, n: p.n, ...now, was }),
    pull: p => send(`/api/app/github/pull?folder=${encodeURIComponent(p.folder)}&n=${p.n}`),
    readyPull: (folder, n) => send("/api/app/github/ready", "POST", { folder, n }),
    programs: () => send("/api/app/programs"),
    program: (name, what) => send("/api/app/programs", "POST", { name, do: what }),
    update: () => send("/api/app/update"),
    installUpdate: () => send("/api/app/update", "POST", {}),
    restart: () => send("/api/app/update", "POST", { restart: true }),
    command: () => send("/api/app/command", "POST"),
    aws: () => send("/api/app/aws"),
    awsSignIn: request => send("/api/app/aws", "POST", request),
    awsCancel: () => send("/api/app/aws", "DELETE"),
    awsPage: () => send("/api/app/aws/page", "POST"),
    awsRole: (account, role) => send("/api/app/aws/role", "POST", { account, role }),
    openRouter: () => send("/api/app/openrouter", "POST"),
    erase: () => send("/api/app/erase", "POST"),
    removeSetup: (weights, forget) => send("/api/app/setup/remove", "POST", { weights, forget }),
    ghLogin: () => send("/api/app/github/connect"),
    ghConnect: () => send("/api/app/github/connect", "POST"),
    ghCancel: () => send("/api/app/github/connect", "DELETE"),
    accounts: () => send("/api/app/accounts"),
    accountLogin: () => send("/api/app/accounts/connect"),
    accountConnect: request => send("/api/app/accounts/connect", "POST", request),
    accountCancel: () => send("/api/app/accounts/connect", "DELETE"),
    accountPage: () => send("/api/app/accounts/page", "POST"),
    accountDrop: id => send("/api/app/accounts/disconnect", "POST", { id }),
    openRouterModels: () => send("/api/app/openrouter/models"),
    plans: fresh => send("/api/app/plans" + (fresh ? "?fresh" : "")),
    localAgain: () => send("/api/app/local", "POST"),
    local: url => send("/api/app/local" + (url ? "?url=" + encodeURIComponent(url) : "")),
    pickFolder: () => send("/api/app/folder", "POST"),
    folders: dir => send("/api/app/folders?dir=" + encodeURIComponent(dir)),
    hosts: look => send("/api/app/hosts" + (look ? "?look" : "")),
    others: id => send("/api/app/others" + (id ? "?id=" + encodeURIComponent(id) : "")),
    pairHost: (address, code) => send("/api/app/hosts/pair", "POST", { address, code }),
    useHost: id => send("/api/app/hosts/use", "POST", { id }),
    dropHost: id => send("/api/app/hosts", "DELETE", { id }),
    host: () => send("/api/app/host"),
    changeHost: what => send("/api/app/host", "PUT", what),
    skills: what => send("/api/app/skills", "POST", what),
    openPage: url => send("/api/app/open", "POST", { url }),
    oc: (path, query) => send("/api/oc" + path + (query || "")),
    ocPost: (path, body, signal) => send("/api/oc" + path, "POST", body === undefined ? {} : body, signal),
    ocPatch: (path, body) => send("/api/oc" + path, "PATCH", body),
    ocPut: (path, body) => send("/api/oc" + path, "PUT", body),
    ocDelete: path => send("/api/oc" + path, "DELETE"),
    dirQuery: dir,
    checked
  };
})();
