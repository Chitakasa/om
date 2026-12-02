(function () {
  "use strict";

  // The session token comes in the address' fragment (never sent to any server); keep it out of history.
  var token = location.hash.slice(1);
  history.replaceState(null, "", location.pathname);

  var main = document.getElementById("main");
  var nav = document.getElementById("nav");
  var current = "overview";
  var running = false;
  var ops = [], opsByKey = {};
  var known = { workspaces: [], services: {}, core: null, stats: {} }; // what the pages have loaded
  var focusOp = null; // the command the All commands page opens

  // ---------- icons (inline SVG, drawn with paths) ----------
  var ICONS = {
    grid: "M4 4h7v7H4zM13 4h7v7h-7zM4 13h7v7H4zM13 13h7v7h-7z",
    cpu: "M6 6h12v12H6zM9 9h6v6H9zM9 2v4M15 2v4M9 18v4M15 18v4M2 9h4M2 15h4M18 9h4M18 15h4",
    archive: "M3 4h18v4H3zM5 8v12h14V8M10 12h4",
    globe: "M12 2a10 10 0 1 0 0 20a10 10 0 1 0 0-20M2 12h20M12 2a15 15 0 0 1 0 20a15 15 0 0 1 0-20",
    sliders: "M4 21v-7M4 10V3M12 21v-9M12 8V3M20 21v-5M20 12V3M1 14h6M9 8h6M17 16h6",
    terminal: "M4 17l6-6-6-6M12 19h8",
    search: "M11 4a7 7 0 1 0 0 14a7 7 0 1 0 0-14M21 21l-4.3-4.3",
    play: "M7 4l13 8-13 8z",
    stop: "M6 6h12v12H6z",
    refresh: "M21 12a9 9 0 1 1-2.6-6.4L21 8M21 3v5h-5",
    logs: "M8 6h13M8 12h13M8 18h13M3 6h.01M3 12h.01M3 18h.01",
    edit: "M12 20h9M16.5 3.5a2.1 2.1 0 0 1 3 3L7 19l-4 1 1-4z",
    more: "M5 12h.01M12 12h.01M19 12h.01",
    external: "M18 13v6a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2V8a2 2 0 0 1 2-2h6M15 3h6v6M10 14L21 3",
    x: "M18 6L6 18M6 6l12 12",
    copy: "M9 9h11v11H9zM5 15H4V4h11v1",
    plus: "M12 5v14M5 12h14",
    alert: "M12 3l10 18H2zM12 10v4M12 17h.01",
    shield: "M12 22s8-4 8-10V5l-8-3-8 3v7c0 6 8 10 8 10z",
    box: "M21 8l-9-5-9 5v8l9 5 9-5zM3 8l9 5 9-5M12 13v8",
    download: "M12 3v12M7 10l5 5 5-5M5 21h14",
    check: "M5 12l5 5 9-11",
    trash: "M3 6h18M8 6V4h8v2M6 6l1 14h10l1-14",
    layers: "M12 2l10 5-10 5L2 7zM2 12l10 5 10-5M2 17l10 5 10-5",
  };
  function icon(name) {
    var s = document.createElementNS("http://www.w3.org/2000/svg", "svg");
    s.setAttribute("viewBox", "0 0 24 24");
    s.setAttribute("class", "i");
    s.setAttribute("aria-hidden", "true");
    var p = document.createElementNS("http://www.w3.org/2000/svg", "path");
    p.setAttribute("d", ICONS[name] || "");
    s.append(p);
    return s;
  }
  document.querySelectorAll("[data-icon]").forEach(function (n) { n.prepend(icon(n.getAttribute("data-icon"))); });

  // ---------- helpers ----------
  function el(tag, props, kids) {
    var e = document.createElement(tag);
    if (props) {
      Object.keys(props).forEach(function (k) {
        if (k === "text") e.textContent = props[k];
        else if (k === "class") e.className = props[k];
        else if (k === "on") Object.keys(props.on).forEach(function (ev) { e.addEventListener(ev, props.on[ev]); });
        else if (props[k] !== undefined && props[k] !== null && props[k] !== false) e.setAttribute(k, props[k] === true ? "" : props[k]);
      });
    }
    (kids || []).forEach(function (c) { if (c !== null && c !== undefined && c !== false) e.append(c); });
    return e;
  }
  // btn: a button that runs something (disabled while a change runs); ico is an icon name or null.
  function btn(label, onclick, cls, ico) {
    return el("button", { type: "button", class: "btn " + (cls || ""), "data-act": "1", on: { click: onclick } }, [ico ? icon(ico) : null, label]);
  }
  function badge(text, cls) { return el("span", { class: "badge " + (cls || ""), text: text }); }
  function dot(cls) { return el("span", { class: "dot " + (cls || "") }); }
  function note(kids) { return el("p", { class: "note" }, kids); }
  function code(t) { return el("code", { text: t }); }
  function pageHead(title, lead, actions) {
    return el("div", { class: "page-head" }, [el("div", { class: "grow" }, [el("h1", { text: title }), lead ? el("p", { text: lead }) : null]), actions ? el("div", { class: "row" }, actions) : null]);
  }
  function skeleton(n) { return el("div", { class: "svc-grid" }, Array.apply(null, Array(n || 3)).map(function () { return el("div", { class: "skel" }); })); }
  function card(title, sub, actions, body) {
    return el("section", { class: "card" }, [
      el("div", { class: "card-head" }, [el("div", { class: "grow" }, [el("h2", { text: title }), sub ? el("div", { class: "sub", text: sub }) : null])].concat(actions || [])),
      body,
    ]);
  }
  // menu: a "⋯" button opening a list of items [label, fn, icon, cls] (null = a separator).
  function menu(items, label) {
    var d = el("details", { class: "menu" });
    var s = el("summary", { class: "btn icon ghost", "aria-label": label || "More actions", title: label || "More actions" }, [icon("more")]);
    var list = el("div", { class: "menu-list", role: "menu" });
    items.forEach(function (it) {
      if (!it) { list.append(el("hr")); return; }
      list.append(el("button", { type: "button", role: "menuitem", class: it[3] || "", "data-act": it[4] ? null : "1", on: { click: function () { d.open = false; it[1](); } } }, [icon(it[2] || "terminal"), it[0]]));
    });
    d.append(s, list);
    return d;
  }
  document.addEventListener("click", function (e) {
    document.querySelectorAll("details.menu[open]").forEach(function (m) { if (!m.contains(e.target)) m.open = false; });
  });
  function api(path, opts) {
    opts = opts || {};
    opts.headers = Object.assign({ "X-Om-Token": token }, opts.headers || {});
    opts.cache = "no-store";
    return fetch(path, opts).then(function (r) {
      if (r.status === 401) throw new Error("This session has ended or the address lacks its secret: run `om ui` again and open the address it prints.");
      return r;
    });
  }
  function getJSON(path) {
    return api(path).then(function (r) {
      if (!r.ok) return r.text().then(function (t) { throw new Error(t || r.statusText); });
      return r.json();
    });
  }
  function postRun(body, signal) {
    return api("/api/run", { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify(body), signal: signal });
  }
  function fail(where, e) {
    where.replaceChildren(el("pre", { class: "cmd", text: String((e && e.message) || e) }));
  }
  function safeURL(u) { return typeof u === "string" && /^https?:\/\//.test(u) ? u : null; }
  function setBusy(b) {
    running = b;
    document.querySelectorAll("[data-act]").forEach(function (x) { x.disabled = b; });
  }
  function copy(text, b) {
    var done = function () { if (b) { var t = b.textContent; b.textContent = "Copied"; setTimeout(function () { b.textContent = t; }, 1200); } };
    if (navigator.clipboard) navigator.clipboard.writeText(text).then(done, function () {});
  }
  function exitOf(text) {
    var m = text.match(/\n?\[om exited with code (-?\d+)\]\s*$/);
    return m ? { code: Number(m[1]), body: text.slice(0, m.index) } : { code: null, body: text };
  }
  function shellLine(d) { return d.dir ? "cd " + quote(d.dir) + " && " + d.command : d.command; }
  function quote(s) { return /^[A-Za-z0-9_@%+=:,./-]+$/.test(s) ? s : "'" + s.replace(/'/g, "'\\''") + "'"; }
  function toast(text, actionLabel, action) {
    var t = el("div", { class: "toast", role: "status" }, [text, actionLabel ? el("button", { type: "button", text: actionLabel, on: { click: function () { t.remove(); action(); } } }) : null]);
    document.getElementById("toasts").append(t);
    setTimeout(function () { t.remove(); }, 5000);
  }

  // ---------- numbers and states ----------
  function bytes(s) {
    var m = /^([\d.]+)\s*([kKMGT]?i?B)$/.exec(String(s || "").trim());
    if (!m) return 0;
    var mult = { B: 1, kB: 1e3, KB: 1e3, MB: 1e6, GB: 1e9, TB: 1e12, KiB: 1024, MiB: 1048576, GiB: 1073741824, TiB: 1099511627776 }[m[2]] || 1;
    return parseFloat(m[1]) * mult;
  }
  function human(n) {
    if (!n) return "—";
    var u = ["B", "kB", "MB", "GB", "TB"], i = 0;
    while (n >= 1000 && i < u.length - 1) { n /= 1000; i++; }
    return (n >= 100 ? n.toFixed(0) : n.toFixed(1)) + " " + u[i];
  }
  function statsByName(list) {
    var m = {};
    (Array.isArray(list) ? list : []).forEach(function (s) {
      m[s.name] = { cpu: parseFloat(s.cpu_percent) || 0, mem: bytes(String(s.mem_usage || "").split("/")[0]) };
    });
    return m;
  }
  // svcState sums a service's containers: {cls, text, up}.
  function svcState(s) {
    var names = Object.keys(s.containers || {});
    var states = names.map(function (n) { return s.containers[n]; });
    var up = states.filter(function (x) { return x === "running"; }).length;
    if (!names.length) return { cls: "", text: "not created", up: false, names: names };
    if (up === names.length) return { cls: "ok", text: "running", up: true, names: names };
    if (up) return { cls: "warn", text: up + " of " + names.length + " running", up: true, names: names };
    var st = states[0] || "stopped";
    return { cls: /exited|dead|stopped/.test(st) ? "bad" : "", text: st === "absent" ? "not created" : st, up: false, names: names };
  }
  function bar(frac, hot) {
    var b = el("div", { class: "bar" + (hot ? " hot" : "") }, [el("span")]);
    b.firstChild.style.width = Math.max(0, Math.min(100, frac * 100)).toFixed(1) + "%";
    return b;
  }

  // ---------- health bar ----------
  function renderHealth() {
    var h = document.getElementById("health");
    var total = 0, up = 0, down = 0;
    Object.keys(known.services).forEach(function (ws) {
      known.services[ws].forEach(function (s) { total++; var st = svcState(s); if (st.up) up++; else down++; });
    });
    var chips = [];
    if (total) chips.push(el("span", { class: "chip" }, [dot(down ? "warn" : "ok"), el("b", { text: up + "/" + total }), " services running"]));
    if (known.core) {
      var c = known.core.core || {}, names = Object.keys(c), ok = names.filter(function (n) { return c[n] === "running"; }).length;
      chips.push(el("span", { class: "chip" }, [dot(ok === names.length ? "ok" : "bad"), "core ", el("b", { text: ok === names.length ? "healthy" : ok + "/" + names.length })]));
      if (known.core.version) chips.push(el("span", { class: "chip" }, ["om ", el("b", { text: known.core.version })]));
    }
    var cpu = 0, mem = 0;
    Object.keys(known.stats).forEach(function (n) { cpu += known.stats[n].cpu; mem += known.stats[n].mem; });
    if (mem) chips.push(el("span", { class: "chip" }, ["CPU ", el("b", { text: cpu.toFixed(0) + "%" }), " · RAM ", el("b", { text: human(mem) })]));
    h.replaceChildren.apply(h, chips);
  }
  function loadCore() {
    return getJSON("/api/core").then(function (d) { known.core = d; renderHealth(); return d; });
  }

  // ---------- streaming ----------
  function readStream(resp, onText) {
    var reader = resp.body.getReader(), dec = new TextDecoder();
    function pump() {
      return reader.read().then(function (r) {
        if (r.done) return;
        onText(dec.decode(r.value, { stream: true }));
        return pump();
      });
    }
    return pump();
  }
  function append(pre, text) {
    pre.textContent += text;
    if (pre.textContent.length > 400000) pre.textContent = pre.textContent.slice(-300000);
    pre.scrollTop = pre.scrollHeight;
  }

  // ---------- Activity: what a command printed ----------
  var act = {
    box: document.getElementById("activity"), out: document.getElementById("activity-out"), state: document.getElementById("activity-state"),
    title: document.getElementById("activity-title"), line: document.getElementById("activity-cmdline"), cmd: document.getElementById("activity-cmd"),
    copyBtn: document.getElementById("activity-copy"), view: document.getElementById("activity-view"), table: document.getElementById("activity-table"),
  };
  document.getElementById("activity-close").addEventListener("click", function () { act.box.hidden = true; });
  act.copyBtn.addEventListener("click", function () { copy(act.cmd.textContent, act.copyBtn); });
  act.view.addEventListener("click", function () {
    var table = act.table.hidden;
    act.table.hidden = !table;
    act.out.hidden = table;
    act.view.textContent = table ? "Text" : "Table";
  });
  function activity(label, d, stateText, stateCls) {
    closeLogs();
    act.title.textContent = label;
    act.out.textContent = "";
    act.out.hidden = false;
    act.table.hidden = true;
    act.table.replaceChildren();
    act.view.hidden = true;
    act.state.className = "badge " + (stateCls || "");
    act.state.textContent = stateText || "";
    act.line.hidden = !d;
    act.cmd.textContent = d ? shellLine(d) : "";
    act.box.hidden = false;
  }
  // A command's JSON output (a list of objects) is also shown as a table.
  function maybeTable(text) {
    var data;
    try { data = JSON.parse(text); } catch (e) { return; }
    if (data && !Array.isArray(data)) {
      var k = Object.keys(data).filter(function (x) { return Array.isArray(data[x]); });
      if (k.length === 1) data = data[k[0]];
    }
    if (!Array.isArray(data) || !data.length || typeof data[0] !== "object" || data[0] === null) return;
    var cols = [];
    data.forEach(function (row) { Object.keys(row || {}).forEach(function (c) { if (cols.indexOf(c) < 0) cols.push(c); }); });
    var t = el("table");
    t.append(el("thead", null, [el("tr", null, cols.map(function (c) { return el("th", { scope: "col", text: c }); }))]));
    var tb = el("tbody");
    data.forEach(function (row) {
      tb.append(el("tr", null, cols.map(function (c) {
        var v = row ? row[c] : "";
        return el("td", { text: v === null || v === undefined ? "" : typeof v === "object" ? JSON.stringify(v) : String(v) });
      })));
    });
    t.append(tb);
    act.table.replaceChildren(el("div", { class: "scroll" }, [t]));
    act.table.hidden = false;
    act.out.hidden = true;
    act.view.hidden = false;
    act.view.textContent = "Text";
  }

  // ---------- running commands ----------
  // dry asks the server what a request would run: the exact om command line, its class, the word to type.
  function dry(body) {
    return postRun(Object.assign({}, body, { dry: true })).then(function (r) {
      if (!r.ok) return r.text().then(function (t) { throw new Error(t || r.statusText); });
      return r.json();
    });
  }
  // call runs one om command the way its class says: at once, after a typed word, or not at all (shown to copy).
  function call(key, ws, args, label, extra) {
    if (running && (!opsByKey[key] || opsByKey[key].class !== "read")) return Promise.resolve();
    var body = Object.assign({ op: key, workspace: ws || "", args: args || {} }, extra || {});
    label = label || "om " + key;
    return dry(body).then(function (d) {
      if (d.class === "sudo" || d.class === "terminal" || d.class === "never") {
        activity(label, d, d.class === "sudo" ? "needs sudo" : "terminal", "warn");
        act.out.textContent = (d.class === "sudo" ? "This needs sudo, so the panel does not run it." : "Not run from the panel: " + (d.reason || "it needs a terminal") + ".") +
          "\nRun it in a terminal (Copy puts it on the clipboard):\n\n  " + shellLine(d) + "\n";
        return;
      }
      if (d.class === "danger") {
        return confirmWord(label, "This is hard to undo. It runs exactly this:", d.confirm, shellLine(d)).then(function (word) {
          if (word !== null) return run(label, Object.assign(body, { confirm: word }), d);
        });
      }
      return run(label, body, d);
    }).catch(function (e) {
      activity(label, null, "refused", "bad");
      act.out.textContent = String(e.message || e) + "\n";
    });
  }
  // run posts a checked request and streams what it prints into Activity, then refreshes the page.
  function run(label, body, d) {
    var change = d.class !== "read";
    if (change) setBusy(true);
    activity(label, d, "running", "busy");
    return postRun(body)
      .then(function (r) {
        if (!r.ok) return r.text().then(function (t) { throw new Error(t || r.statusText); });
        return readStream(r, function (t) { append(act.out, t); });
      })
      .then(function () {
        var x = exitOf(act.out.textContent);
        var ok = x.code === 0;
        act.state.className = "badge " + (ok ? "ok" : "bad");
        act.state.textContent = ok ? "done" : "failed" + (x.code !== null ? " (" + x.code + ")" : "");
        if (ok) maybeTable(x.body.trim());
        if (act.box.hidden) toast((ok ? "✓ " : "✗ ") + label + (ok ? "" : " failed"), "Show output", function () { act.box.hidden = false; });
      })
      .catch(function (e) {
        append(act.out, String(e.message || e) + "\n");
        act.state.className = "badge bad";
        act.state.textContent = "refused";
      })
      .then(function () {
        if (change) { setBusy(false); show(current, true); }
      });
  }
  // capture runs a report for a page and resolves to what it printed (without the exit line).
  function capture(key, ws, args) {
    return postRun({ op: key, workspace: ws || "", args: args || {} }).then(function (r) {
      return r.text().then(function (t) {
        if (!r.ok) throw new Error(t || r.statusText);
        return exitOf(t);
      });
    });
  }

  // ---------- Logs ----------
  var logs = { box: document.getElementById("logs"), out: document.getElementById("logs-out"), title: document.getElementById("logs-title"),
    follow: document.getElementById("logs-follow"), filter: document.getElementById("logs-filter"), ctl: null, target: null, all: "" };
  function closeLogs() {
    if (logs.ctl) logs.ctl.abort();
    logs.ctl = null;
    logs.box.hidden = true;
  }
  function renderLogs() {
    var f = logs.filter.value.toLowerCase();
    var text = !f ? logs.all : logs.all.split("\n").filter(function (l) { return l.toLowerCase().indexOf(f) >= 0; }).join("\n");
    logs.out.textContent = text;
    logs.out.scrollTop = logs.out.scrollHeight;
  }
  function openLogs(ws, svc) {
    if (logs.ctl) logs.ctl.abort();
    act.box.hidden = true;
    logs.target = [ws, svc];
    logs.ctl = new AbortController();
    logs.title.textContent = ws + " / " + svc;
    logs.all = "";
    logs.out.textContent = "";
    logs.box.hidden = false;
    var ctl = logs.ctl;
    api("/api/logs/" + encodeURIComponent(ws) + "/" + encodeURIComponent(svc) + (logs.follow.checked ? "?follow=1" : ""), { signal: ctl.signal })
      .then(function (r) {
        if (!r.ok) return r.text().then(function (t) { throw new Error(t); });
        return readStream(r, function (t) {
          logs.all += t;
          if (logs.all.length > 400000) logs.all = logs.all.slice(-300000);
          renderLogs();
        });
      })
      .catch(function (e) { if (e.name !== "AbortError") { logs.all += "\n" + String(e.message || e) + "\n"; renderLogs(); } });
  }
  document.getElementById("logs-close").addEventListener("click", closeLogs);
  logs.filter.addEventListener("input", renderLogs);
  logs.follow.addEventListener("change", function () { if (logs.target && !logs.box.hidden) openLogs(logs.target[0], logs.target[1]); });
  document.addEventListener("keydown", function (e) {
    if (e.key !== "Escape" || document.querySelector("dialog[open]")) return;
    if (!logs.box.hidden) closeLogs();
    else if (!act.box.hidden) act.box.hidden = true;
  });

  // ---------- typed confirmation ----------
  var dlg = document.getElementById("confirm"), dlgIn = document.getElementById("confirm-input"), dlgOk = document.getElementById("confirm-ok");
  function confirmWord(title, text, word, cmd) {
    return new Promise(function (resolve) {
      document.getElementById("confirm-title").textContent = title;
      document.getElementById("confirm-text").textContent = text;
      document.getElementById("confirm-cmd").textContent = cmd || "";
      document.getElementById("confirm-word").textContent = word;
      dlgIn.value = "";
      dlgOk.disabled = true;
      dlgIn.oninput = function () { dlgOk.disabled = dlgIn.value !== word; };
      document.getElementById("confirm-cancel").onclick = function () { dlg.close("cancel"); };
      dlg.onclose = function () { resolve(dlg.returnValue === "ok" && dlgIn.value === word ? word : null); };
      dlgOk.value = "ok";
      dlg.returnValue = "";
      dlg.showModal();
      dlgIn.focus();
    });
  }

  // ---------- Overview ----------
  function overview() {
    main.replaceChildren(pageHead("Overview", "Every workspace and service on this machine. Each button runs the om command you would type, and shows it."),
      el("div", { class: "tiles", id: "tiles" }), el("div", { id: "wss" }, [skeleton(3)]));
    return Promise.all([getJSON("/api/workspaces"), getJSON("/api/stats").catch(function () { return []; }), loadCore().catch(function () { return null; })]).then(function (res) {
      var list = res[0] || [];
      known.workspaces = list;
      known.stats = statsByName(res[1]);
      var holder = document.getElementById("wss");
      if (!holder) return;
      holder.replaceChildren();
      if (!list.length) {
        holder.append(card("No workspace yet", null, null, el("div", { class: "card-body" }, [
          el("p", { text: "A workspace is a folder of services. Make one from a folder you choose:" }),
          btn("om init", function () { openOp("init", {}); }, "primary", "plus")])));
        renderTiles();
        return;
      }
      return Promise.all(list.map(function (w) {
        var sec = el("section", { class: "ws", "aria-label": "Workspace " + w.id });
        holder.append(sec);
        return renderWorkspace(sec, w);
      })).then(renderTiles);
    }).catch(function (e) { fail(document.getElementById("wss") || main, e); });
  }
  function renderTiles() {
    var t = document.getElementById("tiles");
    if (!t) return;
    var total = 0, up = 0, cpu = 0, mem = 0;
    Object.keys(known.services).forEach(function (ws) { known.services[ws].forEach(function (s) { total++; if (svcState(s).up) up++; }); });
    Object.keys(known.stats).forEach(function (n) { cpu += known.stats[n].cpu; mem += known.stats[n].mem; });
    var c = known.core && known.core.core || {}, cn = Object.keys(c), cok = cn.filter(function (n) { return c[n] === "running"; }).length;
    function tile(k, v, cls, ico) { return el("div", { class: "tile " + (cls || "") }, [el("div", { class: "k" }, [icon(ico), k]), el("div", { class: "v", text: v })]); }
    t.replaceChildren(
      tile("Services running", up + " / " + total, total && up === total ? "ok" : up < total ? "warn" : "", "box"),
      tile("Workspaces", String(known.workspaces.filter(function (w) { return w.exists; }).length), "", "layers"),
      tile("Core", cn.length ? (cok === cn.length ? "healthy" : cok + " / " + cn.length) : "—", cn.length && cok === cn.length ? "ok" : cn.length ? "bad" : "", "shield"),
      tile("CPU · memory", cpu.toFixed(0) + "% · " + human(mem), "", "cpu"));
    renderHealth();
  }
  function renderWorkspace(sec, w) {
    var head = el("div", { class: "ws-head" }, [
      el("h2", null, [icon("layers"), w.id]), el("span", { class: "path mono", text: w.path || "" }), el("span", { class: "grow" }),
    ]);
    sec.append(head);
    if (!w.exists) {
      sec.append(note(["This folder is gone. ", code("om list --prune"), " forgets it."]));
      return Promise.resolve();
    }
    head.append(btn("Add a service", function () { openOp("add", { workspace: w.id }); }, "primary sm", "plus"),
      menu([["Start all", function () { call("start", w.id, {}, "Start " + w.id); }, "play"],
        ["Restart all", function () { call("restart", w.id, {}, "Restart " + w.id); }, "refresh"],
        ["Stop all", function () { call("stop", w.id, {}, "Stop " + w.id); }, "stop"], null,
        ["Back up now", function () { call("backup now", w.id, {}, "Back up " + w.id); }, "download"],
        ["Sync from git", function () { call("sync", w.id, {}, "Sync " + w.id); }, "refresh"],
        ["Routes", function () { call("routes", w.id, {}, "Routes of " + w.id); }, "globe"],
        ["Deploy history", function () { call("log", w.id, { json: true }, "History of " + w.id); }, "logs"],
        ["Check images (fsck)", function () { call("fsck", w.id, {}, "fsck " + w.id); }, "shield"]], "Workspace actions"));
    var grid = el("div", { class: "svc-grid" }, [el("div", { class: "skel" }), el("div", { class: "skel" })]);
    sec.append(grid);
    return getJSON("/api/workspace/" + encodeURIComponent(w.id)).then(function (d) {
      var services = (d.status && d.status.workspace && d.status.workspace.services) || [];
      known.services[w.id] = services;
      if (!services.length) {
        grid.replaceChildren(el("div", { class: "empty card" }, ["No services yet. ", el("strong", { text: "Add a service" }), " brings one in from an image, a compose file or a docker run line."]));
        return;
      }
      var urls = {};
      ((d.routes && d.routes.routes) || []).forEach(function (r) { urls[r.service] = r.urls || {}; });
      var maxMem = 1;
      services.forEach(function (s) { var m = 0; Object.keys(s.containers || {}).forEach(function (n) { if (known.stats[n]) m += known.stats[n].mem; }); maxMem = Math.max(maxMem, m); });
      grid.replaceChildren.apply(grid, services.map(function (s) { return serviceCard(w.id, s, urls[s.service] || {}, maxMem); }));
    }).catch(function (e) { fail(grid, e); });
  }
  function serviceCard(ws, s, u, maxMem) {
    var st = svcState(s), svc = s.service, name = ws + " / " + svc;
    var cpu = 0, mem = 0;
    st.names.forEach(function (n) { if (known.stats[n]) { cpu += known.stats[n].cpu; mem += known.stats[n].mem; } });
    var href = safeURL(u.this_machine) || safeURL(Array.isArray(u.lan) ? u.lan[0] : u.lan) || null;
    var primary = st.up
      ? btn("Logs", function () { openLogs(ws, svc); }, "sm", "logs")
      : btn("Start", function () { call("start", ws, { target: svc }, "Start " + name); }, "primary sm", "play");
    return el("article", { class: "svc" + (st.up ? "" : " off"), "aria-label": svc }, [
      el("div", { class: "svc-top" }, [dot(st.cls), el("span", { class: "svc-name grow", text: svc, title: svc }),
        badge(s.scope || "private", s.scope === "public" ? "accent" : ""),
        menu([["Restart", function () { call("restart", ws, { target: svc }, "Restart " + name); }, "refresh"],
          st.up ? ["Stop", function () { call("stop", ws, { target: svc }, "Stop " + name); }, "stop"] : ["Start", function () { call("start", ws, { target: svc }, "Start " + name); }, "play"],
          ["Logs", function () { openLogs(ws, svc); }, "logs", "", true],
          ["Edit labels…", function () { openOp("edit", { workspace: ws, args: { service: svc } }); }, "edit", "", true],
          ["Update image", function () { call("update", ws, { target: svc }, "Update " + name); }, "download"],
          ["Open a shell", function () { call("shell", ws, { service: svc }, "Shell in " + name); }, "terminal", "", true], null,
          ["Disable", function () { call("disable", ws, { service: svc }, "Disable " + name); }, "stop"],
          ["Remove…", function () { call("remove", ws, { service: svc }, "Remove " + name); }, "trash", "danger"]], "Actions for " + svc)]),
      el("div", { class: "svc-url" }, href ? [icon("external"), el("a", { href: href, target: "_blank", rel: "noopener noreferrer", text: href.replace(/^https?:\/\//, "").replace(/\/$/, "") })]
        : [el("span", { class: "muted", text: "no web address" })]),
      el("div", { class: "meters" }, [
        el("div", { class: "meter" }, [el("div", { class: "lbl" }, ["CPU", el("b", { text: st.up ? cpu.toFixed(1) + "%" : "—" })]), bar(cpu / 100, cpu > 80)]),
        el("div", { class: "meter" }, [el("div", { class: "lbl" }, ["Memory", el("b", { text: human(mem) })]), bar(mem / maxMem, false)]),
      ]),
      el("div", { class: "svc-foot" }, [el("span", { class: "muted grow", text: st.text }), primary,
        st.up ? btn("Restart", function () { call("restart", ws, { target: svc }, "Restart " + name); }, "ghost sm", "refresh") : null]),
    ]);
  }

  // ---------- Core ----------
  function core() {
    var docBody = el("div", { class: "card-body" }, [el("p", { class: "muted", text: "Checks the install and attacks the perimeter the way an outsider would. Takes a little while." })]);
    var box = el("div", null, [skeleton(1)]);
    main.replaceChildren(pageHead("Core", "om's own containers: the front door, the router, the outbound proxy and the dashboard.", [
      btn("Reload routes", function () { call("core reload", "", {}, "Reload the core's routes"); }, "sm", "refresh"),
      btn("Update images", function () { call("core update", "", {}, "Update the core"); }, "sm", "download"),
      menu([["Heal", function () { call("core heal", "", {}, "Heal the core"); }, "shield"],
        ["Restart everything", function () { call("core restart", "", {}, "Restart the core"); }, "refresh"],
        ["Stop the core", function () { call("core stop", "", {}, "Stop the core"); }, "stop", "danger"]], "Core actions")]),
      box, card("Doctor", "install and security perimeter", [btn("Run doctor", function () { runDoctor(docBody); }, "primary sm", "shield")], docBody));
    return loadCore().then(function (d) {
      var t = el("table");
      t.append(el("thead", null, [el("tr", null, ["Container", "State", ""].map(function (h) { return el("th", { scope: "col", text: h }); }))]));
      var tb = el("tbody");
      Object.keys(d.core || {}).sort().forEach(function (name) {
        var st = d.core[name];
        tb.append(el("tr", null, [
          el("td", null, [el("span", { class: "row" }, [dot(st === "running" ? "ok" : "bad"), code(name)])]),
          el("td", null, [badge(st, st === "running" ? "ok" : "bad")]),
          el("td", { class: "num" }, [btn("Restart", function () { call("core restart", "", { services: [name] }, "Restart " + name); }, "ghost sm", "refresh")]),
        ]));
      });
      t.append(tb);
      box.replaceChildren(card("Containers", "om " + (d.version || "") + " · " + (d.runtime || ""), null, el("div", { class: "card-body flush scroll" }, [t])));
    }).catch(function (e) { fail(box, e); });
  }
  function runDoctor(where) {
    where.replaceChildren(el("div", { class: "skel" }));
    return capture("doctor", "", { json: true }).then(function (x) { where.replaceChildren(doctorView(x.body)); }).catch(function (e) { fail(where, e); });
  }
  function doctorView(body) {
    var data;
    try { data = JSON.parse(body); } catch (e) { return el("pre", { class: "cmd", text: body }); }
    var checks = data.checks || [], n = { PASS: 0, WARN: 0, FAIL: 0 };
    checks.forEach(function (c) { n[c.status] = (n[c.status] || 0) + 1; });
    var t = el("table");
    t.append(el("thead", null, [el("tr", null, ["", "Check", "Result", "Fix"].map(function (h) { return el("th", { scope: "col", text: h }); }))]));
    var tb = el("tbody");
    checks.slice().sort(function (a, b) { var o = { FAIL: 0, WARN: 1, PASS: 2 }; return (o[a.status] || 3) - (o[b.status] || 3); }).forEach(function (c) {
      tb.append(el("tr", null, [el("td", null, [badge(c.status, c.status === "PASS" ? "ok" : c.status === "WARN" ? "warn" : "bad")]), el("td", { text: c.check }), el("td", { text: c.detail || "" }), el("td", null, c.fix ? [code(c.fix)] : [])]));
    });
    t.append(tb);
    function tile(k, v, cls) { return el("div", { class: "tile " + cls }, [el("div", { class: "k", text: k }), el("div", { class: "v", text: String(v) })]); }
    return el("div", null, [el("div", { class: "tiles" }, [tile("Passed", n.PASS, "ok"), tile("Warnings", n.WARN, n.WARN ? "warn" : ""), tile("Failed", n.FAIL, n.FAIL ? "bad" : "")]), el("div", { class: "scroll" }, [t])]);
  }

  // ---------- Backups ----------
  function backups() {
    var holder = el("div", null, [skeleton(2)]);
    var when = el("select", { "aria-label": "Schedule" }, ["daily", "weekly", "off", "status"].map(function (x) { return el("option", { value: x, text: x === "status" ? "show the schedule" : x === "off" ? "no schedule" : x }); }));
    main.replaceChildren(pageHead("Backups", "Each workspace's volumes and data folders, copied while its services stop for a moment. Restoring backs up the current data first."),
      card("On a timer", "every workspace, kept per OM_BACKUP_KEEP", [when, btn("Apply", function () { call("backup schedule", "", { arg: when.value }, "Backup schedule: " + when.value); }, "sm")],
        el("div", { class: "card-body" }, [el("p", { class: "muted", text: "Copy the backup folder off this machine with borg, restic or rclone." })])),
      holder);
    return getJSON("/api/workspaces").then(function (list) {
      known.workspaces = list;
      holder.replaceChildren();
      list.filter(function (w) { return w.exists; }).forEach(function (w) {
        var body = el("div", { class: "card-body flush" }, [el("div", { class: "skel" })]);
        holder.append(card(w.id, w.path, [btn("Back up now", function () { call("backup now", w.id, {}, "Back up " + w.id); }, "primary sm", "download")], body));
        getJSON("/api/backups/" + encodeURIComponent(w.id)).then(function (rows) {
          if (!rows.length) { body.replaceChildren(el("p", { class: "empty", text: "No backup yet." })); return; }
          var t = el("table");
          t.append(el("thead", null, [el("tr", null, ["Backup", "Files", "Size", "Commit", ""].map(function (h) { return el("th", { scope: "col", text: h }); }))]));
          var tb = el("tbody");
          rows.forEach(function (b) {
            tb.append(el("tr", null, [
              el("td", null, [el("span", { class: "row" }, [dot(b.ok ? "ok" : "bad"), code(b.name), b.live ? badge("live", "warn") : null, b.ok ? null : badge("unreadable", "bad")])]),
              el("td", { class: "num", text: String(b.files) }),
              el("td", { class: "num", text: human(b.size) }),
              el("td", { class: "muted mono", text: b.commit ? String(b.commit).slice(0, 8) : "—" }),
              el("td", { class: "num" }, b.ok ? [el("div", { class: "row end" }, [
                btn("Verify", function () { call("backup verify", w.id, { arg: b.name }, "Verify " + b.name); }, "ghost sm", "check"),
                btn("Restore", function () { call("restore", w.id, { backup: b.name }, "Restore " + w.id + " from " + b.name); }, "danger sm", "refresh"),
              ])] : []),
            ]));
          });
          t.append(tb);
          body.replaceChildren(el("div", { class: "scroll" }, [t]));
        }).catch(function (e) { fail(body, e); });
      });
    }).catch(function (e) { fail(holder, e); });
  }

  // ---------- Domains ----------
  function domains() {
    var holder = el("div", null, [skeleton(1)]);
    main.replaceChildren(pageHead("Public domains", "Serve a service on the internet under a name you own, over HTTPS. Off by default."), holder);
    return Promise.all([capture("public status"), getJSON("/api/settings")]).then(function (res) {
      var on = String(res[1].OM_DOMAINS || "off").toLowerCase() === "on";
      var actions = on ? [btn("Refresh routes", function () { call("public enable", "", {}, "Refresh domain routes"); }, "sm", "refresh"),
        btn("Turn off", function () { call("public disable", "", {}, "Turn domains off"); }, "danger sm", "stop")]
        : [btn("Turn on", function () { call("public enable", "", {}, "Turn public domains on"); }, "primary sm", "globe")];
      var ca = el("input", { id: "acme-ca", class: "wide", value: res[1].OM_ACME_CA || "default", placeholder: "default, staging or https://…" });
      var mail = el("input", { id: "acme-email", class: "wide", type: "email", value: res[1].OM_ACME_EMAIL || "", placeholder: "you@example.com" });
      holder.replaceChildren(
        card("Status", null, [badge(on ? "on" : "off", on ? "ok" : "")].concat(actions), el("div", { class: "card-body" }, [el("pre", { class: "cmd", text: res[0].body.trim() })])),
        card("Certificates", "who signs them, and who hears about expiry", null, el("div", { class: "card-body" }, [el("div", { class: "op-form" }, [
          el("div", { class: "field" }, [el("label", { for: "acme-ca", text: "Certificate authority" }), el("div", { class: "row" }, [el("div", { class: "grow" }, [ca]), btn("Save", function () { call("config set", "", { arg: "OM_ACME_CA=" + ca.value.trim() }, "Set OM_ACME_CA"); }, "sm")]),
            el("p", { class: "help", text: "default is Let's Encrypt; staging is its test CA (use it for a first try)." })]),
          el("div", { class: "field" }, [el("label", { for: "acme-email", text: "Contact address for expiry notices" }), el("div", { class: "row" }, [el("div", { class: "grow" }, [mail]), btn("Save", function () { call("config set", "", { arg: "OM_ACME_EMAIL=" + mail.value.trim() }, "Set OM_ACME_EMAIL"); }, "sm")]),
            el("p", { class: "help" }, ["After a change, ", el("strong", { text: "Refresh routes" }), " writes it into the domain sites."])]),
        ])])),
        note(["Give a service a name with its ", el("strong", { text: "Edit labels…" }), " action: ", code("om.domain=app.example.com"), ". No public address (CGNAT)? Add ", code("om.domain.tls=external"), " and put a tunnel in front."])
      );
    }).catch(function (e) { fail(holder, e); });
  }

  // ---------- Settings ----------
  var ownCommand = { OM_VPN: "vpn trust", OM_VPN_ALLOW: "vpn allow" };
  function settings() {
    var find = el("input", { type: "text", placeholder: "Filter settings", "aria-label": "Filter settings" });
    var holder = el("div", null, [skeleton(1)]);
    main.replaceChildren(pageHead("Settings", "This machine's om.env. Each value is checked by om before it is saved; secrets stay hidden.", [find]), holder);
    return getJSON("/api/settings").then(function (cfg) {
      var t = el("table");
      t.append(el("thead", null, [el("tr", null, ["Setting", "Value", ""].map(function (h) { return el("th", { scope: "col", text: h }); }))]));
      var tb = el("tbody");
      Object.keys(cfg).sort().forEach(function (k) {
        var v = String(cfg[k] === null || cfg[k] === undefined ? "" : cfg[k]);
        var id = "set-" + k, row;
        if (ownCommand[k]) {
          row = el("tr", { "data-k": k.toLowerCase() }, [el("td", null, [code(k)]), el("td", { class: "mono", text: v || "—" }), el("td", { class: "num" }, [
            btn("Change…", function () { openOp(ownCommand[k], {}); }, "ghost sm", "edit")])]);
        } else {
          var hidden = v === "***";
          var inp = el("input", { id: id, class: "wide mono", value: hidden ? "" : v, placeholder: hidden ? "hidden: type a new value to replace it" : "", "aria-label": k });
          row = el("tr", { "data-k": k.toLowerCase() }, [
            el("td", null, [el("label", { for: id }, [code(k)])]),
            el("td", null, [inp]),
            el("td", { class: "num" }, [el("div", { class: "row end" }, [
              btn("Save", function () { if (hidden && inp.value === "") return; call("config set", "", { arg: k + "=" + inp.value.trim() }, "Set " + k); }, "sm"),
              btn("Default", function () { call("config unset", "", { arg: k }, "Reset " + k); }, "ghost sm"),
            ])]),
          ]);
        }
        tb.append(row);
      });
      t.append(tb);
      find.addEventListener("input", function () {
        var q = find.value.toLowerCase();
        tb.querySelectorAll("tr").forEach(function (r) { r.hidden = q && r.getAttribute("data-k").indexOf(q) < 0; });
      });
      holder.replaceChildren(el("section", { class: "card" }, [el("div", { class: "scroll" }, [t])]));
    }).catch(function (e) { fail(holder, e); });
  }

  // ---------- All commands: a list and a form for each, from om's own command table ----------
  var classText = { read: "report", change: "change", danger: "asks first", sudo: "sudo · copy", terminal: "terminal · copy", never: "not here" };
  var classBadge = { read: "accent", change: "ok", danger: "bad", sudo: "warn", terminal: "warn", never: "" };
  function loadOps() {
    if (ops.length) return Promise.resolve(ops);
    return getJSON("/api/commands").then(function (list) {
      ops = list || [];
      ops.forEach(function (o) { opsByKey[o.key] = o; });
      return ops;
    });
  }
  function openOp(key, preset) {
    focusOp = { key: key, preset: preset || {} };
    show("commands");
  }
  var lastOp = "status";
  function commands() {
    var find = el("input", { type: "text", placeholder: "Filter: backup, vpn, logs…", "aria-label": "Filter commands" });
    var scroller = el("div", { class: "cmd-scroll" });
    var pane = el("div", { class: "cmd-pane" });
    main.replaceChildren(pageHead("All commands", "Everything om does from a terminal, from the same command table. Each form shows the exact command before it runs."),
      el("div", { class: "cmds" }, [el("div", { class: "cmd-list" }, [el("div", { class: "find" }, [find]), scroller,
        el("div", { class: "legend" }, [["read", "report"], ["change", "change"], ["danger", "asks first"], ["sudo", "copy only"]].map(function (x) { return el("span", null, [el("i", { class: "cls " + x[0] }), x[1]]); }))]), pane]));
    var wsP = known.workspaces.length ? Promise.resolve(known.workspaces) : getJSON("/api/workspaces").then(function (l) { known.workspaces = l; return l; }).catch(function () { return []; });
    return Promise.all([loadOps(), wsP]).then(function () {
      var items = [], group = null;
      ops.forEach(function (o) {
        if (o.group !== group) { group = o.group; scroller.append(el("div", { class: "cmd-group", text: group })); }
        var b = el("button", { type: "button", class: "cmd-item", "data-op": o.key, title: o.help, on: { click: function () { select(o.key, {}); } } }, [el("i", { class: "cls " + o.class }), code("om " + o.key)]);
        items.push({ op: o, node: b });
        scroller.append(b);
      });
      find.addEventListener("input", function () {
        var q = find.value.toLowerCase().split(/\s+/).filter(Boolean);
        items.forEach(function (it) {
          var hay = ("om " + it.op.key + " " + it.op.help + " " + it.op.group).toLowerCase();
          it.node.hidden = !q.every(function (w) { return hay.indexOf(w) >= 0; });
        });
        scroller.querySelectorAll(".cmd-group").forEach(function (g) {
          var n = g.nextElementSibling, any = false;
          while (n && !n.classList.contains("cmd-group")) { if (!n.hidden) any = true; n = n.nextElementSibling; }
          g.hidden = !any;
        });
      });
      function select(key, preset) {
        var o = opsByKey[key];
        if (!o) return;
        lastOp = key;
        items.forEach(function (it) {
          if (it.op.key !== key) { it.node.removeAttribute("aria-current"); return; }
          it.node.setAttribute("aria-current", "true");
          var top = it.node.offsetTop - scroller.offsetTop; // scroll the list only, never the page
          if (top < scroller.scrollTop || top > scroller.scrollTop + scroller.clientHeight - 40) scroller.scrollTop = top - 60;
        });
        var form = opForm(o);
        pane.replaceChildren(el("section", { class: "card" }, [
          el("div", { class: "card-head" }, [el("div", { class: "grow" }, [el("h2", null, [code("om " + o.key)]), el("div", { class: "sub", text: o.help })]), badge(classText[o.class] || o.class, classBadge[o.class])]),
          el("div", { class: "card-body" }, [form]),
        ]));
        fillForm(form, preset);
        var first = form.querySelector("input:not([type=checkbox]),select,textarea");
        if (first && preset && Object.keys(preset).length) first.focus();
      }
      if (focusOp && opsByKey[focusOp.key]) { var f = focusOp; focusOp = null; select(f.key, f.preset); }
      else select(opsByKey[lastOp] ? lastOp : ops[0].key, {});
    }).catch(function (e) { fail(pane, e); });
  }
  function field(id, label, help, input) {
    return el("div", { class: "field" }, [el("label", { for: id }, [].concat(label)), input, help ? el("p", { class: "help", text: help }) : null]);
  }
  function opForm(o) {
    var form = el("form", { class: "op-form", novalidate: true });
    var uid = "f-" + o.key.replace(/\W+/g, "-");
    if (o.workspace === "need" || o.workspace === "may") {
      var sel = el("select", { id: uid + "-ws", name: "_workspace", class: "wide" });
      if (o.workspace === "may") sel.append(el("option", { value: "", text: "(none: the whole machine)" }));
      known.workspaces.filter(function (w) { return w.exists; }).forEach(function (w) { sel.append(el("option", { value: w.id, text: w.id })); });
      form.append(field(uid + "-ws", "Workspace", o.workspace === "need" ? "Runs in this workspace's folder." : "Leave empty for the whole machine.", sel));
    }
    if (o.workspace === "folder") {
      form.append(field(uid + "-folder", "Folder", "A full path to an existing folder, such as /home/me/apps.", el("input", { id: uid + "-folder", name: "_folder", class: "wide mono", placeholder: "/home/me/apps" })));
    }
    o.params.forEach(function (p) {
      var id = uid + "-" + p.name, input;
      var label = [p.kind === "secret" ? p.help : p.flag ? el("code", { text: p.flag }) : (p.name === "arg" ? "value" : p.name.replace(/_/g, " "))];
      if (p.required) label.push(el("span", { class: "req", text: "required" }));
      if (p.raise === "danger") label.push(el("span", { class: "req hot", text: "asks first" }));
      if (p.kind === "bool") {
        input = el("input", { id: id, name: p.name, type: "checkbox" });
        return form.append(el("div", { class: "field" }, [el("label", { class: "toggle" }, [input, el("span", null, [code(p.flag), p.raise === "danger" ? el("span", { class: "req hot", text: " asks first" }) : null])]),
          el("p", { class: "help", text: p.help })]));
      }
      if (p.choices && p.choices.length) {
        input = el("select", { id: id, name: p.name, class: "wide" });
        if (!p.required) input.append(el("option", { value: "", text: p.default ? "(default: " + p.default + ")" : "(none)" }));
        p.choices.forEach(function (c) { input.append(el("option", { value: c, text: c })); });
      } else if (p.kind === "list") {
        input = el("textarea", { id: id, name: p.name, rows: 2, placeholder: "one per line" });
      } else if (p.kind === "secret") {
        input = o.stdin === "raw" ? el("textarea", { id: id, name: p.name, rows: 3, autocomplete: "off", spellcheck: "false" })
          : el("input", { id: id, name: p.name, type: "password", class: "wide", autocomplete: "new-password" });
      } else {
        input = el("input", { id: id, name: p.name, class: "wide", type: p.kind === "int" ? "number" : "text", placeholder: p.default || "" });
      }
      form.append(field(id, label, p.kind === "secret" ? "Sent to the command on its input, never on its command line." : p.help, input));
    });
    if (!o.params.length && !o.workspace) form.append(el("p", { class: "muted", text: "This command takes no arguments." }));
    var preview = el("pre", { class: "cmd", hidden: true });
    var runnable = o.class === "read" || o.class === "change" || o.class === "danger";
    var go = el("button", { type: "submit", class: "btn " + (runnable ? (o.class === "danger" ? "danger" : "primary") : ""), "data-act": runnable && o.class !== "read" ? "1" : null },
      [icon(runnable ? "play" : "copy"), runnable ? (o.class === "danger" ? "Run…" : "Run") : "Show the command"]);
    var showBtn = el("button", { type: "button", class: "btn ghost", on: { click: function () {
      var v = collect(form, o);
      dry(Object.assign({ op: o.key, workspace: v.workspace, args: v.args }, v.folder ? { folder: v.folder } : {})).then(function (d) {
        preview.textContent = "$ " + shellLine(d);
      }).catch(function (e) { preview.textContent = String(e.message || e); }).then(function () { preview.hidden = false; });
    } } }, [icon("terminal"), "Show command"]);
    form.append(el("div", { class: "op-actions" }, [go, runnable ? showBtn : null, o.reason ? el("span", { class: "muted", text: "Not run here: " + o.reason + "." }) : null]), preview);
    form.addEventListener("submit", function (e) {
      e.preventDefault();
      var v = collect(form, o);
      call(o.key, v.workspace, v.args, "om " + o.key, v.folder ? { folder: v.folder } : null);
    });
    go.disabled = running && runnable && o.class !== "read";
    return form;
  }
  function collect(form, o) {
    var out = { workspace: "", folder: "", args: {} };
    var ws = form.querySelector("[name=_workspace]"), folder = form.querySelector("[name=_folder]");
    if (ws) out.workspace = ws.value;
    if (folder) out.folder = folder.value.trim();
    o.params.forEach(function (p) {
      var inp = form.querySelector("[name='" + p.name + "']");
      if (!inp) return;
      if (p.kind === "bool") { if (inp.checked) out.args[p.name] = true; return; }
      if (p.kind === "list") {
        var items = inp.value.split("\n").map(function (s) { return s.trim(); }).filter(Boolean);
        if (items.length) out.args[p.name] = items;
        return;
      }
      if (inp.value !== "") out.args[p.name] = p.kind === "secret" ? inp.value : inp.value.trim();
    });
    return out;
  }
  function fillForm(form, preset) {
    if (!form || !preset) return;
    var ws = form.querySelector("[name=_workspace]");
    if (ws && preset.workspace) ws.value = preset.workspace;
    Object.keys(preset.args || {}).forEach(function (k) {
      var inp = form.querySelector("[name='" + k + "']");
      if (!inp) return;
      if (inp.type === "checkbox") inp.checked = !!preset.args[k];
      else inp.value = Array.isArray(preset.args[k]) ? preset.args[k].join("\n") : preset.args[k];
    });
  }

  // ---------- palette: Ctrl+K ----------
  var pal = document.getElementById("palette"), palIn = document.getElementById("palette-input"), palList = document.getElementById("palette-list");
  var palItems = [], palSel = 0;
  var tabTitles = { overview: ["Overview", "grid"], core: ["Core", "cpu"], backups: ["Backups", "archive"], domains: ["Domains", "globe"], settings: ["Settings", "sliders"], commands: ["All commands", "terminal"] };
  function paletteEntries() {
    var out = [];
    Object.keys(tabTitles).forEach(function (t) { out.push({ label: "Go to " + tabTitles[t][0], hint: "page", ico: tabTitles[t][1], run: function () { show(t); } }); });
    known.workspaces.filter(function (w) { return w.exists; }).forEach(function (w) {
      (known.services[w.id] || []).forEach(function (s) {
        var svc = s.service, name = w.id + " / " + svc;
        out.push({ label: "Logs: " + name, hint: "service", ico: "logs", run: function () { openLogs(w.id, svc); } });
        out.push({ label: "Restart: " + name, hint: "service", ico: "refresh", run: function () { call("restart", w.id, { target: svc }, "Restart " + name); } });
        out.push({ label: "Stop: " + name, hint: "service", ico: "stop", run: function () { call("stop", w.id, { target: svc }, "Stop " + name); } });
        out.push({ label: "Start: " + name, hint: "service", ico: "play", run: function () { call("start", w.id, { target: svc }, "Start " + name); } });
        out.push({ label: "Edit: " + name, hint: "service", ico: "edit", run: function () { openOp("edit", { workspace: w.id, args: { service: svc } }); } });
      });
    });
    ops.forEach(function (o) { out.push({ label: "om " + o.key, hint: o.help, ico: "terminal", run: function () { openOp(o.key, {}); } }); });
    return out;
  }
  function renderPalette() {
    var q = palIn.value.toLowerCase().split(/\s+/).filter(Boolean);
    palItems = paletteEntries().filter(function (it) {
      var hay = (it.label + " " + it.hint).toLowerCase();
      return q.every(function (w) { return hay.indexOf(w) >= 0; });
    }).slice(0, 60);
    palSel = Math.min(palSel, Math.max(0, palItems.length - 1));
    palList.replaceChildren.apply(palList, palItems.map(function (it, i) {
      var li = el("li", { role: "option", "aria-selected": i === palSel ? "true" : "false", id: "pal-" + i }, [icon(it.ico), el("span", { class: "lbl", text: it.label }), el("span", { class: "muted", text: it.hint })]);
      li.addEventListener("mousedown", function (e) { e.preventDefault(); pick(i); });
      return li;
    }));
    if (palItems.length) palIn.setAttribute("aria-activedescendant", "pal-" + palSel);
    var cur = document.getElementById("pal-" + palSel);
    if (cur) cur.scrollIntoView({ block: "nearest" });
  }
  function pick(i) {
    var it = palItems[i];
    pal.close();
    if (it) it.run();
  }
  function openPalette() {
    loadOps().then(function () {
      palIn.value = "";
      palSel = 0;
      renderPalette();
      if (!pal.open) pal.showModal();
      palIn.focus();
    });
  }
  palIn.addEventListener("input", function () { palSel = 0; renderPalette(); });
  palIn.addEventListener("keydown", function (e) {
    if (e.key === "ArrowDown") { palSel = Math.min(palSel + 1, palItems.length - 1); renderPalette(); e.preventDefault(); }
    else if (e.key === "ArrowUp") { palSel = Math.max(palSel - 1, 0); renderPalette(); e.preventDefault(); }
    else if (e.key === "Enter") { pick(palSel); e.preventDefault(); }
    else if (e.key === "Escape") { pal.close(); e.preventDefault(); }
  });
  pal.addEventListener("click", function (e) { if (e.target === pal) pal.close(); });
  document.getElementById("palette-open").addEventListener("click", openPalette);
  document.addEventListener("keydown", function (e) {
    if ((e.ctrlKey || e.metaKey) && (e.key === "k" || e.key === "K")) { e.preventDefault(); openPalette(); }
  });

  // ---------- live: refresh when containers start, stop or go away ----------
  var live = document.getElementById("live"), liveText = document.getElementById("live-text"), missed = false, refreshTimer = null;
  function liveState(text, cls) { liveText.textContent = text; live.className = "live " + (cls || ""); }
  function editing() {
    var a = document.activeElement;
    return a && main.contains(a) && /^(INPUT|SELECT|TEXTAREA)$/.test(a.tagName);
  }
  function changed() {
    if (current !== "overview" && current !== "core") { loadCore().catch(function () {}); return; }
    if (document.visibilityState !== "visible" || running || editing() || document.querySelector("details.menu[open]")) { missed = true; return; }
    clearTimeout(refreshTimer);
    refreshTimer = setTimeout(function () { show(current, true); }, 800);
  }
  function watch() {
    api("/api/events").then(function (r) {
      if (r.status === 404) { liveState("live updates off", ""); return; }
      if (!r.ok) throw new Error(r.statusText);
      liveState("live", "on");
      var buf = "";
      return readStream(r, function (t) {
        buf += t;
        var lines = buf.split("\n");
        buf = lines.pop();
        lines.forEach(function (l) { if (l === "change") changed(); });
      }).then(function () { throw new Error("ended"); });
    }).catch(function () {
      liveState("reconnecting…", "wait");
      setTimeout(watch, 5000);
    });
  }
  document.addEventListener("visibilitychange", function () {
    if (document.visibilityState === "visible" && missed) { missed = false; changed(); }
  });
  live.addEventListener("click", function () { show(current, true); });

  // ---------- tabs ----------
  var tabs = { overview: overview, core: core, backups: backups, domains: domains, settings: settings, commands: commands };
  function show(name, keepScroll) {
    var y = window.scrollY;
    current = name;
    Array.prototype.forEach.call(nav.querySelectorAll("button"), function (b) {
      if (b.getAttribute("data-tab") === name) b.setAttribute("aria-current", "true");
      else b.removeAttribute("aria-current");
    });
    var p = tabs[name]();
    if (p && p.then) p.then(function () { setBusy(running); if (keepScroll) window.scrollTo(0, y); });
  }
  nav.addEventListener("click", function (e) {
    var b = e.target.closest("button[data-tab]");
    if (b) { show(b.getAttribute("data-tab")); main.focus(); }
  });
  loadOps().catch(function () {});
  show("overview");
  watch();
})();
