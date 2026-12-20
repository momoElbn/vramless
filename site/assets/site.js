// Enhancements only: every page works without them, and with reduced motion most of them stay off.
(() => {
  const reduce = window.matchMedia("(prefers-reduced-motion: reduce)").matches;
  const fine = window.matchMedia("(hover: hover) and (pointer: fine)").matches;
  const $$ = (sel, root = document) => Array.from(root.querySelectorAll(sel));

  // Cards in a grid come in one after the other.
  if (!reduce) {
    for (const grid of $$(".grid, .steps")) {
      $$(":scope > .card", grid).forEach((card, i) => {
        card.classList.add("reveal");
        card.style.setProperty("--d", `${i * 90}ms`);
      });
    }
  }

  // Blocks, meters and terminals react when they scroll into view.
  const ease = (t) => 1 - Math.pow(1 - t, 4);
  const countUp = (el) => {
    if (el.dataset.counted) return; // a section and the card in it both come into view
    el.dataset.counted = "1";
    el.style.setProperty("min-width", `${el.getBoundingClientRect().width}px`); // the box doesn't change size while it counts
    const final = el.textContent;
    const tokens = [...final.matchAll(/\d[\d,]*(?:\.\d+)?/g)];
    if (!tokens.length) return;
    const start = performance.now();
    const duration = 1400;
    const frame = (now) => {
      const t = Math.min((now - start) / duration, 1);
      let out = "";
      let at = 0;
      for (const m of tokens) {
        const target = parseFloat(m[0].replace(/,/g, ""));
        const decimals = (m[0].split(".")[1] || "").length;
        let v = (target * ease(t)).toFixed(decimals);
        if (m[0].includes(",")) v = Number(v).toLocaleString("en-US", { minimumFractionDigits: decimals, maximumFractionDigits: decimals });
        out += final.slice(at, m.index) + v;
        at = m.index + m[0].length;
      }
      el.textContent = t < 1 ? out + final.slice(at) : final;
      if (t < 1) requestAnimationFrame(frame);
    };
    requestAnimationFrame(frame);
  };
  const enter = (el) => {
    el.classList.add("in");
    if (el.classList.contains("terminal")) {
      const lines = el.querySelector("pre").textContent.split("\n").length;
      el.style.setProperty("--lines", String(Math.min(lines, 60)));
      el.classList.add("go");
      setTimeout(() => el.classList.add("done"), lines * 55 + 200);
    }
    if (!reduce) $$(".stat .big span, .stat .foot span[data-source]", el).forEach(countUp);
    if (el.matches("[data-tour]")) tour(el);
  };

  // Modes: each card lights up in turn, then the default one (the card marked sel) stays lit.
  const tour = (grid) => {
    const cards = $$(":scope > .card", grid);
    const rest = cards.find((c) => c.classList.contains("sel")) || cards[0];
    if (reduce) {
      rest.classList.add("lit");
      return;
    }
    grid.classList.add("touring");
    cards.forEach((card, i) => {
      setTimeout(() => {
        cards.forEach((c) => c.classList.toggle("lit", c === card));
      }, 500 + i * 1100);
    });
    setTimeout(() => cards.forEach((c) => c.classList.toggle("lit", c === rest)), 500 + cards.length * 1100);
  };
  const items = $$(".reveal, .meter, .terminal, [data-tour]");
  if (reduce || !("IntersectionObserver" in window)) {
    items.forEach((el) => el.classList.add("in"));
    $$("[data-tour]").forEach(tour);
  } else {
    $$(".terminal").forEach((t) => t.classList.add("armed"));
    const io = new IntersectionObserver(
      (entries) => {
        for (const e of entries) {
          if (e.isIntersecting) {
            enter(e.target);
            io.unobserve(e.target);
          }
        }
      },
      { rootMargin: "0px 0px -8% 0px", threshold: 0.08 },
    );
    items.forEach((el) => io.observe(el));
  }

  // The box under the pointer lights up where the pointer is.
  if (fine && !reduce) {
    document.addEventListener(
      "pointermove",
      (e) => {
        const box = e.target.closest && e.target.closest(".card, .diagram, .table-wrap, .terminal, .callout, .desktop-shot");
        if (box) {
          const r = box.getBoundingClientRect();
          box.style.setProperty("--mx", `${e.clientX - r.left}px`);
          box.style.setProperty("--my", `${e.clientY - r.top}px`);
        }
      },
      { passive: true },
    );

    // The hero's terminal leans toward the pointer and the cards around it drift.
    const stage = document.querySelector(".stage");
    const tilt = stage && stage.querySelector(".tilt");
    if (stage && tilt) {
      stage.addEventListener(
        "pointermove",
        (e) => {
          const r = stage.getBoundingClientRect();
          const x = (e.clientX - r.left) / r.width - 0.5;
          const y = (e.clientY - r.top) / r.height - 0.5;
          tilt.style.setProperty("--ry", `${x * 6}deg`);
          tilt.style.setProperty("--rx", `${-y * 5}deg`);
          stage.style.setProperty("--fx", String(x.toFixed(3)));
          stage.style.setProperty("--fy", String(y.toFixed(3)));
        },
        { passive: true },
      );
      stage.addEventListener("pointerleave", () => {
        for (const [el, props] of [[tilt, ["--rx", "--ry"]], [stage, ["--fx", "--fy"]]]) props.forEach((p) => el.style.removeProperty(p));
      });
    }
  }

  // A copy button on every command block: the lines that start with "$ ".
  for (const cmd of $$(".cmd")) {
    const lines = cmd.textContent.split("\n").filter((l) => l.startsWith("$ ")).map((l) => l.slice(2));
    if (!lines.length || !navigator.clipboard) continue;
    const wrap = document.createElement("div");
    wrap.className = "cmdwrap";
    cmd.replaceWith(wrap);
    wrap.append(cmd);
    const btn = document.createElement("button");
    btn.type = "button";
    btn.className = "copy";
    btn.textContent = "Copy";
    btn.setAttribute("aria-label", "Copy the commands");
    btn.addEventListener("click", async () => {
      try {
        await navigator.clipboard.writeText(lines.join("\n"));
        btn.textContent = "Copied";
      } catch {
        btn.textContent = "Press ⌘C";
      }
      setTimeout(() => (btn.textContent = "Copy"), 1600);
    });
    wrap.append(btn);
  }

  // The theme button: dark is the default, and the choice stays in this browser only.
  const themeBtn = document.querySelector(".theme-toggle");
  if (themeBtn) {
    const root = document.documentElement;
    const meta = document.querySelector('meta[name="theme-color"]');
    const show = (light) => {
      if (light) root.dataset.theme = "light"; else delete root.dataset.theme;
      themeBtn.setAttribute("aria-label", light ? "Switch to dark mode" : "Switch to light mode");
      if (meta) meta.content = light ? "#f6fafb" : "#0a0b0e";
    };
    show(root.dataset.theme === "light");
    themeBtn.addEventListener("click", () => {
      const light = root.dataset.theme !== "light";
      show(light);
      try { localStorage.setItem("theme", light ? "light" : "dark"); } catch (e) { /* storage blocked */ }
    });
  }

  // The menu on narrow screens.
  const toggle = document.querySelector(".nav-toggle");
  const menu = document.getElementById("menu");
  if (toggle && menu) {
    const set = (open) => {
      toggle.setAttribute("aria-expanded", String(open));
      menu.classList.toggle("open", open);
    };
    toggle.addEventListener("click", () => set(toggle.getAttribute("aria-expanded") !== "true"));
    // Tap outside, press Escape, or pick a link (a link to a place on this page): it closes.
    document.addEventListener("click", (e) => {
      if (!menu.contains(e.target) && !toggle.contains(e.target)) set(false);
    });
    document.addEventListener("keydown", (e) => {
      if (e.key === "Escape" && menu.classList.contains("open")) {
        set(false);
        toggle.focus();
      }
    });
    menu.addEventListener("click", (e) => e.target.closest("a") && set(false));
    // Turning the phone sideways must not leave the sheet open on a wide layout.
    window.matchMedia("(min-width: 721px)").addEventListener("change", () => set(false));
  }

  // The nav gets a hairline once the page scrolls, and a progress bar where the browser can't do it in CSS.
  const nav = document.querySelector(".nav");
  const bar = document.querySelector(".progress");
  const native = window.CSS && CSS.supports("animation-timeline: scroll()");
  const onScroll = () => {
    if (nav) nav.classList.toggle("scrolled", window.scrollY > 8);
    if (bar && !native) {
      const max = document.documentElement.scrollHeight - window.innerHeight;
      bar.style.setProperty("transform", `scaleX(${max > 0 ? Math.min(window.scrollY / max, 1) : 0})`);
    }
  };
  window.addEventListener("scroll", onScroll, { passive: true });
  onScroll();
})();
