// The agent's Markdown. VR.markdown makes a tree of [tag, props, ...kids] out of it, without a DOM,
// so that the test can read it; VR.renderText makes elements. Text only ever goes in as text nodes.
globalThis.VR = globalThis.VR || {};
(() => {
  // ---- the words of a line: code, links, bold, italics, struck out.
  const INLINE = new RegExp([
    /(`+)([^`]|[^`][\s\S]*?[^`])\1(?!`)/, // 1, 2: code
    /\\([\\`*_{}[\]()#+\-.!|~<>])/, // 3: a sign that is only itself
    /!\[((?:[^[\]\n]|\[[^[\]\n]*\])*)\]\(\s*(?:<([^<>\n]+)>|([^\s<>()](?:[^<>()\n]|\([^<>()\n]*\))*?))(?:\s+"[^"\n]*")?\s*\)/, // 4, 5, 6: ![text](file), which may have spaces
    /!?\[((?:[^[\]\n]|\[[^[\]\n]*\])*)\]\(\s*<?([^\s<>()]*(?:\([^\s<>()]*\)[^\s<>()]*)*)>?(?:\s+"[^"\n]*")?\s*\)/, // 7, 8: [text](address)
    /<(https?:\/\/[^\s<>]+)>/, // 9
    /(https?:\/\/[^\s<>`]*[^\s<>`.,;:!?"'*_)\]}|])/, // 10
    /\*\*(?=\S)([\s\S]*?\S)\*\*/, // 11
    /__(?=\S)([\s\S]*?\S)__/, // 12
    /~~(?=\S)([\s\S]*?\S)~~/, // 13
    /\*(?=[^\s*])([^*]*[^\s*])\*(?!\*)/, // 14
    /_(?=[^\s_])([^_]*[^\s_])_/ // 15
  ].map(r => r.source).join("|"), "g");
  const isWord = c => !!c && /[\p{L}\p{N}_]/u.test(c);
  const isPage = url => /^https?:\/\/[^\s/]/i.test(url);
  const inline = (s, linked) => {
    const out = [], re = new RegExp(INLINE.source, "g"), put = x => { const n = out.length - 1; if (typeof x === "string" && typeof out[n] === "string") out[n] += x; else out.push(x); };
    let last = 0, m;
    while ((m = re.exec(s))) {
      const start = m.index, under = m[12] != null || m[15] != null;
      // snake_case isn't in italics
      if (under && (isWord(s[start - 1]) || isWord(s[re.lastIndex]))) { re.lastIndex = start + 1; continue; }
      if (start > last) put(s.slice(last, start));
      last = re.lastIndex;
      if (m[2] != null) put(["code", {}, m[2].replace(/^ (.*[^ ].*) $/s, "$1").replace(/\n/g, " ")]);
      else if (m[3] != null) put(m[3]);
      else if (m[5] != null || m[6] != null) { // a file to show; a picture on the web is a link
        const at = m[5] ?? m[6], words = m[4] || at;
        put(linked ? words : isPage(at) ? ["a", { page: at }, words] : ["show", { file: at }, m[4] || at.split(/[\\/]/).pop()]);
      } else if (m[7] != null) { // a file of the project isn't a page: its name is shown
        const kids = m[7] ? inline(m[7], true) : [m[8]];
        if (isPage(m[8]) && !linked) put(["a", { page: m[8] }, ...kids]); else kids.forEach(put);
      } else if (m[9] != null || m[10] != null) put(linked ? m[9] || m[10] : ["a", { page: m[9] || m[10] }, m[9] || m[10]]);
      else put([m[11] != null || m[12] != null ? "b" : m[13] != null ? "s" : "em", {}, ...inline(m[11] ?? m[12] ?? m[13] ?? m[14] ?? m[15], linked)]);
    }
    if (last < s.length) put(s.slice(last));
    return out;
  };

  // ---- the blocks: code, headings, lists in lists, quotes, tables, rules and paragraphs.
  const FENCE = /^(\s*)(`{3,}|~{3,})\s*([^\s`{]*)[^`]*$/, HEAD = /^ {0,3}#{1,6}\s+(.*?)\s*#*$/, RULE = /^ {0,3}(?:(?:-\s*){3,}|(?:\*\s*){3,}|(?:_\s*){3,})$/;
  const ITEM = /^(\s*)(?:([-*+])|(\d{1,9})[.)])(\s+|$)/, QUOTE = /^ {0,3}> ?/, DASHES = /^\s*\|?\s*:?-+:?\s*(?:\|\s*:?-+:?\s*)*\|?\s*$/;
  const isTable = (lines, i) => lines[i].includes("|") && i + 1 < lines.length && lines[i + 1].includes("-") && DASHES.test(lines[i + 1]) && cells(lines[i]).length === cells(lines[i + 1]).length;
  const cells = line => {
    const out = [""], s = line.trim().replace(/^\|/, "").replace(/([^\\]|^)\|$/, "$1");
    let code = false;
    for (let i = 0; i < s.length; i++) {
      if (s[i] === "\\" && s[i + 1] === "|") { out[out.length - 1] += "|"; i++; continue; }
      if (s[i] === "`") code = !code;
      if (s[i] === "|" && !(code && s.indexOf("`", i) > 0)) out.push(""); else out[out.length - 1] += s[i];
    }
    return out.map(c => c.trim());
  };
  const indent = l => l.match(/^\s*/)[0].replace(/\t/g, "    ").length;
  const cut = (l, n) => { let i = 0; for (let w = 0; i < l.length && w < n && /\s/.test(l[i]); i++) w += l[i] === "\t" ? 4 : 1; return l.slice(i); };
  function blocks(lines) {
    const out = [];
    let i = 0;
    while (i < lines.length) {
      const line = lines[i];
      if (!line.trim()) { i++; continue; }
      let m = line.match(FENCE);
      if (m) {
        const [, pad, fence, lang] = m, body = [], ends = l => { const t = l.trim(); return t.length >= fence.length && t.split("").every(c => c === fence[0]); };
        for (i++; i < lines.length && !ends(lines[i]); i++) body.push(cut(lines[i], pad.length));
        i++;
        out.push(["src", { lang: lang.toLowerCase(), text: body.join("\n") }]);
        continue;
      }
      if ((m = line.match(HEAD))) { out.push(["h3", {}, ...inline(m[1])]); i++; continue; }
      if (RULE.test(line)) { out.push(["hr", {}]); i++; continue; }
      if (QUOTE.test(line)) {
        const body = [];
        for (; i < lines.length && QUOTE.test(lines[i]); i++) body.push(lines[i].replace(QUOTE, ""));
        out.push(["blockquote", {}, ...blocks(body)]);
        continue;
      }
      if (isTable(lines, i)) {
        const side = cells(lines[i + 1]).map(c => /^:.*:$/.test(c) ? "mid" : /:$/.test(c) ? "r" : null), row = (tag, l) => ["tr", {}, ...side.map((cls, n) => [tag, cls ? { class: cls } : {}, ...inline(cells(l)[n] || "")])];
        const head = row("th", line), body = [];
        for (i += 2; i < lines.length && lines[i].trim() && lines[i].includes("|"); i++) body.push(row("td", lines[i]));
        out.push(["table", {}, ["thead", {}, head], ["tbody", {}, ...body]]);
        continue;
      }
      if ((m = line.match(ITEM))) {
        const base = indent(line), numbered = !!m[3], items = [];
        while (i < lines.length && (m = lines[i].match(ITEM)) && !!m[3] === numbered && indent(lines[i]) <= base + 1 && !RULE.test(lines[i])) {
          const body = [lines[i].slice(m[0].length)], in_ = base + 2;
          let blank = false;
          for (i++; i < lines.length; i++) {
            if (!lines[i].trim()) { blank = true; body.push(""); continue; }
            const deep = indent(lines[i]) >= in_;
            if (!deep && (blank || ITEM.test(lines[i]) || FENCE.test(lines[i]) || HEAD.test(lines[i]) || QUOTE.test(lines[i]) || RULE.test(lines[i]))) break;
            blank = false;
            body.push(deep ? cut(lines[i], Math.min(indent(lines[i]), Math.max(in_, base + m[0].trimStart().length))) : lines[i]);
          }
          const box = body[0].match(/^\[([ xX])\](?:\uE000(\d+)\uE001)?\s+/);
          if (box) body[0] = body[0].slice(box[0].length);
          const kids = blocks(body).flatMap((b, n) => n === 0 && b[0] === "p" ? b.slice(2) : [b]); // its first words need no paragraph
          items.push(["li", box ? { class: "todo" } : {}, ...(box ? [["mark", { done: box[1] !== " ", ...(box[2] && { at: Number(box[2]) }) }]] : []), ...kids]);
        }
        const first = numbered && Number(line.match(ITEM)[3]);
        out.push([numbered ? "ol" : "ul", numbered && first !== 1 ? { start: first } : {}, ...items]);
        continue;
      }
      const para = [];
      for (; i < lines.length && lines[i].trim() && !(para.length && (FENCE.test(lines[i]) || HEAD.test(lines[i]) || RULE.test(lines[i]) || QUOTE.test(lines[i]) || ITEM.test(lines[i]) || isTable(lines, i))); i++) para.push(lines[i]);
      out.push(["p", {}, ...inline(para.join("\n").trim())]);
    }
    return out;
  }
  VR.markdown = text => blocks(String(text || "").replace(/\r/g, "").split("\n"));
  // The same, and each box to tick says which line it is on: the line is written into it before the text
  // is read, and taken out where that turned out to be code.
  const BOX = /^((?:\s*>)*\s*(?:(?:[-*+]|\d{1,9}[.)])\s+)+\[)([ xX])(\])(?=\s+\S)/;
  VR.checklist = text => {
    const plain = n => typeof n === "string" ? n.replace(/\uE000\d+\uE001/g, "") : [n[0], n[1].text ? { ...n[1], text: plain(n[1].text) } : n[1], ...n.slice(2).map(plain)];
    return VR.markdown(String(text || "").split("\n").map((l, i) => l.replace(BOX, `$1$2$3\uE000${i}\uE001`)).join("\n")).map(plain);
  };
  // The text with the box on that line ticked, or no longer. null when there is none.
  VR.tickAt = (text, at, on) => { const lines = String(text || "").split("\n"); if (!BOX.test(lines[at] || "")) return null; lines[at] = lines[at].replace(BOX, `$1${on ? "x" : " "}$3`); return lines.join("\n"); };
  // How much of a checklist is done: {done, all}.
  VR.ticked = text => { const out = { done: 0, all: 0 }, look = n => { if (typeof n === "string") return; if (n[0] === "mark") { out.all++; if (n[1].done) out.done++; } n.slice(2).forEach(look); }; VR.markdown(text).forEach(look); return out; };

  // ---- code in colors. Words, strings, numbers and comments, by the family of the language:
  // enough to read it by, not a parser. A language it doesn't know stays plain.
  const words = s => new Set(s.split(" "));
  const C = String.raw`\/\/[^\n]*|\/\*[\s\S]*?(?:\*\/|$)`, HASH = String.raw`#[^\n]*`, DQ = String.raw`"(?:[^"\\\n]|\\[\s\S])*"?`, SQ = String.raw`'(?:[^'\\\n]|\\[\s\S])*'?`, BQ = "`(?:[^`\\\\]|\\\\[\\s\\S])*`?", RAW = "`[^`]*`?", PY = String.raw`"""[\s\S]*?(?:"""|$)|'''[\s\S]*?(?:'''|$)`;
  const FAMILY = {
    js: [C, [BQ, DQ, SQ], "as async await break case catch class const continue debugger declare default delete do else enum export extends false finally for from function get if implements import in instanceof interface keyof let namespace new null of private protected public readonly return satisfies set static super switch this throw true try type typeof undefined var void while with yield"],
    go: [C, [RAW, DQ, SQ], "any bool break byte case chan const continue default defer else error fallthrough false float32 float64 for func go goto if import int int32 int64 interface iota map nil package range return rune select string struct switch true type uint uint32 uint64 var"],
    py: [HASH, [PY, DQ, SQ], "False None True and as assert async await break case class continue def del elif else except finally for from global if import in is lambda match nonlocal not or pass raise return self try while with yield"],
    rust: [C, [DQ, String.raw`'(?:[^'\\\n]|\\[^\n]{1,8})'`], "Err None Ok Option Result Self Some String Vec as async await bool break const continue crate dyn else enum extern false fn for i32 i64 if impl in let loop match mod move mut pub ref return self static str struct super trait true type u32 u64 u8 unsafe use usize where while"],
    c: [C, [DQ, SQ], "abstract auto bool boolean break byte case catch char class const constexpr continue default delete do double else enum explicit export extends extern false final finally float for foreach func fun goto guard if implements import in include inline int interface internal is let long namespace new nil null nullptr object operator override package private protected public readonly record return sealed short signed sizeof static string struct super switch template this throw throws true try typedef typename union unsigned using val var virtual void volatile when where while"],
    sh: [HASH, [DQ, String.raw`'[^']*'?`], "case do done elif else esac exit export fi for function if in local return set then until while"],
    sql: [String.raw`--[^\n]*|\/\*[\s\S]*?(?:\*\/|$)`, [SQ, DQ], "add all alter and as asc begin between by case check column commit constraint create cross default delete desc distinct drop else end exists foreign from full group having if in index inner insert into is join key left like limit not null offset on or order outer primary references returning right rollback select set table then union unique update values view when where with"],
    conf: [HASH, [PY, DQ, SQ], "false no null off on true yes"],
    css: [String.raw`\/\*[\s\S]*?(?:\*\/|$)`, [DQ, SQ], "important media supports keyframes import var calc"],
    json: [C, [DQ], "true false null"]
  };
  const NAMES = { js: "js javascript jsx ts typescript tsx mjs cjs vue svelte", go: "go golang", py: "py python python3 rb ruby gd", rust: "rust rs", c: "c h cpp c++ cc hpp cs csharp java kotlin kt kts swift php dart scala zig proto groovy gradle", sh: "sh bash zsh shell fish console dockerfile docker makefile make mk ps1 powershell",
    sql: "sql", conf: "yaml yml toml ini conf cfg tf hcl env properties", css: "css scss less sass", json: "json jsonc json5" };
  const familyOf = Object.fromEntries(Object.entries(NAMES).flatMap(([f, names]) => names.split(" ").map(n => [n, f])));
  const RULES = {};
  const rulesOf = f => RULES[f] = RULES[f] || { re: new RegExp(`(${FAMILY[f][0]})|(${FAMILY[f][1].join("|")})|(\\b(?:0[xXbBoO][\\da-fA-F_]+|\\d[\\d_]*(?:\\.\\d+)?(?:[eE][+-]?\\d+)?)\\b)|([\\p{L}_$][\\p{L}\\p{N}_$]*)`, "gu"), words: words(FAMILY[f][2]) };
  // The language of a file, by its name.
  VR.langOf = file => { const name = String(file || "").split(/[\\/]/).pop().toLowerCase(); return familyOf[name] ? name : name.split(".").pop(); };
  // [text or [class, text]]: k a word of the language, s a string, n a number, c a comment, f a name that is called or set.
  VR.paint = (code, lang) => {
    if (lang === "diff" || lang === "patch") return code.split("\n").flatMap((l, i) => [...(i ? ["\n"] : []), /^\+/.test(l) ? ["add", l] : /^-/.test(l) ? ["del", l] : /^@@/.test(l) ? ["c", l] : l]);
    const f = familyOf[lang];
    if (!f || code.length > 60000) return [code];
    const { re, words: known } = rulesOf(f), out = [], put = (cls, t) => { const n = out.length - 1; if (cls) out.push([cls, t]); else if (typeof out[n] === "string") out[n] += t; else out.push(t); };
    const keyed = f === "json" || f === "conf";
    let last = 0, m;
    re.lastIndex = 0;
    while ((m = re.exec(code))) {
      if (m.index > last) put(null, code.slice(last, m.index));
      last = re.lastIndex;
      // "#" starts a comment only after a space: a shell's $# and a color aren't one
      if (m[1] && m[1][0] === "#" && m.index && !/\s/.test(code[m.index - 1])) { put(null, "#"); last = re.lastIndex = m.index + 1; continue; }
      const next = code.slice(last, last + 12), key = keyed && /^\s*[:=]/.test(next);
      if (m[1]) put("c", m[1]);
      else if (m[2]) put(key ? "f" : "s", m[2]);
      else if (m[3]) put("n", m[3]);
      else put(key ? "f" : known.has(f === "sql" ? m[4].toLowerCase() : m[4]) ? "k" : !keyed && f !== "sh" && next[0] === "(" ? "f" : null, m[4]);
    }
    if (last < code.length) put(null, code.slice(last));
    return out;
  };

  // ---- a picture, a video or a page that the agent shows (internal/app/show.go). dir is the task's
  // folder; without one, or while the words are still coming, only its name is there.
  let dir = null, tick = null; // tick(line, on): what a click on a box does
  const shown = (file, name) => {
    const h = VR.h, at = dir, line = (...more) => h("span", { class: "no-show" }, VR.icon("image", 14), h("span", { class: "cut", title: file }, name), more);
    if (!at) return line();
    const box = h("span", { class: "show" }, line());
    box.itself = true;
    // A conversation stays at its end when what is in it grows.
    const put = (...kids) => { const f = box.closest("[data-scroll]"), end = f && f.scrollHeight - f.scrollTop - f.clientHeight < 40; box.replaceChildren(...kids); if (end) f.scrollTop = f.scrollHeight; };
    const sorry = why => put(line(h("span", { class: "faint" }, why)));
    const reveal = !VR.hostNow(VR.state) && VR.iconBtn("folder", "Show in the folder", () => VR.api.reveal(at, file).catch(e => VR.toast(e.message)));
    const under = (...more) => h("span", { class: "cap" }, h("span", { class: "grow cut", title: file }, name), more, reveal || "");
    VR.api.show(at, file).then(async f => {
      if (f.kind === "image") {
        const img = h("img", { src: f.url, alt: name, title: "Click to see it larger", onclick: () => img.classList.toggle("big") });
        try { await img.decode(); } catch { return sorry("This picture can't be read."); }
        put(img, under());
      } else if (f.kind === "video") put(h("video", { src: f.url, controls: true, preload: "metadata", playsinline: true, "aria-label": name, onerror: () => sorry("This video can't be played here.") }), under());
      else {
        const page = h("iframe", { src: f.url, sandbox: "allow-scripts", title: name }); // no app, no network: its own policy says so too
        const size = h("button", { class: "btn small", onclick: () => { size.textContent = page.classList.toggle("big") ? "Smaller" : "Larger"; } }, "Larger");
        put(page, under(size));
      }
    }, e => sorry(e.message[0].toUpperCase() + e.message.slice(1) + "."));
    return box;
  };

  // ---- elements
  VR.painted = (code, lang) => VR.paint(code, lang).map(p => typeof p === "string" ? p : VR.h("span", { class: "c-" + p[0] }, p[1]));
  VR.copyBtn = (label, text) => VR.h("button", { class: "copy", "aria-label": label, title: label, onclick: e => VR.copy(text, e.currentTarget) }, VR.icon("copy", 14), VR.icon("check", 14));
  const element = n => {
    if (typeof n === "string") return n;
    const [tag, props, ...kids] = n, h = VR.h;
    if (tag === "src") return h("div", { class: "src" }, h("div", { class: "bar-top" }, h("span", { class: "grow" }, props.lang), VR.copyBtn("Copy the code", props.text)), h("pre", {}, h("code", {}, VR.painted(props.text, props.lang))));
    if (tag === "a") return h("a", { role: "link", tabindex: 0, title: props.page, onclick: () => VR.openPage(props.page), onkeydown: e => { if (e.key === "Enter") VR.openPage(props.page); } }, kids.map(element));
    if (tag === "show") return shown(props.file, kids[0]);
    if (tag === "mark" && tick && props.at != null) { const does = tick; return h("button", { class: "tick can" + (props.done ? " on" : ""), role: "checkbox", "aria-checked": String(props.done), "aria-label": props.done ? "Done" : "To do", onclick: () => does(props.at, !props.done) }, props.done && VR.icon("check", 11)); }
    if (tag === "mark") return h("span", { class: "tick" + (props.done ? " on" : ""), role: "img", "aria-label": props.done ? "Done" : "To do" }, props.done && VR.icon("check", 11));
    if (tag === "table") return h("div", { class: "table" }, h("table", {}, kids.map(element)));
    return h(tag, props, kids.map(element));
  };
  VR.renderText = (text, place) => { dir = place || null; try { return VR.markdown(text).map(element); } finally { dir = null; } };
  VR.renderChecklist = (text, does) => { tick = does; try { return VR.checklist(text).map(element); } finally { tick = null; } };
})();
