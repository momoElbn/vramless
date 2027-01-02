// GitHub: issues and pull requests, each one step from its task. Read with the person's own gh.
(() => {
  const S = VR.state, h = VR.h, I = VR.icon;
  // How a check stands, as a sign: an orange circle that turns while it runs.
  VR.checkMark = is => h("span", { class: "ci " + is, "aria-hidden": "true" }, { pass: I("check", 11), fail: I("x", 11), cancelled: I("x", 11) }[is]);
  const check = c => {
    const is = VR.checkIs(c), since = is === "running" && Date.parse(c.started) > 0 ? Date.parse(c.started) : null, page = /^https:/.test(c.url || "");
    return h("button", { class: "check", disabled: !page, title: (c.workflow ? c.workflow + " / " : "") + c.name + (page ? "\nOpen its log on GitHub" : ""), onclick: () => VR.openPage(c.url) }, VR.checkMark(is),
      h("span", { class: "grow cut" }, c.workflow && h("span", { class: "faint" }, c.workflow, " / "), c.name), h("span", { class: "num " + (is === "running" ? "going" : is === "fail" ? "bad" : "faint"), "data-since": since }, VR.checkSays(c, Date.now())));
  };
  // All checks of a pull request in one box. It is shut when there is nothing to see: all of them passed.
  VR.checksBox = p => {
    if (!p.checks.length) return null;
    const all = VR.checksOf(p.checks), id = VR.ghId(p), open = S.checksOpen[id] ?? all.is !== "pass";
    return h("section", { class: "ci-box", "aria-label": "Checks" },
      h("button", { class: "ci-top", "aria-expanded": String(open), onclick: () => VR.set({ checksOpen: { ...S.checksOpen, [id]: !open } }) }, VR.checkMark(all.is),
        h("span", { class: "grow" }, h("b", {}, all.title), h("div", { class: "sub" }, all.sub)), h("span", { class: "turn" }, I("chevron-right", 13))),
      h("div", { class: "ci-bar", "aria-hidden": "true" }, all.parts.map(([is, n]) => h("i", { class: is, style: `flex-grow:${n}` }))),
      open && h("div", { class: "ci-list", "data-scroll": "checks-" + id }, all.list.map(check)));
  };
  VR.copyLink = p => VR.copyBtn("Copy the link of the pull request", p.url);
  // The title and the description, being written.
  VR.pullEditor = p => {
    const e = S.edit, save = () => VR.savePull(p), keys = x => { if (x.key === "Enter" && VR.mod(x)) { x.preventDefault(); save(); } };
    return h("div", { class: "pr-edit" },
      h("label", {}, "Title", h("input", { class: "field", "data-key": "edit-title", value: e.title, disabled: e.busy, oninput: x => { S.edit.title = x.target.value; }, onkeydown: keys })),
      h("label", {}, "Description", h("textarea", { class: "field", "data-key": "edit-body", rows: Math.max(8, Math.min(22, e.was.body.split("\n").length + 2)), value: e.body, disabled: e.busy, oninput: x => { S.edit.body = x.target.value; }, onkeydown: keys })),
      e.error && h("p", { class: "err" }, e.error),
      h("div", { class: "row" }, h("button", { class: "btn primary", disabled: e.busy, title: `Save on GitHub (${VR.keyName("Enter")})`, onclick: save }, e.busy ? "Saving" : "Save"), h("button", { class: "btn plain", disabled: e.busy, onclick: () => VR.set({ edit: null }) }, "Cancel")));
  };
  VR.editing = p => !!S.edit && S.edit.id === VR.ghId(p);
  // The description, whose boxes can be ticked, under a line that says how many are.
  VR.pullText = (p, cls) => {
    const t = VR.ticked(p.body);
    return h("section", { class: "pr-text " + cls }, h("div", { class: "pr-text-top" }, h("span", { class: "grow" }, "Description", t.all > 0 && h("span", { class: "num " + (t.done === t.all ? "good" : "faint") }, `${t.done} of ${t.all} done`)),
      h("button", { class: "btn small", title: "Edit the title and the description", onclick: () => VR.editPull(p) }, I("edit", 13), "Edit")),
    p.body ? VR.still(p.body, "div", { class: "msg" }, () => VR.renderChecklist(p.body, (at, on) => VR.tickPull(p, at, on))) : h("p", { class: "faint" }, "No description."));
  };
  VR.prState = p => h("span", { class: "pr state " + VR.prKind(p) }, I(VR.prIcon(p), 13), p.draft && p.state === "open" ? "Draft" : p.state[0].toUpperCase() + p.state.slice(1));
  // Merging asks once more, on the same button.
  VR.mergeButton = p => {
    const key = "merge-" + p.repo + p.n, sure = S.confirm === key, busy = S.busy === key;
    return h("button", { class: "btn primary", disabled: !p.mergeable || busy, onclick: () => sure ? VR.merge(p, key) : VR.set({ confirm: key }) }, busy ? "Merging" : sure ? `Merge into ${p.into}?` : "Merge");
  };

  // The one button that lets the app read GitHub again.
  VR.githubFix = gh => {
    const git = VR.program("git");
    const [text, fn, busy] = gh && gh.sign_in ? ["Connect GitHub", VR.connectGitHub] : gh && gh.problem && git && git.state !== "ready" ? [git.state === "installing" ? "Installing git" : "Install git", () => VR.installProgram("git"), git.state === "installing"] : [];
    return text ? h("div", { style: "padding:12px 10px" }, h("button", { class: "btn", disabled: busy, onclick: fn }, text)) : null;
  };

  VR.views.github = () => {
    const gh = S.github, prs = S.tab === "prs", { all, one: x } = VR.ghShown(S), id = VR.ghId;
    const task = i => prs ? Object.values(S.tasks).find(t => VR.pullOf(S, t) === i) : VR.taskOfIssue(S, i);
    const list = h("div", { class: "gh-list", "data-scroll": "gh-" + S.tab },
      h("div", { class: "gh-top" }, VR.seg("Show", [["issues", "Issues"], ["prs", "Pull requests"]], S.tab, v => VR.set({ tab: v })),
        VR.menu({ key: "repo", label: "Repository", bare: true, value: S.repo, pick: v => VR.set({ repo: v }), options: [{ id: "", name: "All repositories" }, ...((gh && gh.repos) || []).map(r => ({ id: r.repo, name: r.repo.split("/")[1] }))] })),
      all.map(i => h("button", { class: "gh" + (x === i ? " on" : ""), "aria-pressed": String(x === i), onclick: () => VR.set({ pick: { ...S.pick, [S.tab]: id(i) }, confirm: null }) },
        h("span", { class: prs ? "pr " + VR.prKind(i) : "faint" }, I(prs ? VR.prIcon(i) : "issue", 15)),
        h("span", { class: "grow" }, h("div", { class: "cut" }, i.title), h("div", { class: "sub cut" }, `${i.repo.split("/")[1]} #${i.n} · ${VR.ago(Date.parse(i.updated))}`, i.labels && i.labels.length > 0 && " · " + i.labels.join(", "))))),
      !all.length && h("p", { class: "note", style: "padding:0 10px" }, !gh ? "Asking GitHub…" : gh.problem || "Nothing here."), !all.length && VR.githubFix(gh));
    const own = x && task(x);
    const fact = (name, ...is) => h("div", { class: "fact" }, h("span", { class: "faint" }, name), h("span", { class: "grow" }, ...is));
    const go = x && (own ? h("button", { class: "btn", onclick: () => VR.openTask(own.id, prs ? "pr" : null) }, "Open its task") : !prs && h("button", { class: "btn primary", disabled: S.busy === "issue", onclick: () => VR.fromIssue(x) }, "Start a task"));
    // The text in the middle, and what there is to know and to do next to it.
    const one = h("div", { class: "body", "data-scroll": "gh-one-" + (x ? id(x) : "") }, x && h("div", { class: "gh-one" },
      h("div", { class: "gh-head" }, prs && VR.prState(x), h("h1", {}, x.title)),
      h("div", { class: "gh-side" }, go,
        fact("Repository", h("button", { class: "quiet", title: "Open on GitHub", onclick: () => VR.openPage(x.url) }, `${x.repo.split("/")[1]} #${x.n}`), prs && VR.copyLink(x)),
        fact("Updated", VR.ago(Date.parse(x.updated))),
        !prs && x.labels && x.labels.length > 0 && fact("Labels", x.labels.join(", ")),
        prs && [fact("Branch", x.branch), fact("Into", x.into), fact("Changes", VR.delta(x.add, x.del)), x.state === "open" && x.review && fact("Review", x.review)]),
      prs ? h("div", { class: "gh-text" }, VR.checksBox(x), VR.editing(x) ? VR.pullEditor(x) : VR.pullText(x, ""))
        : h("div", { class: "msg gh-text" }, x.body ? VR.renderText(x.body) : h("p", { class: "faint" }, "No description."))));
    return { title: "GitHub", body: h("div", { class: "gh-page" }, list, one) };
  };
})();
