// QRTrail dashboard. Vanilla JS with no build step. All server-provided
// text is inserted with textContent, never innerHTML.
(function () {
  "use strict";

  const state = { csrf: null, user: null, baseURL: "" };
  const app = document.getElementById("app");
  const nav = document.getElementById("nav");

  // ---- helpers ----

  function el(tag, attrs, ...children) {
    const node = document.createElement(tag);
    for (const [k, v] of Object.entries(attrs || {})) {
      if (v === undefined || v === null || v === false) continue;
      if (k === "class") node.className = v;
      else if (k.startsWith("on")) node.addEventListener(k.slice(2), v);
      else if (k === "value") node.value = v;
      else node.setAttribute(k, v === true ? "" : String(v));
    }
    for (const c of children.flat()) {
      if (c === null || c === undefined || c === false) continue;
      node.append(c instanceof Node ? c : document.createTextNode(String(c)));
    }
    return node;
  }

  async function api(method, path, body) {
    const headers = { Accept: "application/json" };
    if (body !== undefined) headers["Content-Type"] = "application/json";
    if (method !== "GET" && state.csrf) headers["X-CSRF-Token"] = state.csrf;
    const res = await fetch("/api/v1" + path, {
      method,
      headers,
      credentials: "same-origin",
      body: body === undefined ? undefined : JSON.stringify(body),
    });
    if (res.status === 204) return null;
    let data = null;
    try { data = await res.json(); } catch (_) { /* non-JSON error */ }
    if (!res.ok) {
      const err = new Error((data && data.error && data.error.message) || ("Request failed (" + res.status + ")"));
      err.status = res.status;
      throw err;
    }
    return data;
  }

  function fmt(n) {
    return n === null || n === undefined ? "—" : Number(n).toLocaleString();
  }

  function fmtTime(s) {
    if (!s) return "—";
    const d = new Date(s);
    return isNaN(d) ? s : d.toLocaleString();
  }

  function show(...nodes) {
    app.replaceChildren(...nodes);
  }

  function errorBox(err) {
    return el("p", { class: "error", role: "alert" }, err.message || String(err));
  }

  function setNav(items) {
    nav.replaceChildren(...items.map(([label, href]) => el("a", { href }, label)));
    if (state.user) {
      nav.append(el("button", { class: "secondary", onclick: logout }, "Sign out"));
    }
  }

  async function logout() {
    try { await api("POST", "/auth/logout"); } catch (_) { /* ignore */ }
    state.csrf = null;
    state.user = null;
    location.hash = "#/login";
    route();
  }

  function stat(label, value) {
    return el("div", { class: "card stat" },
      el("div", { class: "value" }, fmt(value)),
      el("div", { class: "label" }, label));
  }

  // ---- auth screens ----

  async function setupScreen() {
    const token = el("input", { name: "setup_token", required: true, autocomplete: "off", spellcheck: "false" });
    const user = el("input", { name: "username", required: true, minlength: 3, maxlength: 64, autocomplete: "username" });
    const pass = el("input", { name: "password", type: "password", required: true, minlength: 12, autocomplete: "new-password" });
    const msg = el("div");
    const form = el("form", {
      class: "card",
      onsubmit: async (e) => {
        e.preventDefault();
        msg.replaceChildren();
        try {
          await api("POST", "/setup", { setup_token: token.value, username: user.value, password: pass.value });
          const data = await api("POST", "/auth/login", { username: user.value, password: pass.value });
          state.csrf = data.csrf_token;
          await loadMe();
          location.hash = "#/";
          route();
        } catch (err) { msg.replaceChildren(errorBox(err)); }
      },
    },
      el("h1", {}, "Set up QRTrail"),
      el("p", { class: "muted" }, "Enter the one-time setup token printed in the server log, then create the administrator account. The token expires after one hour."),
      el("label", {}, "Setup token", token),
      el("label", {}, "Administrator username", user),
      el("label", {}, "Password (12+ characters)", pass),
      el("div", { class: "actions" }, el("button", { type: "submit" }, "Create administrator")),
      msg);
    setNav([]);
    show(form);
  }

  function loginScreen() {
    const user = el("input", { name: "username", required: true, autocomplete: "username" });
    const pass = el("input", { name: "password", type: "password", required: true, autocomplete: "current-password" });
    const msg = el("div");
    const form = el("form", {
      class: "card",
      onsubmit: async (e) => {
        e.preventDefault();
        msg.replaceChildren();
        try {
          const data = await api("POST", "/auth/login", { username: user.value, password: pass.value });
          state.csrf = data.csrf_token;
          await loadMe();
          location.hash = "#/";
          route();
        } catch (err) { msg.replaceChildren(errorBox(err)); }
      },
    },
      el("h1", {}, "Sign in"),
      el("label", {}, "Username", user),
      el("label", {}, "Password", pass),
      el("div", { class: "actions" }, el("button", { type: "submit" }, "Sign in")),
      msg);
    setNav([]);
    show(form);
  }

  async function loadMe() {
    state.user = await api("GET", "/auth/me");
    if (state.user.csrf_token) state.csrf = state.user.csrf_token;
    const sys = await api("GET", "/system/status");
    state.baseURL = sys.redirect_base_url;
  }

  // ---- overview ----

  async function overviewScreen() {
    const [camps, totals] = await Promise.all([api("GET", "/campaigns"), api("GET", "/analytics")]);
    setNav([["Overview", "#/"], ["Settings", "#/settings"]]);

    const createMsg = el("div");
    const name = el("input", { name: "name", required: true, maxlength: 120 });
    const dest = el("input", { name: "destination", type: "url", required: true, placeholder: "https://example.com/offer" });
    const desc = el("input", { name: "description", maxlength: 2000 });
    const create = el("form", {
      onsubmit: async (e) => {
        e.preventDefault();
        createMsg.replaceChildren();
        try {
          const c = await api("POST", "/campaigns", { name: name.value, destination: dest.value, description: desc.value });
          location.hash = "#/campaigns/" + c.id;
        } catch (err) { createMsg.replaceChildren(errorBox(err)); }
      },
    },
      el("label", {}, "Campaign name", name),
      el("label", {}, "Default destination (https)", dest),
      el("label", {}, "Description", desc),
      el("div", { class: "actions" }, el("button", { type: "submit" }, "Create campaign")),
      createMsg);

    const t = totals.totals;
    const rows = camps.items.map((c) => el("tr", {},
      el("td", {}, el("a", { href: "#/campaigns/" + c.id }, c.name), el("div", { class: "muted mono" }, c.slug)),
      el("td", {}, el("span", { class: "pill " + c.status }, c.status)),
      el("td", { class: "num" }, fmt(c.code_count)),
      el("td", { class: "num" }, fmt(c.request_count))));

    show(
      el("h1", {}, "Overview"),
      el("div", { class: "grid" },
        stat("Link opens (all time)", t.requests),
        stat("Likely human opens", t.likely_human_opens),
        stat("Suspected automation", t.suspected_automation),
        stat("Codes", camps.items.reduce((n, c) => n + c.code_count, 0))),
      el("p", { class: "muted" }, "Counts are link opens, not unique people. Bot and preview filtering is approximate."),
      el("h2", {}, "Campaigns"),
      camps.items.length
        ? el("div", { class: "card" }, el("table", {},
            el("thead", {}, el("tr", {}, el("th", {}, "Campaign"), el("th", {}, "Status"), el("th", { class: "num" }, "Codes"), el("th", { class: "num" }, "Opens"))),
            el("tbody", {}, rows)))
        : el("p", { class: "muted" }, "No campaigns yet. Create one below."),
      el("h2", {}, "New campaign"),
      el("div", { class: "card" }, create));
  }

  // ---- campaign detail ----

  // Bars are rendered with explicit heights set through the CSSOM so that a
  // strict style-src policy still applies.
  function dailyBars(series) {
    if (!series.length) return el("p", { class: "muted" }, "No opens in this period yet.");
    const max = Math.max(1, ...series.map((d) => d.requests));
    const cols = series.map((d) => {
      const col = el("div", { class: "bar-wrap", title: `${d.date}: ${d.requests} opens, ${d.likely_human_opens} likely human` });
      const bar = el("div", { class: "bar" });
      bar.style.height = Math.max(2, (d.requests / max) * 100) + "%";
      const label = el("div", { class: "bar-label" }, d.date.slice(5));
      col.append(bar, label);
      return col;
    });
    return el("div", {},
      el("div", { class: "bars", role: "img", "aria-label": "Daily link opens" }, cols),
      el("p", { class: "muted" }, "Bars show all recorded link opens per UTC day."));
  }

  async function campaignScreen(id) {
    setNav([["Overview", "#/"], ["Settings", "#/settings"]]);
    const camp = await api("GET", "/campaigns/" + encodeURIComponent(id));
    const [analytics, batches, codes] = await Promise.all([
      api("GET", "/analytics?campaign=" + camp.id),
      api("GET", "/campaigns/" + camp.id + "/batches"),
      api("GET", "/codes?campaign=" + camp.id + "&limit=50"),
    ]);
    const t = analytics.totals;

    // Batch creation and generation.
    const genMsg = el("div");
    const bName = el("input", { name: "name", required: true, maxlength: 120, value: "Batch " + (batches.items.length + 1) });
    const bPrefix = el("input", { name: "label_prefix", required: true, pattern: "[A-Za-z0-9]{2,12}", placeholder: "ZRH", maxlength: 12 });
    const bDesign = el("input", { name: "design", maxlength: 80, placeholder: "poster-a3" });
    const bCount = el("input", { name: "count", type: "number", min: 1, max: 10000, value: 100, required: true });
    const progress = el("div", { class: "muted", "aria-live": "polite" });
    const gen = el("form", {
      onsubmit: async (e) => {
        e.preventDefault();
        genMsg.replaceChildren();
        progress.textContent = "";
        const btn = e.submitter || e.target.querySelector("button");
        btn.disabled = true;
        try {
          const batch = await api("POST", "/campaigns/" + camp.id + "/batches", {
            name: bName.value, label_prefix: bPrefix.value, design: bDesign.value,
          });
          const job = await api("POST", "/batches/" + batch.id + "/generate", { count: Number(bCount.value) });
          await watchJob(job.id, progress);
          location.hash = "#/campaigns/" + camp.id;
          route();
        } catch (err) {
          genMsg.replaceChildren(errorBox(err));
          btn.disabled = false;
        }
      },
    },
      el("label", {}, "Batch name", bName),
      el("label", {}, "Label prefix", bPrefix),
      el("label", {}, "Design", bDesign),
      el("label", {}, "Quantity (max 10,000)", bCount),
      el("div", { class: "actions" }, el("button", { type: "submit" }, "Create batch and generate")),
      genMsg, progress);

    const batchRows = batches.items.map((b) => el("tr", {},
      el("td", {}, b.name, el("div", { class: "muted" }, b.design || "")),
      el("td", { class: "mono" }, b.label_prefix),
      el("td", { class: "num" }, fmt(b.code_count))));

    // Codes table with keyset pagination.
    const codeBody = el("tbody", {});
    let nextAfter = null;
    const appendCodes = (items) => {
      for (const c of items) {
        codeBody.append(el("tr", {},
          el("td", {}, el("a", { href: "#/codes/" + c.id }, c.label)),
          el("td", {}, el("span", { class: "pill " + c.status }, c.status)),
          el("td", { class: "num" }, fmt(c.request_count))));
      }
    };
    appendCodes(codes.items);
    nextAfter = codes.next_after;
    const more = el("button", {
      class: "secondary",
      disabled: nextAfter === null,
      onclick: async () => {
        more.disabled = true;
        const page = await api("GET", "/codes?campaign=" + camp.id + "&limit=50&after=" + nextAfter);
        appendCodes(page.items);
        nextAfter = page.next_after;
        more.disabled = nextAfter === null;
      },
    }, "Load more");

    const top = analytics.top_codes.map((c) => el("tr", {},
      el("td", {}, el("a", { href: "#/codes/" + c.code_id }, c.label)),
      el("td", { class: "num" }, fmt(c.requests)),
      el("td", { class: "num" }, fmt(c.likely_human_opens))));

    show(
      el("p", {}, el("a", { href: "#/" }, "← All campaigns")),
      el("h1", {}, camp.name),
      el("p", {}, el("span", { class: "pill " + camp.status }, camp.status), " ",
        el("span", { class: "muted mono" }, camp.slug)),
      el("div", { class: "card" },
        el("div", { class: "muted" }, "Default destination"),
        el("code", {}, camp.destination)),
      el("h2", {}, "Analytics"),
      el("div", { class: "grid" },
        stat("Link opens", t.requests),
        stat("Likely human", t.likely_human_opens),
        stat("Suspected automation", t.suspected_automation),
        stat("HEAD requests", t.head_requests),
        stat("Inactive codes hit", t.inactive)),
      el("div", { class: "card" }, dailyBars(analytics.series)),
      el("h2", {}, "Top codes"),
      el("div", { class: "card" }, top.length
        ? el("table", {}, el("thead", {}, el("tr", {}, el("th", {}, "Code"), el("th", { class: "num" }, "Opens"), el("th", { class: "num" }, "Likely human"))), el("tbody", {}, top))
        : el("p", { class: "muted" }, "No opens recorded yet.")),
      el("h2", {}, "Batches"),
      el("div", { class: "card" }, batches.items.length
        ? el("table", {}, el("thead", {}, el("tr", {}, el("th", {}, "Batch"), el("th", {}, "Prefix"), el("th", { class: "num" }, "Codes"))), el("tbody", {}, batchRows))
        : el("p", { class: "muted" }, "No batches yet.")),
      el("h2", {}, "Generate codes"),
      el("div", { class: "card" }, gen),
      el("h2", {}, "Codes"),
      el("div", { class: "card" },
        codes.items.length || nextAfter
          ? el("table", {}, el("thead", {}, el("tr", {}, el("th", {}, "Label"), el("th", {}, "Status"), el("th", { class: "num" }, "Opens"))), codeBody)
          : el("p", { class: "muted" }, "No codes yet."),
        el("div", { class: "actions" }, more)));
  }

  // Polls a generation job until it finishes, reporting progress.
  async function watchJob(jobId, out) {
    for (;;) {
      const job = await api("GET", "/jobs/" + jobId);
      out.textContent = `${job.status}: ${fmt(job.done)} of ${fmt(job.total)} codes`;
      if (job.status === "succeeded") return;
      if (job.status === "failed") throw new Error("Generation failed: " + job.error);
      await new Promise((r) => setTimeout(r, 800));
    }
  }

  // ---- code detail ----

  async function codeScreen(id) {
    setNav([["Overview", "#/"], ["Settings", "#/settings"]]);
    const c = await api("GET", "/codes/" + encodeURIComponent(id));
    const msg = el("div");

    const dest = el("input", { name: "destination", type: "url", placeholder: "https://example.com/new-offer", required: true });
    const setDest = el("form", {
      class: "stack",
      onsubmit: async (e) => {
        e.preventDefault();
        msg.replaceChildren();
        try {
          await api("PATCH", "/codes/" + c.id, { destination: dest.value });
          route();
        } catch (err) { msg.replaceChildren(errorBox(err)); }
      },
    },
      el("label", {}, "Set code-specific destination", dest),
      el("div", { class: "actions" }, el("button", { type: "submit" }, "Save destination")));

    const status = el("select", { name: "status" },
      ["active", "disabled", "archived"].map((s) => el("option", { value: s, selected: s === c.status }, s)));
    const setStatus = el("form", {
      class: "stack",
      onsubmit: async (e) => {
        e.preventDefault();
        msg.replaceChildren();
        try {
          await api("PATCH", "/codes/" + c.id, { status: status.value });
          route();
        } catch (err) { msg.replaceChildren(errorBox(err)); }
      },
    },
      el("label", {}, "Status", status),
      el("div", { class: "actions" }, el("button", { type: "submit", class: "secondary" }, "Update status")));

    const clearBtn = el("button", {
      class: "danger",
      onclick: async () => {
        msg.replaceChildren();
        try {
          await api("PATCH", "/codes/" + c.id, { destination: null });
          route();
        } catch (err) { msg.replaceChildren(errorBox(err)); }
      },
    }, "Remove code-specific destination");

    const hist = c.override_history.length
      ? el("table", {}, el("thead", {}, el("tr", {}, el("th", {}, "Changed"), el("th", {}, "Code-level destination"))),
          el("tbody", {}, c.override_history.map((h) => el("tr", {},
            el("td", {}, fmtTime(h.created_at)),
            el("td", {}, h.url ? el("code", {}, h.url) : el("span", { class: "muted" }, "cleared (inherits)"))))))
      : el("p", { class: "muted" }, "No code-specific destination has been set.");

    show(
      el("p", {}, el("a", { href: "#/campaigns/" + c.campaign_id }, "← Campaign")),
      el("h1", {}, c.label),
      el("p", {}, el("span", { class: "pill " + c.status }, c.status), " ", el("span", { class: "muted mono" }, c.public_id)),
      el("div", { class: "card" },
        el("div", { class: "muted" }, "Permanent QR URL (encode this, never changes)"),
        el("code", { id: "redirect-url" }, c.redirect_url)),
      el("div", { class: "grid" },
        stat("Link opens", c.request_count),
        el("div", { class: "card stat" },
          el("div", { class: "value" }, c.destination_source),
          el("div", { class: "label" }, "Destination source"))),
      el("h2", {}, "Effective destination"),
      el("div", { class: "card" }, el("code", {}, c.destination)),
      el("h2", {}, "Change destination"),
      el("div", { class: "card" }, el("p", { class: "muted" },
        "Printed QR codes keep working: only the redirect target changes. Precedence is code, then batch, then campaign."),
        setDest, el("div", { class: "actions" }, clearBtn)),
      el("h2", {}, "Status"),
      el("div", { class: "card" }, el("p", { class: "muted" },
        "Disabled or archived codes return 410 Gone and their opens are recorded as inactive."), setStatus),
      el("h2", {}, "Destination history"),
      el("div", { class: "card" }, hist),
      msg);
  }

  // ---- settings ----

  async function settingsScreen() {
    setNav([["Overview", "#/"], ["Settings", "#/settings"]]);
    const tokens = await api("GET", "/tokens");
    const msg = el("div");
    const secretBox = el("div");
    const name = el("input", { name: "name", required: true, maxlength: 80, placeholder: "laptop-cli" });
    const create = el("form", {
      onsubmit: async (e) => {
        e.preventDefault();
        msg.replaceChildren();
        secretBox.replaceChildren();
        try {
          const t = await api("POST", "/tokens", { name: name.value });
          secretBox.replaceChildren(el("div", { class: "secret" },
            el("p", {}, "Copy this token now. It will not be shown again."),
            el("code", { id: "new-token" }, t.token)));
          route();
        } catch (err) { msg.replaceChildren(errorBox(err)); }
      },
    },
      el("label", {}, "Token name", name),
      el("div", { class: "actions" }, el("button", { type: "submit" }, "Create API token")));

    const rows = tokens.items.map((t) => el("tr", {},
      el("td", {}, t.name),
      el("td", {}, t.scopes.join(", ")),
      el("td", {}, fmtTime(t.last_used_at)),
      el("td", {}, t.revoked_at ? el("span", { class: "muted" }, "revoked") :
        el("button", {
          class: "secondary",
          onclick: async () => {
            try { await api("DELETE", "/tokens/" + t.id); route(); }
            catch (err) { msg.replaceChildren(errorBox(err)); }
          },
        }, "Revoke"))));

    show(
      el("h1", {}, "Settings"),
      el("h2", {}, "Redirect base URL"),
      el("div", { class: "card" },
        el("p", { class: "muted" }, "Every QR code encodes this prefix followed by its public ID. Set QRTRAIL_REDIRECT_BASE_URL on the server to change it."),
        el("code", {}, state.baseURL)),
      el("h2", {}, "API tokens"),
      el("div", { class: "card" },
        el("p", { class: "muted" }, "Tokens authenticate the CLI and integrations. Store them in a password manager or environment variable."),
        tokens.items.length
          ? el("table", {}, el("thead", {}, el("tr", {}, el("th", {}, "Name"), el("th", {}, "Scopes"), el("th", {}, "Last used"), el("th", {}, ""))), el("tbody", {}, rows))
          : el("p", { class: "muted" }, "No tokens yet."),
        el("h2", {}, "Create token"),
        create, secretBox, msg));
  }

  // ---- routing ----

  async function route() {
    const hash = location.hash || "#/";
    const parts = hash.replace(/^#\/?/, "").split("/").filter(Boolean);
    try {
      if (!state.user) {
        const st = await api("GET", "/setup");
        if (st.needs_setup) return setupScreen();
        try { await loadMe(); } catch (_) { return loginScreen(); }
      }
      if (parts[0] === "login") return loginScreen();
      if (parts[0] === "campaigns" && parts[1]) return campaignScreen(parts[1]);
      if (parts[0] === "codes" && parts[1]) return codeScreen(parts[1]);
      if (parts[0] === "settings") return settingsScreen();
      return overviewScreen();
    } catch (err) {
      if (err.status === 401) { state.user = null; state.csrf = null; location.hash = "#/login"; return route(); }
      setNav(state.user ? [["Overview", "#/"], ["Settings", "#/settings"]] : []);
      show(el("h1", {}, "Something went wrong"), errorBox(err));
    }
  }

  window.addEventListener("hashchange", route);
  route();
})();
