// Dark is the default. This runs before the page paints, so a saved "light" never flashes dark.
try { if (localStorage.getItem("theme") === "light") document.documentElement.dataset.theme = "light"; } catch (e) { /* storage blocked: stay dark */ }
