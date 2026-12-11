(function () {
  "use strict";

  // The session token comes in the address' fragment (never sent to any server); keep it out of history.
  var token = location.hash.slice(1);
  window.history.replaceState(null, "", location.pathname);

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
  // Whatever a page reads is remembered with how to read it again; the live check below needs nothing else, so a new
  // page or report is live without code of its own. fresh holds what that check just read, for the redraw.
  var reads = {}, fresh = {};
  function source(key, live, get) {
    var at = turn, hit = fresh[key];
    delete fresh[key];
    return (hit !== undefined ? Promise.resolve(hit) : get({})).then(function (text) {
      if (live && at === turn && !reads[key]) reads[key] = { text: text, get: get };
      return text;
    });
  }
  function bodyOf(r) { return r.text().then(function (t) { if (!r.ok) throw new Error(t || r.statusText); return t; }); }
  function getJSON(path) {
    var at = turn;
    return source(path, !/^\/api\/(commands|file|stats|inspect)/.test(path), function (headers) {
      return api(path, { headers: headers }).then(bodyOf);
    }).then(function (text) {
      var data = JSON.parse(text);
      if (path !== "/api/commands" && !/^\/api\/file/.test(path)) remember(at, SOURCES[path] || path.replace(/^\/api\//, ""), data);
      return data;
    });
  }
  function postRun(body, signal, headers) {
    return api("/api/run", { method: "POST", headers: Object.assign({ "Content-Type": "application/json" }, headers), body: JSON.stringify(body), signal: signal });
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
  function seconds(duration) {
    var unit = { h: 3600, m: 60, s: 1, ms: 1e-3, "\u00b5s": 1e-6, us: 1e-6, ns: 1e-9 }, re = /([\d.]+)(h|ms|\u00b5s|us|ns|m|s)/g, total = 0, x;
    while ((x = re.exec(duration))) total += parseFloat(x[1]) * unit[x[2]];
    return total;
  }
  var samples = {};
  function statsByName(list) {
    var m = {}, now = Date.now() / 1000;
    (Array.isArray(list) ? list : []).forEach(function (s) {
      var cpu = parseFloat(s.cpu_percent) || 0, last = samples[s.name];
      if (s.cpu_time) {
        var used = seconds(String(s.cpu_time));
        if (last && used >= last.used && now > last.at) cpu = 100 * (used - last.used) / (now - last.at);
        samples[s.name] = { used: used, at: now };
      }
      m[s.name] = { cpu: cpu, mem: bytes(String(s.mem_usage || "").split("/")[0]) };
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
    var change = d.class !== "read", result = false;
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
        result = ok;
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
        return result;
      });
  }
  // capture runs a report for a page and resolves to what it printed (without the exit line).
  function runBody(key, ws, args) { return { op: key, workspace: ws || "", args: args || {} }; }
  var ON_DEMAND = ["doctor", "check", "labels", "preview list"]; // slow probes, or asked for once by a form
  function capture(key, ws, args) {
    var at = turn, body = runBody(key, ws, args);
    return source(JSON.stringify(body), ON_DEMAND.indexOf(key) < 0, function (headers) {
      return postRun(body, undefined, headers).then(bodyOf);
    }).then(function (t) {
      var x = exitOf(t);
      if (args && args.json) {
        try { remember(at, "om " + key + (ws ? " (" + ws + ")" : ""), JSON.parse(x.body)); } catch (e) { /* the page says what went wrong */ }
      }
      return x;
    });
  }

  // ---------- everything om reports: any data, with no knowledge of its fields ----------
  // Whatever a page loads is also kept as it came, so a field or a report a page does not draw can still be read there.
  var turn = 0, loaded = {};
  var SOURCES = { "/api/workspaces": "om list", "/api/core": "om status", "/api/settings": "om config show" };
  var more = el("div", { class: "all-fields" });
  main.after(more);
  function remember(at, source, data) { if (at === turn) loaded[source] = data; }
  function anyView(v) {
    if (v === null || v === undefined || v === "") return el("span", { class: "muted", text: "—" });
    if (typeof v !== "object") return el("span", { text: yesNo(v) });
    var keys = Object.keys(v);
    if (!keys.length) return el("span", { class: "muted", text: "none" });
    if (Array.isArray(v)) {
      if (v.every(function (x) { return x === null || typeof x !== "object"; })) return el("span", { text: v.map(yesNo).join(", ") });
      if (v.every(function (x) { return x && typeof x === "object" && !Array.isArray(x); })) {
        var cols = [];
        v.forEach(function (row) { Object.keys(row).forEach(function (c) { if (cols.indexOf(c) < 0) cols.push(c); }); });
        return el("div", { class: "scroll" }, [el("table", null, [
          el("thead", null, [el("tr", null, cols.map(function (c) { return el("th", { scope: "col", text: c }); }))]),
          el("tbody", null, v.map(function (row) { return el("tr", null, cols.map(function (c) { return el("td", null, [anyView(row[c])]); })); }))])]);
      }
    }
    return kv(keys.map(function (k) { return [k, anyView(v[k])]; }));
  }
  function foldOut(open) {
    var body = el("div");
    var box = el("details", null, [el("summary", { text: "Everything om reports on this page" }), body]);
    box.addEventListener("toggle", function () {
      if (!box.open) return;
      var names = Object.keys(loaded).sort();
      body.replaceChildren.apply(body, names.length ? names.map(function (n) { return card(n, "", null, el("div", { class: "card-body" }, [anyView(loaded[n])])); })
        : [el("p", { class: "muted", text: "Nothing loaded yet." })]);
    });
    box.open = open;
    more.replaceChildren(box);
  }
  // allData lists every read command that can answer in JSON, from om's own command list.
  function allData() {
    var box = el("div");
    main.replaceChildren(pageHead("All data", "Every report om can give as data, from its own command list: a new one appears here by itself."), box);
    return Promise.all([loadOps(), getJSON("/api/workspaces").catch(function () { return []; })]).then(function (r) {
      box.replaceChildren.apply(box, ops.filter(function (o) {
        return o.class === "read" && o.params.some(function (p) { return p.name === "json"; });
      }).map(function (o) {
        var out = el("div", { class: "card-body" }), pick = null, actions = [];
        if (o.workspace) {
          pick = el("select", { "aria-label": "Workspace for om " + o.key }, (o.workspace === "need" ? [] : [el("option", { value: "", text: "whole machine" })])
            .concat(r[1].map(function (w) { return el("option", { value: w.id, text: w.id }); })));
          actions.push(pick);
        }
        if (o.params.some(function (p) { return p.required; })) {
          actions.push(btn("Open…", function () { openOp(o.key, {}); }, "sm", "terminal"));
        } else {
          var draw = function (x) {
            var data;
            try { data = JSON.parse(x.body); } catch (e) { out.replaceChildren(el("pre", { text: x.body })); return; }
            out.replaceChildren(anyView(data));
          };
          actions.push(btn("Load", function () {
            var ws = pick ? pick.value : "", key = JSON.stringify(runBody(o.key, ws, { json: true }));
            out.replaceChildren(el("div", { class: "skel" }));
            Object.keys(reads).forEach(function (k) { if (reads[k].card === out) delete reads[k]; });
            delete reads[key];
            capture(o.key, ws, { json: true }).then(function (x) {
              draw(x);
              if (reads[key]) { reads[key].card = out; reads[key].apply = function (t) { draw(exitOf(t)); }; }
            }).catch(function (e) { fail(out, e); });
          }, "sm", "download"));
        }
        return card("om " + o.key, o.help, actions, out);
      }));
    });
  }

  // ---------- Logs: one service, or a whole workspace merged, each service in its colour ----------
  var MAX_LINES = 5000;
  var logs = { box: document.getElementById("logs"), out: document.getElementById("logs-out"), title: document.getElementById("logs-title"),
    follow: document.getElementById("logs-follow"), filter: document.getElementById("logs-filter"), pauseBtn: document.getElementById("logs-pause"),
    wrap: document.getElementById("logs-wrap"), problems: document.getElementById("logs-problems"), count: document.getElementById("logs-count"),
    ctls: [], target: null, paused: false, held: [], n: 0 };
  var ERR = /\b(error|err|fatal|panic|exception|traceback|critical|failed)\b/i, WARN = /\b(warn|warning|deprecated)\b/i;
  function closeLogs() {
    logs.ctls.forEach(function (c) { c.abort(); });
    logs.ctls = [];
    logs.box.hidden = true;
  }
  function lineVisible(div) {
    var f = logs.filter.value.toLowerCase();
    if (logs.problems.checked && !/\b(err|warn)\b/.test(div.className)) return false;
    return !f || div.textContent.toLowerCase().indexOf(f) >= 0;
  }
  function addLine(src, color, text) {
    var div = el("div", { class: "line" + (ERR.test(text) ? " err" : WARN.test(text) ? " warn" : "") }, [src ? el("span", { class: "src c" + color, text: src }) : null, el("span", { class: "msg", text: text })]);
    div.hidden = !lineVisible(div);
    var stick = logs.out.scrollTop + logs.out.clientHeight >= logs.out.scrollHeight - 30;
    logs.out.append(div);
    logs.n++;
    while (logs.out.childElementCount > MAX_LINES) logs.out.firstChild.remove();
    if (stick) logs.out.scrollTop = logs.out.scrollHeight;
  }
  function countText() { logs.count.textContent = logs.n + " lines" + (logs.paused ? " · paused, " + logs.held.length + " new" : ""); }
  function refilter() { Array.prototype.forEach.call(logs.out.children, function (d) { d.hidden = !lineVisible(d); }); }
  // openLogs follows one service (svc) or every service of the workspace (svcs), up to 8 at once.
  function openLogs(ws, svc, svcs) {
    closeLogs();
    var list = svcs ? svcs.slice(0, 8) : [svc];
    logs.target = [ws, svc, svcs];
    logs.title.textContent = svcs ? ws + " · every service" + (svcs.length > 8 ? " (first 8)" : "") : ws + " / " + svc;
    logs.out.replaceChildren();
    logs.n = 0; logs.held = []; logs.paused = false; logs.pauseBtn.textContent = "Pause";
    logs.box.hidden = false;
    countText();
    list.forEach(function (s, i) {
      var ctl = new AbortController(), buf = "";
      logs.ctls.push(ctl);
      api("/api/logs/" + encodeURIComponent(ws) + "/" + encodeURIComponent(s) + (logs.follow.checked ? "?follow=1" : ""), { signal: ctl.signal })
        .then(function (r) {
          if (!r.ok) return r.text().then(function (t) { throw new Error(t); });
          return readStream(r, function (t) {
            buf += t;
            var parts = buf.split("\n");
            buf = parts.pop();
            parts.forEach(function (l) {
              if (/^\[om exited with code \d+\]$/.test(l) || (l === "" && !svcs)) return;
              if (logs.paused) logs.held.push([svcs ? s : "", i % 8, l]);
              else addLine(svcs ? s : "", i % 8, l);
            });
            countText();
          });
        })
        .catch(function (e) { if (e.name !== "AbortError") addLine(svcs ? s : "", i % 8, String(e.message || e)); });
    });
  }
  logs.pauseBtn.addEventListener("click", function () {
    logs.paused = !logs.paused;
    logs.pauseBtn.textContent = logs.paused ? "Resume" : "Pause";
    if (!logs.paused) { logs.held.forEach(function (x) { addLine(x[0], x[1], x[2]); }); logs.held = []; }
    countText();
  });
  logs.wrap.addEventListener("change", function () { logs.out.classList.toggle("wrap", logs.wrap.checked); });
  logs.problems.addEventListener("change", refilter);
  logs.filter.addEventListener("input", refilter);
  document.getElementById("logs-download").addEventListener("click", function () {
    var text = Array.prototype.map.call(logs.out.children, function (d) { return d.textContent; }).join("\n") + "\n";
    var a = el("a", { href: URL.createObjectURL(new Blob([text], { type: "text/plain" })), download: (logs.target ? logs.target[0] + "-" + (logs.target[1] || "all") : "logs") + ".log" });
    document.body.append(a); a.click(); a.remove();
  });
  document.getElementById("logs-close").addEventListener("click", closeLogs);
  logs.follow.addEventListener("change", function () { if (logs.target && !logs.box.hidden) openLogs(logs.target[0], logs.target[1], logs.target[2]); });

  // ---------- the sheet: details, the compose editor, the add wizard ----------
  var sheet = { box: document.getElementById("sheet"), title: document.getElementById("sheet-title"), body: document.getElementById("sheet-body") };
  // unsaved says whether the sheet holds an edit that closing or replacing it would lose.
  var unsaved = null, sheetLive = null, sheetTurn = 0;
  function mayDiscard() { return !(unsaved && unsaved()) || window.confirm("Discard your unsaved changes to this compose file?"); }
  function closeSheet() {
    if (!mayDiscard()) return;
    unsaved = null;
    sheetLive = null;
    sheetTurn++;
    sheet.box.hidden = true;
  }
  window.addEventListener("beforeunload", function (e) {
    if (unsaved && unsaved()) { e.preventDefault(); e.returnValue = ""; }
  });
  function openSheet(title, kids) {
    if (!mayDiscard()) return false;
    unsaved = null;
    sheetLive = null;
    sheetTurn++;
    sheet.box.classList.remove("wide");
    sheet.title.textContent = title;
    sheet.body.replaceChildren.apply(sheet.body, kids);
    sheet.box.hidden = false;
    sheet.body.scrollTop = 0;
    return true;
  }
  document.getElementById("sheet-close").addEventListener("click", closeSheet);

  document.addEventListener("keydown", function (e) {
    if (e.key !== "Escape" || document.querySelector("dialog[open]")) return;
    if (!act.box.hidden) act.box.hidden = true;
    else if (!logs.box.hidden) closeLogs();
    else if (!cons.box.hidden) closeConsole();
    else if (!sheet.box.hidden) closeSheet();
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
      el("div", { class: "tiles", id: "tiles" }), el("div", { id: "dash-links" }), el("div", { id: "wss" }, [skeleton(3)]));
    return Promise.all([getJSON("/api/workspaces"), getJSON("/api/stats").catch(function () { return []; }), loadCore().catch(function () { return null; })]).then(function (res) {
      var list = res[0] || [];
      known.workspaces = list;
      if (!Object.keys(known.stats).length) known.stats = statsByName(res[1]);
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
    head.append(btn("Add…", function () { openFlow("add", w.id); }, "primary sm", "plus"),
      menu([["Start all", function () { call("start", w.id, {}, "Start " + w.id); }, "play"],
        ["Restart all", function () { call("restart", w.id, {}, "Restart " + w.id); }, "refresh"],
        ["Stop all", function () { call("stop", w.id, {}, "Stop " + w.id); }, "stop"], null,
        ["Logs of every service", function () { openLogs(w.id, null, (known.services[w.id] || []).map(function (s) { return s.service; })); }, "logs", "", true],
        ["Edit compose files…", function () { openEditor(w.id); }, "edit", "", true],
        ["Previews…", function () { openPreviews(w.id); }, "layers", "", true], null,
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
        grid.replaceChildren(el("div", { class: "empty card" }, ["Nothing here yet. ", el("strong", { text: "Add…" }), " asks what you are adding: an app or service, a script, or your own code."]));
        return;
      }
      var urls = {}, route = {};
      ((d.routes && d.routes.routes) || []).forEach(function (r) {
        var u = urls[r.service] = urls[r.service] || {};
        Object.keys(r.urls || {}).forEach(function (k) { u[k] = [].concat(u[k] || [], r.urls[k] || []); });
        if (r.protocol !== "tcp") route[r.service] = r;
      });
      var dash = document.getElementById("dash-links");
      if (dash && !dash.firstChild && d.routes) {
        var all = links(d.routes.dashboard, "Dashboard addresses", ", public services only");
        if (all) dash.append(all);
      }
      grid.replaceChildren.apply(grid, services.map(function (s) { return serviceCard(w.id, s, urls[s.service] || {}, route[s.service]); }));
    }).catch(function (e) { fail(grid, e); });
  }
  // ---------- Service settings: a control for every label om reads, built from `om labels`, nothing listed here ----------
  function labelField(l) {
    var old = l.value === undefined ? "" : String(l.value), id = "lbl-" + l.name.replace(/\W+/g, "-"), input, read, list = null;
    var kind = l.input === "switch" && old && old !== l.choices[0] ? "text" : l.input;
    if (kind === "fixed") {
      return old ? { name: l.name, old: old, read: function () { return old; }, node: field(id, [code(l.name)], l.help, el("div", { class: "mono", text: old })) } : null;
    }
    if (kind === "switch") {
      input = el("input", { id: id, type: "checkbox" });
      input.checked = old === l.choices[0];
      read = function () { return input.checked ? l.choices[0] : ""; };
      return { name: l.name, old: old, read: read, node: el("div", { class: "field" }, [el("label", { class: "toggle" }, [input, code(l.name + "=" + l.choices[0])]), el("p", { class: "help", text: l.help })]) };
    }
    if (kind === "choice") {
      input = el("select", { id: id, class: "wide" }, [el("option", { value: "", text: "(not set)" })].concat(
        (old && l.choices.indexOf(old) < 0 ? [old] : []).concat(l.choices).map(function (c) { return el("option", { value: c, text: c }); })));
    } else {
      input = el("input", { id: id, class: "wide mono", type: "text", placeholder: "e.g. " + l.example, spellcheck: "false" });
      if (l.choices.length) {
        input.setAttribute("list", id + "-list");
        list = el("datalist", { id: id + "-list" }, l.choices.map(function (c) { return el("option", { value: c }); }));
      }
    }
    input.value = old;
    return { name: l.name, old: old, read: function () { return input.value.trim(); }, node: el("div", null, [field(id, [code(l.name)], l.help, input), list]) };
  }
  function openSettings(ws, svc) {
    if (!openSheet("Service settings · " + ws + " / " + svc, [el("div", { class: "skel" })])) return;
    Promise.all([capture("labels", ws, { service: svc, json: true }), getJSON("/api/workspace/" + encodeURIComponent(ws))]).then(function (r) {
      var data;
      try { data = JSON.parse(r[0].body); } catch (e) { throw new Error(r[0].body); }
      var fields = [], kids = [], group = null;
      data.labels.forEach(function (l) {
        var f = labelField(l);
        if (!f) return;
        if (l.group !== group) { group = l.group; kids.push(el("h3", { text: group })); }
        fields.push(f);
        kids.push(f.node);
      });
      // the same changes may go to other services of the workspace
      var others = (((r[1].status || {}).workspace || {}).services || []).map(function (s) { return s.service; }).filter(function (n) { return n !== svc; });
      var boxes = others.map(function (n) { return el("input", { type: "checkbox", value: n }); });
      var all = el("input", { type: "checkbox" });
      all.addEventListener("change", function () { boxes.forEach(function (b) { b.checked = all.checked; }); });
      if (others.length) {
        kids.push(el("h3", { text: "Also apply my changes to" }), el("div", { class: "chips" }, [el("label", { class: "toggle" }, [all, el("strong", { text: "all services" })])]
          .concat(others.map(function (n, i) { return el("label", { class: "toggle" }, [boxes[i], n]); }))));
      }
      function changes() { return fields.filter(function (f) { return f.read() !== f.old; }); }
      var save = el("button", { type: "button", class: "btn", "data-act": "1" }, [icon("check"), "Save and apply"]);
      var count = el("span", { class: "muted" });
      function mark() {
        var n = changes().length;
        save.classList.toggle("primary", n > 0);
        count.textContent = n ? n + " unsaved " + (n === 1 ? "change" : "changes") : "No changes";
      }
      unsaved = function () { return changes().length > 0; };
      save.addEventListener("click", function () {
        var c = changes(), args = {};
        if (!c.length) return;
        var targets = [svc].concat(boxes.filter(function (b) { return b.checked; }).map(function (b) { return b.value; }));
        var lines = c.map(function (f) { return f.read() ? f.name + "=" + f.read() : "remove " + f.name; });
        if (!window.confirm("Apply to " + targets.join(", ") + ":\n\n" + lines.join("\n"))) return;
        var set = c.filter(function (f) { return f.read(); }).map(function (f) { return f.name + "=" + f.read(); });
        var unset = c.filter(function (f) { return !f.read(); }).map(function (f) { return f.name; });
        if (set.length) args.label = set;
        if (unset.length) args.unset = unset;
        targets.reduce(function (done, t) {
          return done.then(function (ok) { return ok && call("edit", ws, Object.assign({ service: t }, args), "Settings of " + ws + " / " + t); });
        }, Promise.resolve(true)).then(function (ok) {
          if (ok) { unsaved = null; openSettings(ws, svc); }
        });
      });
      var box = el("div", { class: "steps" }, kids.concat([el("div", { class: "savebar" }, [save, count])]));
      box.addEventListener("input", mark);
      box.addEventListener("change", mark);
      sheet.body.replaceChildren(box);
      mark();
    }).catch(function (e) { fail(sheet.body, e); });
  }

  // loginItem switches om.auth for one web service: the same as `om edit <svc> --label om.auth=off` or --unset om.auth.
  function loginItem(ws, svc, route) {
    if (route.om_login === false) {
      return ["Ask for om's login again", function () { call("edit", ws, { service: svc, unset: ["om.auth"] }, "Ask for om's login on " + ws + " / " + svc); }, "shield"];
    }
    return ["Skip om's login…", function () {
      if (window.confirm("om will ask for no login on " + svc + ": only the app's own accounts protect it. For an app with accounts of its own. Continue?")) {
        call("edit", ws, { service: svc, label: ["om.auth=off"] }, "Skip om's login on " + ws + " / " + svc);
      }
    }, "shield"];
  }
  // links lists every address om gives, by who can use it; a kind this page has no words for shows under its own name.
  function links(urls, title, limit) {
    var words = { this_machine: "this machine", vpn: "your VPN devices", lan: "LAN" + limit, vpn_guests: "VPN guests" + limit };
    var kinds = Object.keys(words).concat(Object.keys(urls || {}).filter(function (k) { return !words[k]; })), rows = [];
    kinds.forEach(function (k) {
      [].concat((urls || {})[k] || []).forEach(function (u) {
        var href = safeURL(u);
        rows.push(el("li", null, [href ? el("a", { href: href, target: "_blank", rel: "noopener noreferrer", text: u }) : code(u),
          el("button", { type: "button", class: "btn ghost sm", text: "Copy", on: { click: function () { copy(u, this); } } }),
          el("span", { class: "muted", text: words[k] || k })]));
      });
    });
    return rows.length ? el("details", { class: "links" }, [el("summary", { text: title + " (" + rows.length + ")" }), el("ul", null, rows)]) : null;
  }
  function usage(containers) {
    var u = { cpu: 0, mem: 0 };
    Object.keys(containers || {}).forEach(function (n) { if (known.stats[n]) { u.cpu += known.stats[n].cpu; u.mem += known.stats[n].mem; } });
    return u;
  }
  var meters = []; // redraws of the page's CPU and memory meters
  function serviceMeters(ws, s, up) {
    var cpuText = el("b"), memText = el("b"), cpuBar = bar(0, false), memBar = bar(0, false);
    function draw() {
      var u = usage(s.containers), max = Math.max.apply(null, [1].concat((known.services[ws] || []).map(function (o) { return usage(o.containers).mem; })));
      cpuText.textContent = up ? u.cpu.toFixed(1) + "%" : "—";
      memText.textContent = human(u.mem);
      cpuBar.className = "bar" + (u.cpu > 80 ? " hot" : "");
      cpuBar.firstChild.style.width = Math.max(0, Math.min(100, u.cpu)).toFixed(1) + "%";
      memBar.firstChild.style.width = Math.min(100, 100 * u.mem / max).toFixed(1) + "%";
    }
    draw();
    meters.push(draw);
    return el("div", { class: "meters" }, [el("div", { class: "meter" }, [el("div", { class: "lbl" }, ["CPU", cpuText]), cpuBar]),
      el("div", { class: "meter" }, [el("div", { class: "lbl" }, ["Memory", memText]), memBar])]);
  }
  function serviceCard(ws, s, u, route) {
    var notes = (route && route.notes) || [];
    var st = svcState(s), svc = s.service, name = ws + " / " + svc;
    var href = [].concat(u.this_machine || [], u.lan || []).map(safeURL).filter(Boolean)[0] || null;
    var primary = st.up
      ? btn("Logs", function () { openLogs(ws, svc); }, "sm", "logs")
      : btn("Start", function () { call("start", ws, { target: svc }, "Start " + name); }, "primary sm", "play");
    // the login switch sits after the editing items, only for a service with a web page
    function withLogin(items) {
      if (route) items.splice(items.map(function (i) { return i && i[0]; }).indexOf("Service settings…") + 1, 0, loginItem(ws, svc, route));
      return items;
    }
    return el("article", { class: "svc" + (st.up ? "" : " off"), "aria-label": svc }, [
      el("div", { class: "svc-top" }, [dot(st.cls), el("span", { class: "svc-name grow", text: svc, title: svc }),
        badge(s.scope || "private", s.scope === "public" ? "accent" : ""),
        menu(withLogin([["Restart", function () { call("restart", ws, { target: svc }, "Restart " + name); }, "refresh"],
          st.up ? ["Stop", function () { call("stop", ws, { target: svc }, "Stop " + name); }, "stop"] : ["Start", function () { call("start", ws, { target: svc }, "Start " + name); }, "play"],
          ["Logs", function () { openLogs(ws, svc); }, "logs", "", true],
          ["Console", function () { openConsole(ws, svc); }, "terminal", "", true],
          ["Details", function () { openDetails(ws, svc); }, "search", "", true], null,
          ["Edit compose file…", function () { openEditor(ws, svc); }, "edit", "", true],
          ["Service settings…", function () { openSettings(ws, svc); }, "sliders", "", true],
          ["Update image", function () { call("update", ws, { target: svc }, "Update " + name); }, "download"], null,
          ["Disable", function () { call("disable", ws, { service: svc }, "Disable " + name); }, "stop"],
          ["Remove…", function () { call("remove", ws, { service: svc }, "Remove " + name); }, "trash", "danger"]]), "Actions for " + svc)]),
      el("div", { class: "svc-url" }, href ? [icon("external"), el("a", { href: href, target: "_blank", rel: "noopener noreferrer", text: href.replace(/^https?:\/\//, "").replace(/\/$/, "") })]
        : [el("span", { class: "muted", text: "no web address" })]),
      links(u, "All links", ""),
      notes.length ? el("div", { class: "chips" }, notes.map(function (n) { return badge(n.text, n.level); })) : null,
      serviceMeters(ws, s, st.up),
      el("div", { class: "svc-foot" }, [el("span", { class: "muted grow", text: st.text }), primary,
        st.up ? btn("Restart", function () { call("restart", ws, { target: svc }, "Restart " + name); }, "ghost sm", "refresh") : null]),
    ]);
  }

  // ---------- Console: one `om shell` kept open, a line at a time ----------
  var cons = { box: document.getElementById("console"), out: document.getElementById("console-out"), stateEl: document.getElementById("console-state"),
    title: document.getElementById("console-title"), input: document.getElementById("console-input"), id: null, ctl: null, hist: [], hi: 0 };
  function consState(t, c) { cons.stateEl.textContent = t; cons.stateEl.className = "badge " + (c || ""); }
  function postConsole(body) {
    return api("/api/console/" + cons.id, { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify(body) });
  }
  function closeConsole() {
    if (cons.id) postConsole({ stop: true }).catch(function () {});
    if (cons.ctl) cons.ctl.abort();
    cons.ctl = null; cons.id = null;
    cons.box.hidden = true;
  }
  function openConsole(ws, svc) {
    closeConsole();
    act.box.hidden = true;
    cons.title.textContent = ws + " / " + svc;
    cons.out.textContent = "A shell in " + svc + " (om shell " + svc + "). Each line you type runs there; cd and variables persist.\nFull-screen programs (vim, top) need a real terminal.\n\n";
    consState("connecting", "busy");
    cons.box.hidden = false;
    cons.input.focus();
    var ctl = new AbortController(), first = true, buf = "";
    cons.ctl = ctl;
    api("/api/console", { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ workspace: ws, service: svc }), signal: ctl.signal })
      .then(function (r) {
        if (!r.ok) return r.text().then(function (t) { throw new Error(t || r.statusText); });
        return readStream(r, function (t) {
          if (first) {
            buf += t;
            var k = buf.indexOf("\n");
            if (k < 0) return;
            var m = /^session (\w+)$/.exec(buf.slice(0, k));
            cons.id = m ? m[1] : null;
            t = buf.slice(k + 1);
            first = false;
            consState("connected", "ok");
          }
          append(cons.out, t);
        });
      })
      .then(function () {
        if (cons.ctl !== ctl) return;
        cons.id = null;
        var x = exitOf(cons.out.textContent);
        consState(x.code === 0 ? "ended" : "ended (" + x.code + ")", "");
      })
      .catch(function (e) {
        if (e.name === "AbortError" || cons.ctl !== ctl) return;
        cons.id = null;
        append(cons.out, "\n" + String(e.message || e) + "\n");
        consState("closed", "bad");
      });
  }
  document.getElementById("console-form").addEventListener("submit", function (e) {
    e.preventDefault();
    var line = cons.input.value;
    if (!cons.id) return;
    append(cons.out, "$ " + line + "\n");
    if (line) { cons.hist.push(line); if (cons.hist.length > 200) cons.hist.shift(); }
    cons.hi = cons.hist.length;
    cons.input.value = "";
    postConsole({ line: line }).then(function (r) { if (!r.ok) return r.text().then(function (t) { append(cons.out, t + "\n"); }); });
  });
  cons.input.addEventListener("keydown", function (e) {
    if (e.key === "ArrowUp" && cons.hi > 0) { cons.hi--; cons.input.value = cons.hist[cons.hi]; e.preventDefault(); }
    else if (e.key === "ArrowDown") { cons.hi = Math.min(cons.hist.length, cons.hi + 1); cons.input.value = cons.hist[cons.hi] || ""; e.preventDefault(); }
  });
  document.getElementById("console-stop").addEventListener("click", function () { if (cons.id) postConsole({ stop: true }); });
  document.getElementById("console-close").addEventListener("click", closeConsole);

  // ---------- Details: the engine's view of a service, no environment values ----------
  function yesNo(v) { return v === true ? "yes" : v === false ? "no" : v === null || v === undefined || v === "" ? "—" : String(v); }
  function kv(rows) {
    return el("dl", { class: "kv" }, [].concat.apply([], rows.filter(function (r) { return r; }).map(function (r) { return [el("dt", { text: r[0] }), el("dd", null, [].concat(r[1]))]; })));
  }
  function listText(v) { return Array.isArray(v) && v.length ? v.join(" ") : "—"; }
  function openDetails(ws, svc) {
    if (!openSheet("Details · " + ws + " / " + svc, [el("div", { class: "skel" })])) return;
    var path = "/api/inspect/" + encodeURIComponent(ws) + "/" + encodeURIComponent(svc), opened = sheetTurn;
    function draw(list) {
      var kids = [el("div", { class: "row mb" }, [
        btn("Console", function () { openConsole(ws, svc); }, "sm", "terminal"),
        btn("Logs", function () { openLogs(ws, svc); }, "sm", "logs"),
        btn("Edit compose file", function () { openEditor(ws, svc); }, "sm", "edit"),
        btn("Restart", function () { call("restart", ws, { target: svc }, "Restart " + ws + " / " + svc); }, "sm", "refresh")])];
      list.forEach(function (d) {
        var health = d.health ? badge(String(d.health), d.health === "healthy" ? "ok" : d.health === "unhealthy" ? "bad" : "warn") : null;
        kids.push(el("h3", { text: d.name }), kv([
          ["Image", code(String(d.image || "—"))],
          ["Image ID", code(String(d.image_id || "").replace(/^sha256:/, "").slice(0, 12) || "—")],
          ["State", [badge(String(d.state || "—"), d.state === "running" ? "ok" : "bad"), " ", health]],
          ["Started", String(d.started || "—").slice(0, 19).replace("T", " ")],
          ["Restarts", String(d.restarts === undefined || d.restarts === null ? "—" : d.restarts)],
          ["User", String(d.user || "image default")],
          ["Command", code(listText(d.command))],
        ]), el("h3", { text: "Hardening" }), kv([
          ["Read-only root", yesNo(d.read_only)],
          ["Capabilities dropped", listText(d.cap_drop)],
          ["Capabilities added", listText(d.cap_add)],
          ["Security options", listText(d.security_opt)],
          ["Memory limit", d.memory ? human(d.memory) : "none"],
          ["CPU limit", d.nano_cpus ? (d.nano_cpus / 1e9).toFixed(2) + " CPUs" : "none"],
          ["Process limit", d.pids_limit ? String(d.pids_limit) : "none"],
        ]), el("h3", { text: "Storage" }), d.mounts.length ? el("div", { class: "scroll" }, [el("table", null, [
          el("thead", null, [el("tr", null, ["Type", "Source", "In the container", ""].map(function (h) { return el("th", { text: h }); }))]),
          el("tbody", null, d.mounts.map(function (m) { return el("tr", null, [el("td", { text: String(m.type || "") }), el("td", { class: "mono", text: String(m.name || m.source || "") }), el("td", { class: "mono", text: String(m.destination || "") }), el("td", { text: m.rw ? "read-write" : "read-only" })]); }))])])
          : el("p", { class: "muted", text: "No mounts." }),
        el("h3", { text: "Networks" }), el("div", { class: "chips" }, d.networks.map(function (n) { return badge(n); })),
        el("h3", { text: "Environment" }), el("div", { class: "chips" }, d.env_names.map(function (n) { return badge(n); })),
        el("p", { class: "muted", text: "Names only: values never leave this machine's om." }),
        el("h3", { text: "Labels" }), kv(Object.keys(d.labels).sort().map(function (k) { return [k, code(d.labels[k])]; })),
        el("div", { class: "row" }, [btn("Service settings…", function () { openSettings(ws, svc); }, "sm", "sliders")]));
      });
      sheet.body.replaceChildren.apply(sheet.body, kids);
    }
    getJSON(path).then(function (list) {
      if (opened !== sheetTurn) return;
      draw(list);
      sheetLive = { path: path, text: JSON.stringify(list), draw: draw };
    }).catch(function (e) { fail(sheet.body, e); });
  }

  // ---------- Compose editor: checked by om before it is saved ----------
  function lineDiff(a, b) {
    var x = a.split("\n"), y = b.split("\n");
    if (x.length * y.length > 4e6) return null;
    var n = x.length, m = y.length, t = [];
    for (var i = 0; i <= n; i++) t.push(new Uint16Array(m + 1));
    for (i = n - 1; i >= 0; i--) for (var j = m - 1; j >= 0; j--) t[i][j] = x[i] === y[j] ? t[i + 1][j + 1] + 1 : Math.max(t[i + 1][j], t[i][j + 1]);
    var out = [];
    i = 0; j = 0;
    while (i < n || j < m) {
      if (i < n && j < m && x[i] === y[j]) { out.push([" ", x[i]]); i++; j++; }
      else if (i < n && (j >= m || t[i + 1][j] >= t[i][j + 1])) { out.push(["-", x[i]]); i++; }
      else { out.push(["+", y[j]]); j++; }
    }
    return out;
  }
  function diffView(a, b) {
    var d = lineDiff(a, b);
    if (!d) return el("p", { class: "muted", text: "Too large to compare here." });
    if (!d.some(function (l) { return l[0] !== " "; })) return el("p", { class: "muted", text: "No changes." });
    var keep = d.map(function (l, k) { return d.slice(Math.max(0, k - 3), k + 4).some(function (z) { return z[0] !== " "; }); });
    return el("div", { class: "diff" }, d.filter(function (l, k) { return keep[k]; }).map(function (l) {
      return el("div", { class: l[0] === "+" ? "add" : l[0] === "-" ? "del" : "ctx", text: l[0] + " " + l[1] });
    }));
  }
  // codeEditor is a YAML editor with no library: a see-through textarea over a coloured copy of its text, so typing,
  // selection, undo and the clipboard stay the browser's own.
  var YAML_TOKENS = /("(?:[^"\\]|\\.)*"?|'(?:[^']|'')*'?)|((?:^|\s)#.*$)|(\$\{[^}]*\}?)|(^\s*(?:- +)?[A-Za-z0-9_.\/<-]+(?=:(?:\s|$)))|([&*][A-Za-z0-9_-]+)|((?:true|false|null|yes|no|\d+(?:\.\d+)?[bkmgsh]?)(?=\s*(?:#|$)))/g;
  var YAML_CLASS = ["str", "com", "var", "key", "ref", "num"];
  function paintYAML(line) {
    var out = [], at = 0, m;
    YAML_TOKENS.lastIndex = 0;
    while ((m = YAML_TOKENS.exec(line))) {
      var kind = 0;
      while (m[kind + 1] === undefined) kind++;
      // a number or word is a value only when it stands alone after ":" or "-"
      if (kind === 5 && !/(?::|-)\s+$/.test(line.slice(0, m.index))) continue;
      if (m.index > at) out.push(line.slice(at, m.index));
      out.push(el("span", { class: "t-" + YAML_CLASS[kind], text: m[0] }));
      at = m.index + m[0].length;
    }
    if (at < line.length) out.push(line.slice(at));
    return out;
  }
  function codeEditor(label, save, changed) {
    var area = el("textarea", { spellcheck: "false", autocapitalize: "off", autocomplete: "off", wrap: "off", "aria-label": label });
    var paint = el("pre", { "aria-hidden": "true" }), numbers = el("pre", { class: "ed-numbers", "aria-hidden": "true" });
    var where = el("div", { class: "ed-status muted" });
    var node = el("div", null, [el("div", { class: "ed" }, [numbers, el("div", { class: "ed-box" }, [paint, area])]), where]);
    function cursor() {
      var before = area.value.slice(0, area.selectionStart).split("\n");
      where.textContent = "Line " + before.length + ", column " + (before[before.length - 1].length + 1) +
        " · Tab indents, Shift+Tab outdents, Ctrl+/ comments, Ctrl+S checks and saves";
    }
    function draw() {
      var lines = area.value.split("\n"), kids = [];
      lines.forEach(function (l) { kids.push.apply(kids, paintYAML(l)); kids.push("\n"); });
      paint.replaceChildren.apply(paint, kids);
      numbers.textContent = lines.map(function (_, i) { return i + 1; }).join("\n");
      cursor();
      changed();
    }
    // insert replaces the selection the way typing does, so Ctrl+Z still works
    function insert(text) {
      area.focus();
      if (!document.execCommand(text ? "insertText" : "delete", false, text)) area.setRangeText(text, area.selectionStart, area.selectionEnd, "end");
      draw();
    }
    // lines rewrites every line the selection touches
    function lines(change) {
      var v = area.value, s = area.selectionStart, e = area.selectionEnd;
      var from = v.lastIndexOf("\n", s - 1) + 1, to = v.indexOf("\n", e > s && v[e - 1] === "\n" ? e - 1 : e);
      if (to < 0) to = v.length;
      var old = v.slice(from, to).split("\n"), now = change(old), text = now.join("\n");
      if (text === old.join("\n")) return;
      area.setSelectionRange(from, to);
      insert(text);
      if (s === e) { var c = Math.max(from, s + now[0].length - old[0].length); area.setSelectionRange(c, c); }
      else area.setSelectionRange(from, from + text.length);
      cursor();
    }
    area.addEventListener("keydown", function (e) {
      var mod = e.ctrlKey || e.metaKey, s = area.selectionStart;
      if (e.key === "Tab" && !mod) {
        e.preventDefault();
        if (e.shiftKey) lines(function (ls) { return ls.map(function (l) { return l.replace(/^ {1,2}/, ""); }); });
        else if (s === area.selectionEnd) insert("  ");
        else lines(function (ls) { return ls.map(function (l) { return "  " + l; }); });
      } else if (e.key === "Enter" && !mod && !e.shiftKey && !e.isComposing) {
        e.preventDefault();
        var line = area.value.slice(area.value.lastIndexOf("\n", s - 1) + 1, s);
        insert("\n" + line.match(/^ */)[0] + (/:\s*$/.test(line) ? "  " : /^\s*- /.test(line) ? "- " : ""));
      } else if (e.key === "/" && mod) {
        e.preventDefault();
        lines(function (ls) {
          var on = ls.every(function (l) { return !l.trim() || /^\s*#/.test(l); });
          return ls.map(function (l) { return !l.trim() ? l : on ? l.replace(/^(\s*)# ?/, "$1") : l.replace(/^(\s*)/, "$1# "); });
        });
      } else if (e.key === "s" && mod) {
        e.preventDefault();
        save();
      }
    });
    area.addEventListener("input", draw);
    ["keyup", "click"].forEach(function (n) { area.addEventListener(n, cursor); });
    return { node: node, area: area, set: function (text) { area.value = text; draw(); } };
  }

  function openEditor(ws, svc) {
    if (!openSheet("Compose files · " + ws, [el("div", { class: "skel" })])) return;
    sheet.box.classList.add("wide");
    getJSON("/api/files/" + encodeURIComponent(ws)).then(function (files) {
      if (!files.length) { sheet.body.replaceChildren(el("p", { class: "empty", text: "This workspace has no compose file yet." })); return; }
      var sel = el("select", { class: "wide", "aria-label": "Compose file" }, files.map(function (f) { return el("option", { value: f, text: f }); }));
      var pick = files.filter(function (f) { return svc && f.split("/").slice(-2, -1)[0] === svc; })[0];
      if (pick) sel.value = pick;
      var saveBtn = el("button", { type: "button", class: "btn", "data-act": "1", on: { click: function () { send(true); } } }, [icon("check"), "Check and save"]);
      // the save button is coloured only while there is something to save
      function dirty() { return area.value !== doc.original; }
      function mark() {
        saveBtn.classList.toggle("primary", dirty());
        saveBtn.title = dirty() ? "You have unsaved changes" : "Nothing changed since the last save";
      }
      var editor = codeEditor("Compose file text", function () { send(true); }, function () { mark(); }), area = editor.area;
      unsaved = function () { return dirty(); };
      var changes = el("div", { hidden: true });
      var result = el("div", { class: "result" });
      var doc = { original: "", hash: "", path: "" };
      function folderOf(p) { var parts = p.split("/"); return parts.length > 1 ? parts[parts.length - 2] : ""; }
      // load reads the file again; after a save (sent is what was saved) it keeps the result shown and anything typed since
      function load(sent) {
        var saved = typeof sent === "string";
        if (!saved) result.replaceChildren();
        changes.hidden = true;
        getJSON("/api/file/" + encodeURIComponent(ws) + "?path=" + encodeURIComponent(sel.value)).then(function (d) {
          doc.original = d.content.replace(/\r\n?/g, "\n"); doc.hash = d.hash; doc.path = d.path;
          if (!saved || area.value === sent) editor.set(d.content);
          else mark();
        }).catch(function (e) { fail(result, e); });
      }
      function send(save) {
        var sent = area.value;
        result.replaceChildren(el("p", { class: "muted", text: save ? "Checking, then saving…" : "Checking…" }));
        return api("/api/file", { method: "POST", headers: { "Content-Type": "application/json" },
          body: JSON.stringify({ workspace: ws, path: doc.path, content: sent, hash: doc.hash, save: save }) })
          .then(function (r) { return r.ok ? r.json() : r.text().then(function (t) { throw new Error(t || r.statusText); }); })
          .then(function (res) {
            var target = folderOf(doc.path);
            result.replaceChildren(
              el("div", { class: "row mb" }, [badge(res.saved ? "saved" : res.ok ? "passes om check" : "refused by om check", res.ok ? "ok" : "bad"),
                res.saved ? btn("Apply now: om start" + (target ? " " + target : ""), function () { call("start", ws, target ? { target: target } : {}, "Start " + ws + (target ? " / " + target : "")); }, "primary sm", "play") : null]),
              el("pre", { class: "cmd", text: String(res.output || "").trim() }));
            if (res.saved) load(sent);
          })
          .catch(function (e) { fail(result, e); });
      }
      sel.addEventListener("change", function () {
        if (!mayDiscard()) { sel.value = doc.path; return; }
        load();
      });
      sheet.body.replaceChildren(
        el("div", { class: "steps" }, [
          el("div", { class: "field" }, [el("label", { text: "File" }), sel, el("p", { class: "help", text: "The compose files om finds in this workspace. Nothing is saved until om check passes on the new text." })]),
          editor.node,
          el("div", { class: "op-actions" }, [
            el("button", { type: "button", class: "btn ghost", on: { click: function () { changes.replaceChildren(diffView(doc.original, area.value)); changes.hidden = !changes.hidden; } } }, [icon("layers"), "Show changes"]),
            el("button", { type: "button", class: "btn", on: { click: function () { send(false); } } }, [icon("shield"), "Check"]),
            saveBtn,
            el("button", { type: "button", class: "btn ghost", on: { click: function () { load(); } } }, ["Revert"]),
          ]),
          changes, result,
        ]));
      load();
    }).catch(function (e) { fail(sheet.body, e); });
  }

  // ---------- Previews: a branch as its own throw-away workspace (om preview) ----------
  function openPreviews(ws) {
    var branch = el("input", { class: "wide mono", placeholder: "feature/new-login", "aria-label": "Branch" });
    var list = el("div", null, [el("div", { class: "skel" })]);
    function load() {
      capture("preview list", ws).then(function (x) { list.replaceChildren(el("pre", { class: "cmd", text: x.body.trim() || "No preview yet." })); }).catch(function (e) { fail(list, e); });
    }
    openSheet("Previews · " + ws, [el("div", { class: "steps" }, [
      el("p", { class: "muted", text: "Run a branch of this workspace as its own throw-away workspace (a git worktree): try a change before it reaches main." }),
      el("div", { class: "field" }, [el("label", { text: "Branch" }), branch]),
      el("div", { class: "op-actions" }, [
        btn("Start a preview", function () { var b = branch.value.trim(); if (b) call("preview start", ws, { branch: b }, "Preview " + b).then(load); }, "primary sm", "play"),
        btn("Remove it…", function () { var b = branch.value.trim(); if (b) call("preview rm", ws, { branch: b }, "Remove preview " + b).then(load); }, "danger sm", "trash")]),
      el("h3", { text: "Previews now" }), list])]);
    load();
  }

  // ---------- Add a service: from an image, a compose file or a docker run line ----------
  // ---------- flows: the CLI's questions (om add …), drawn from /api/flows ----------
  // The page knows no question of its own: each step's kind says how to draw it, its checks and suggestions run in the
  // CLI, and the answers become the run request the CLI makes of them. The line under the form is the command they
  // make so far: the same command typed in a terminal skips the questions.
  var flowsP = null;
  function loadFlows() {
    if (!flowsP) flowsP = api("/api/flows").then(bodyOf).then(JSON.parse).catch(function (e) { flowsP = null; throw e; });
    return flowsP;
  }
  function flowPost(path, body) {
    return api(path, { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify(body) }).then(bodyOf).then(JSON.parse);
  }
  function openFlow(key, ws, preset) {
    return loadFlows().then(function (list) {
      var f = list.filter(function (x) { return x.key === key; })[0];
      if (!f) throw new Error("om has no questions named " + key);
      var ans = Object.assign({}, preset || {}), pasted = {}, msgs = {}, opened = {}, seq = 0;
      var form = el("div", { class: "steps flow" }), result = el("div", { class: "result" });
      var line = el("pre", { class: "cmd flow-line" }), rows = el("dl", { class: "kv flow-sum" });
      function subst(t) { return (t || "").replace(/\{([^}]*)\}/g, function (m, k) { return ans[k] || ""; }); }
      function value(s) {
        if (Object.prototype.hasOwnProperty.call(ans, s.id)) return ans[s.id];
        if (s.suggest && ans["suggest." + s.suggest]) return ans["suggest." + s.suggest];
        return subst(s.default);
      }
      function holds(cs) {
        return (cs || []).every(function (c) {
          var v = ans[c.id] || "";
          if (c.set !== undefined && (v !== "") !== c.set) return false;
          return !c.in || c.in.indexOf(v) >= 0;
        });
      }
      function chosen(s) { var v = value(s); return s.options.filter(function (o) { return o.value === v; })[0] || s.options[0]; }
      function label(s) {
        return el("label", { for: "f-" + s.id }, [s.ask, s.required ? el("span", { class: "req", text: " needed" }) : null,
          s.label ? el("code", { class: "muted", text: s.label }) : null]);
      }
      function help(s, extra) {
        var t = [s.help, s.example ? "for example " + s.example : "", extra].filter(Boolean).join(" · ");
        return el("p", { class: "help" + (msgs[s.id] ? " hot" : ""), text: msgs[s.id] || t });
      }
      function check(s, v) {
        if (!s.check || !v) { delete msgs[s.id]; return Promise.resolve(); }
        var parts = s.kind === "list" ? v.split("\n").filter(Boolean) : [v];
        return Promise.all(parts.map(function (x) {
          return flowPost("/api/flow/check", { flow: f.key, workspace: ws, check: s.check, value: x, answers: ans });
        })).then(function (r) {
          var m = r.map(function (x) { return x.message; }).filter(Boolean)[0];
          if (m) msgs[s.id] = m; else delete msgs[s.id];
        });
      }
      function changed(s, v, redraw) {
        ans[s.id] = v;
        check(s, v).then(function () { if (redraw) draw(); else { var h = form.querySelector('[data-help="' + s.id + '"]'); if (h) h.replaceWith(withKey(help(s), s.id)); } refresh(); });
      }
      function withKey(e, id) { e.setAttribute("data-help", id); return e; }
      function step(s, box) {
        if (!holds(s.when)) return;
        if (s.kind === "choice") {
          var cur = chosen(s);
          ans[s.id] = cur.value; // a default answers too: what follows depends on it
          var opts = el("div", { class: "choices", role: "radiogroup", "aria-label": s.ask }, s.options.map(function (o) {
            return el("button", { type: "button", role: "radio", class: "choice", "aria-checked": o.value === cur.value ? "true" : "false",
              on: { click: function () { ans[s.id] = o.value; draw(); refresh(); } } }, [el("strong", { text: o.label }), o.hint ? el("span", { class: "muted", text: o.hint }) : null]);
          }));
          box.append(el("div", { class: "field" }, [el("label", { text: s.ask }), opts]));
          (cur.then || []).forEach(function (t) { step(t, box); });
          return;
        }
        if (s.kind === "section") {
          var d = el("details", { class: "flow-section" });
          if (opened[s.id]) d.open = true;
          d.addEventListener("toggle", function () { opened[s.id] = d.open; });
          var inner = el("div", { class: "steps" });
          (s.steps || []).forEach(function (t) { step(t, inner); });
          d.append(el("summary", null, [el("strong", { text: s.ask }), s.help ? el("span", { class: "muted", text: " — " + s.help }) : null]), inner);
          box.append(d);
          return;
        }
        if (s.kind === "suggest") {
          var target = ans[s.from] || "";
          box.append(el("div", { class: "field" }, [btn(s.ask, function () {
            result.replaceChildren(el("p", { class: "muted", text: "Looking inside " + target + "…" }));
            flowPost("/api/flow/suggest", { flow: f.key, source: s.source, value: target }).then(function (found) {
              Object.keys(found).forEach(function (k) { ans["suggest." + k] = found[k]; });
              result.replaceChildren(el("p", { class: "muted", text: Object.keys(found).length ? "Filled in what " + target + " declares." : target + " declares nothing om can use." }));
              draw(); refresh();
            }).catch(function (e) { fail(result, e); });
          }, "sm", "search"), el("p", { class: "help", text: s.help || "" })]));
          return;
        }
        var v = value(s), input;
        if (s.kind === "bool") {
          input = el("input", { type: "checkbox", id: "f-" + s.id, checked: v === "yes", on: { change: function () { changed(s, input.checked ? "yes" : "", false); } } });
          box.append(el("label", { class: "toggle" }, [input, el("span", { text: s.ask })]));
          return;
        }
        if (s.kind === "file") {
          input = el("textarea", { id: "f-" + s.id, class: "code", rows: 6, spellcheck: "false", placeholder: "Paste it here" });
          input.value = pasted[s.id] || "";
          input.addEventListener("input", function () { pasted[s.id] = input.value; if (!input.value) delete ans[s.id]; refresh(); });
          box.append(el("div", { class: "field" }, [label(s), input, help(s, "paste the file's text")]));
          return;
        }
        if (s.kind === "list") {
          input = el("textarea", { id: "f-" + s.id, rows: 3, spellcheck: "false", placeholder: (s.example || "") + "  (one per line)" });
        } else {
          input = el("input", { id: "f-" + s.id, class: "wide", placeholder: s.example || subst(s.default) || "" });
        }
        input.value = Object.prototype.hasOwnProperty.call(ans, s.id) || s.suggest ? v : "";
        input.addEventListener("input", function () { ans[s.id] = s.kind === "list" ? input.value.split("\n").map(function (x) { return x.trim(); }).filter(Boolean).join("\n") : input.value.trim(); refresh(); });
        input.addEventListener("change", function () { changed(s, ans[s.id] || "", s.kind === "text" && f.steps && dependsOn(s.id)); });
        box.append(el("div", { class: "field" }, [label(s), input, withKey(help(s), s.id)]));
      }
      // dependsOn: whether another step's conditions read this answer, so the form is drawn again when it changes.
      function dependsOn(id) {
        var hit = false;
        (function walk(list) {
          (list || []).forEach(function (s) {
            (s.when || []).forEach(function (c) { hit = hit || c.id === id; });
            if (s.from === id) hit = true;
            walk(s.steps); (s.options || []).forEach(function (o) { walk(o.then); });
          });
        })(f.steps);
        return hit;
      }
      function draw() {
        var keep = document.activeElement && document.activeElement.id;
        form.replaceChildren();
        f.steps.forEach(function (s) { step(s, form); });
        if (keep && document.getElementById(keep)) document.getElementById(keep).focus();
      }
      // refresh shows the answers in words and the command they make (debounced; the CLI computes both).
      var timer = null;
      function refresh() {
        clearTimeout(timer);
        timer = setTimeout(function () {
          var n = ++seq, a = Object.assign({}, ans);
          Object.keys(pasted).forEach(function (k) { if (pasted[k]) a[k] = "<pasted>"; });
          flowPost("/api/flow/args", { flow: f.key, answers: a }).then(function (d) {
            if (n !== seq) return;
            line.textContent = d.command;
            rows.replaceChildren.apply(rows, (d.summary || []).reduce(function (out, r) {
              return out.concat([el("dt", { text: r.ask.replace(/\?$/, "") }), el("dd", null, [r.answer, r.label ? el("code", { class: "muted", text: "  " + r.label }) : null])]);
            }, []));
          }).catch(function () {});
        }, 150);
      }
      function stageAll() {
        return Promise.all(Object.keys(pasted).filter(function (k) { return pasted[k]; }).map(function (k) {
          return flowPost("/api/stage", { content: pasted[k] }).then(function (d) { ans[k] = d.path; });
        }));
      }
      function go() {
        var missing = [];
        (function walk(list) {
          (list || []).forEach(function (s) {
            if (!holds(s.when)) return;
            var v = s.kind === "file" ? pasted[s.id] : value(s);
            if (s.required && !v) missing.push(s.ask);
            if (s.kind === "choice") walk(chosen(s).then); else if (s.kind === "section") walk(s.steps);
          });
        })(f.steps);
        var bad = Object.keys(msgs);
        if (missing.length || bad.length) {
          result.replaceChildren(el("p", { class: "req hot", text: missing.length ? "Still needed: " + missing.join(", ") + "." : "Fix the answers marked above first." }));
          return;
        }
        stageAll().then(loadOps).then(function () { return flowPost("/api/flow/args", { flow: f.key, answers: ans }); }).then(function (d) {
          var o = opsByKey[d.op];
          if (o && o.params.some(function (p) { return p.name === "yes"; })) d.args.yes = true; // the panel has no terminal: Go is the yes
          return call(d.op, ws, d.args, f.title + (d.args.name ? " " + d.args.name : "") + (ws ? " · " + ws : ""));
        }).then(function (ok) { if (ok) closeSheet(); }).catch(function (e) { fail(result, e); });
      }
      openSheet(f.title + (ws ? " · " + ws : ""), [el("div", { class: "steps" }, [
        f.intro ? el("p", { class: "muted", text: f.intro.charAt(0).toUpperCase() + f.intro.slice(1) + "." }) : null, form,
        el("div", { class: "field" }, [el("label", { text: "The same, typed in a terminal" }), line, rows]),
        el("div", { class: "op-actions" }, [el("button", { type: "button", class: "btn primary", "data-act": "1", on: { click: go } }, [icon("play"), "Go ahead"])]),
        result])]);
      draw();
      refresh();
    }).catch(function (e) { toast(String(e.message || e)); });
  }

  // ---------- Catalog: apps om adds in one step, least-privileged and pinned ----------
  var catalogWs = "";
  function catalog() {
    var holder = el("div", null, [skeleton(3)]);
    var find = el("input", { type: "text", placeholder: "Filter apps", "aria-label": "Filter apps" });
    main.replaceChildren(pageHead("Catalog", "Apps om adds in one step: an exact version, data kept in volumes, a memory limit, no more privilege than the app needs, and outbound access only where its job needs it.", [find]),
      note(["\"Tested through om\": added with om add --app and started by om, its page answered through om's front door (hover the badge for what else was checked). \"Image starts\": only its image was started, outside om."]), holder);
    var wsP = known.workspaces.length ? Promise.resolve(known.workspaces) : getJSON("/api/workspaces").then(function (l) { known.workspaces = l; return l; });
    return Promise.all([capture("catalog", "", { json: true }), wsP]).then(function (r) {
      var apps = JSON.parse(r[0].body), wss = r[1].filter(function (w) { return w.exists; });
      if (!wss.length) { holder.replaceChildren(note(["Make a workspace first: ", el("strong", { text: "All commands → om init" }), "."])); return; }
      var grid = el("div", { class: "svc-grid" });
      apps.forEach(function (x) {
        var sel = el("select", { "aria-label": "Workspace" }, wss.map(function (w) { return el("option", { value: w.id, text: w.id }); }));
        if (catalogWs) sel.value = catalogWs;
        var name = el("input", { value: x.name, "aria-label": "Service name", class: "grow" });
        var cardEl = el("article", { class: "svc", "data-k": (x.name + " " + x.title + " " + x.category + " " + x.description).toLowerCase() }, [
          el("div", { class: "svc-top" }, [el("span", { class: "app-icon", text: x.icon }), el("span", { class: "svc-name grow", text: x.title }),
            x.through_om ? el("span", { class: "badge ok", text: "tested through om", title: x.through_om }) : x.image_starts ? el("span", { class: "badge", text: "image starts", title: "Its image started with these settings and this hardening (plain Podman, not through om)" }) : el("span", { class: "badge warn", text: "not started here", title: "Only om check: its image was not started here" })]),
          el("div", { class: "muted", text: x.description }),
          el("div", { class: "chips" }, [badge(x.category), x.non_root ? badge("non-root", "ok") : null].concat((x.labels || []).filter(function (l) { return /^om\.(egress|tcp)=/.test(l); }).map(function (l) { return badge(l.replace(/^om\./, ""), /egress=internet/.test(l) ? "warn" : ""); }))),
          el("code", { class: "muted", text: x.image }),
          el("div", { class: "row" }, [sel, name, btn("Add", function () {
            var ws = sel.value, n = name.value.trim();
            catalogWs = ws;
            call("add", ws, { name: n, app: x.name }, "Add " + x.title + " to " + ws).then(function (ok) {
              if (ok) call("start", ws, { target: n }, "Start " + ws + " / " + n);
            });
          }, "primary sm", "plus")]),
          x.note ? el("p", { class: "help", text: x.note }) : null,
        ]);
        grid.append(cardEl);
      });
      find.addEventListener("input", function () {
        var q = find.value.toLowerCase();
        Array.prototype.forEach.call(grid.children, function (c) { c.hidden = q && c.getAttribute("data-k").indexOf(q) < 0; });
      });
      holder.replaceChildren(grid);
    }).catch(function (e) { fail(holder, e); });
  }

  // ---------- Resources: images, volumes, networks ----------
  function resources() {
    var holder = el("div", null, [skeleton(2)]);
    main.replaceChildren(pageHead("Resources", "Images, volumes and networks as the engine lists them. om pins each workspace's images in its lock; prune removes only images nothing uses or pins.", [
      btn("List unused images", function () { call("prune", "", {}, "Unused images"); }, "sm", "search"),
      btn("Remove unused images…", function () { call("prune", "", { yes: true }, "Remove unused images"); }, "danger sm", "trash")]), holder);
    return getJSON("/api/resources").then(function (res) {
      function table(cols, rows) {
        if (!rows.length) return el("p", { class: "empty", text: "None." });
        return el("div", { class: "scroll" }, [el("table", null, [el("thead", null, [el("tr", null, cols.map(function (c) { return el("th", { text: c }); }))]),
          el("tbody", null, rows.map(function (r) { return el("tr", null, r.map(function (c) { return el("td", null, [].concat(c)); })); }))])]);
      }
      function date(v) { return typeof v === "number" ? new Date(v * 1000).toISOString().slice(0, 10) : String(v || "").slice(0, 10); }
      var imgs = (res.images || []).map(function (r) {
        var names = r.Names || r.RepoTags || [];
        return [code(names[0] || "<none>"), el("span", { class: "mono muted", text: String(r.Id || "").slice(0, 12) }), el("span", { class: "num", text: human(r.Size) }), date(r.Created), String(r.Containers || 0)];
      });
      var vols = (res.volumes || []).map(function (r) {
        var proj = r.Labels && (r.Labels["com.docker.compose.project"] || r.Labels["io.podman.compose.project"]);
        return [code(r.Name), proj || "—", r.Driver || "", date(r.CreatedAt)];
      });
      var nets = (res.networks || []).map(function (r) {
        var subs = (r.subnets || r.Subnets || []).map(function (s) { return s.subnet || s.Subnet; }).filter(Boolean).join(", ");
        return [code(r.name || r.Name), r.driver || r.Driver || "", (r.internal || r.Internal) ? badge("internal", "ok") : badge("can reach out"), subs || "—"];
      });
      holder.replaceChildren(
        card("Images", imgs.length + " on this machine", null, el("div", { class: "card-body flush" }, [table(["Image", "ID", "Size", "Created", "Containers"], imgs)])),
        card("Volumes", vols.length + " on this machine (back them up from Backups)", null, el("div", { class: "card-body flush" }, [table(["Volume", "Project", "Driver", "Created"], vols)])),
        card("Networks", nets.length + " on this machine", null, el("div", { class: "card-body flush" }, [table(["Network", "Driver", "Outbound", "Subnets"], nets)])));
    }).catch(function (e) { fail(holder, e); });
  }

  // ---------- Security: the doctor's score, who can reach what, outbound calls, the VPN and the firewall ----------
  var lastDoctor = null;
  function security() {
    var scoreBox = el("div", null, [skeleton(1)]), mapBox = el("div", null, [el("div", { class: "skel" })]),
      outBox = el("div", null, [el("div", { class: "skel" })]), netBox = el("div", null, [el("div", { class: "skel" })]);
    main.replaceChildren(pageHead("Security", "om attacks its own perimeter the way an outsider would, and shows who can reach each service and what it reaches out to.", [
      btn("Run the probes again", function () { lastDoctor = null; loadScore(scoreBox); }, "sm", "shield")]),
      scoreBox, mapBox, outBox, netBox);
    loadScore(scoreBox);
    var a = capture("exposure", "", { json: true }).then(function (x) { mapBox.replaceChildren(exposureCard(JSON.parse(x.body))); }).catch(function (e) { fail(mapBox, e); });
    var b = capture("egress", "", { all: true, json: true }).then(function (x) { outBox.replaceChildren(egressCard(JSON.parse(x.body))); }).catch(function (e) { fail(outBox, e); });
    var c = Promise.all([capture("vpn list", "", { json: true }), capture("firewall status")]).then(function (r) { netBox.replaceChildren(netCard(JSON.parse(r[0].body), r[1].body)); }).catch(function (e) { fail(netBox, e); });
    return Promise.all([a, b, c]);
  }
  function loadScore(box) {
    if (lastDoctor) { remember(turn, "om doctor", lastDoctor); box.replaceChildren(scoreCard(lastDoctor)); return; }
    box.replaceChildren(card("Security score", "running the probes: this takes a little while", null, el("div", { class: "card-body" }, [el("div", { class: "skel" })])));
    capture("doctor", "", { json: true }).then(function (x) {
      lastDoctor = JSON.parse(x.body);
      if (current === "security") box.replaceChildren(scoreCard(lastDoctor));
    }).catch(function (e) { fail(box, e); });
  }
  function scoreCard(data) {
    var checks = data.checks || [], n = { PASS: 0, WARN: 0, FAIL: 0 };
    checks.forEach(function (c) { n[c.status] = (n[c.status] || 0) + 1; });
    var total = checks.length || 1, pct = Math.round(100 * (n.PASS + n.WARN * 0.5) / total);
    var grade = n.FAIL ? "bad" : n.WARN ? "warn" : "ok";
    var issues = checks.filter(function (c) { return c.status !== "PASS"; }).sort(function (a, b) { return a.status === "FAIL" ? -1 : b.status === "FAIL" ? 1 : 0; });
    var list = issues.length ? el("div", { class: "scroll" }, [el("table", null, [el("tbody", null, issues.map(function (c) {
      return el("tr", null, [el("td", null, [badge(c.status, c.status === "FAIL" ? "bad" : "warn")]),
        el("td", null, [el("strong", { text: c.check }), el("div", { class: "muted", text: c.detail || "" }), c.fix ? el("div", { class: "mb" }, ["Fix: ", code(c.fix)]) : null]),
        el("td", { class: "num" }, c.fix ? [el("button", { type: "button", class: "btn ghost sm", on: { click: function (e) { copy(c.fix, e.currentTarget); } } }, [icon("copy"), "Copy fix"])] : [])]);
    }))])]) : el("p", { class: "empty", text: "Every probe passed: nothing an outsider tried got in." });
    var all = el("details", null, [el("summary", { class: "muted", text: "All " + checks.length + " checks" }), doctorView(JSON.stringify(data))]);
    return card("Security score", n.PASS + " of " + checks.length + " checks passed", [badge(pct + "%", grade)],
      el("div", { class: "card-body" }, [el("div", { class: "tiles" }, [
        el("div", { class: "tile " + grade }, [el("div", { class: "k", text: "Score" }), el("div", { class: "v", text: pct + "%" })]),
        el("div", { class: "tile ok" }, [el("div", { class: "k", text: "Passed" }), el("div", { class: "v", text: String(n.PASS) })]),
        el("div", { class: "tile " + (n.WARN ? "warn" : "") }, [el("div", { class: "k", text: "Warnings" }), el("div", { class: "v", text: String(n.WARN) })]),
        el("div", { class: "tile " + (n.FAIL ? "bad" : "") }, [el("div", { class: "k", text: "Failed" }), el("div", { class: "v", text: String(n.FAIL) })])]),
        list, all]));
  }
  function exposureCard(x) {
    var cols = [["this machine", "This machine"], ["vpn", "VPN"], ["lan", "LAN"], ["internet", "Internet"]];
    function reach(svc) {
      var m = {};
      (svc.reachable_by || []).forEach(function (r) {
        var k = r.split(":")[0].toLowerCase(), v = r.slice(r.indexOf(":") + 1).trim();
        if (/domain|internet/.test(k)) k = "internet";
        m[k] = v;
      });
      return m;
    }
    var rows = (x.services || []).map(function (s) {
      var m = reach(s), name = s.workspace + " / " + s.service;
      var other = s.scope === "public" ? "private" : "public";
      return el("tr", null, [
        el("td", null, [el("strong", { text: s.service }), el("div", { class: "muted", text: s.workspace })]),
        el("td", null, [badge(s.scope, s.scope === "public" ? "accent" : "")]),
      ].concat(cols.map(function (c) {
        var v = m[c[0]], open = v && !/^no\b/i.test(v);
        return el("td", { title: v || "no" }, [dot(open ? (c[0] === "internet" ? "bad" : c[0] === "this machine" ? "ok" : "warn") : ""), " ", el("span", { class: "muted", text: open ? (v === "yes" ? "yes" : "yes") : "no" })]);
      })).concat([
        el("td", { text: s.egress || "none" }),
        el("td", null, (s.notes || []).length ? s.notes.map(function (n) { return badge(n.text, n.level); }) : [el("span", { class: "muted", text: "—" })]),
        el("td", { class: "num" }, [btn("Make " + other, function () { call("edit", s.workspace, { service: s.service, scope: other }, "Make " + name + " " + other); }, "ghost sm", "edit")]),
      ]));
    });
    var aud = x.audiences || {}, chips = [];
    if (aud.lan && aud.lan.address) chips.push(el("span", { class: "chip" }, ["LAN ", el("b", { text: aud.lan.address })]));
    if (aud.vpn) chips.push(el("span", { class: "chip" }, ["VPN ", el("b", { text: (aud.vpn.trusted || []).join(", ") || "none trusted" }), aud.vpn.allow_list_enforced ? " · allow list on" : ""]));
    if (aud.this_machine && (aud.this_machine.other_accounts || []).length) chips.push(el("span", { class: "chip" }, ["other accounts here ", el("b", { text: aud.this_machine.other_accounts.join(", ") })]));
    var body = [el("div", { class: "row card-body" }, chips), el("div", { class: "scroll" }, [el("table", null, [
      el("thead", null, [el("tr", null, ["Service", "Scope"].concat(cols.map(function (c) { return c[1]; }), ["Outbound", "Notes", ""]).map(function (h) { return el("th", { text: h }); }))]),
      el("tbody", null, rows)])])];
    if ((x.no_network || []).length) body.push(el("p", { class: "card-body muted", text: "No network at all: " + x.no_network.join(", ") }));
    return card("Who can reach what", "each service's own address, by audience", null, el("div", { class: "card-body flush" }, body));
  }
  function egressCard(list) {
    if (!list.length) return card("Outbound calls", "last 24 hours", null, el("p", { class: "empty", text: "Nothing refused, nothing learning: every service with om.egress stayed within its list." }));
    return card("Outbound calls", "what services reached, or were refused, in the last 24 hours", null, el("div", { class: "card-body" }, list.map(function (e) {
      var hosts = e.hosts || [], shown = el("div", { class: "chips" }), more = null;
      function draw(nAll) { shown.replaceChildren.apply(shown, hosts.slice(0, nAll ? hosts.length : 24).map(function (h) { return badge(h.host + (h.count ? " · " + h.count : "")); })); }
      draw(false);
      if (hosts.length > 24) more = el("button", { type: "button", class: "btn ghost sm", text: "Show all " + hosts.length, on: { click: function () { draw(true); more.remove(); } } });
      return el("section", { class: "egress" }, [
        el("div", { class: "row" }, [el("strong", { text: e.workspace + " / " + e.service }), badge(e.mode, e.mode === "audit" || e.mode === "learn" ? "warn" : "ok"),
          e.status ? el("span", { class: "muted", text: e.status }) : null, el("span", { class: "grow" }),
          btn("Allow exactly these", function () { call("egress", e.workspace, { target: [e.service], apply: true }, "Allow " + e.service + "'s hosts"); }, "sm", "check")]),
        hosts.length ? el("div", null, [el("p", { class: "muted", text: hosts.length + " host(s) reached" + (e.mode === "audit" ? " (audit mode allows any public host: \"Allow exactly these\" turns it into this list)" : "") }), shown, more]) : null,
        (e.refused || []).length ? el("div", null, [el("p", { class: "muted", text: "Refused:" }), el("div", { class: "chips" }, e.refused.map(function (h) { return badge(h, "bad"); }))]) : null,
      ]);
    })));
  }
  function netCard(v, fw) {
    var devs = (v.devices || []).map(function (d) {
      return el("tr", null, [el("td", null, [el("strong", { text: d.name || "—" })]), el("td", { class: "mono", text: d.address }),
        el("td", null, [badge(d.allowed ? "allowed" : "not allowed", d.allowed ? "ok" : "")]),
        el("td", { class: "num", text: String(d.connected || 0) + " / " + String(d.refused || 0) }),
        el("td", { class: "num" }, [d.allowed ? btn("Disallow", function () { call("vpn disallow", "", { name: d.address }, "Disallow " + (d.name || d.address)); }, "ghost sm")
          : btn("Allow", function () { call("vpn allow", "", { name: d.address }, "Allow " + (d.name || d.address)); }, "ghost sm")])]);
    });
    var ifs = (v.interfaces || []).map(function (i) { return badge((i.name || i.interface || "") + " " + (i.address || "") + (i.trusted ? " · trusted" : ""), i.trusted ? "ok" : ""); });
    return card("VPN and firewall", v.allow_enforced ? "only allowed devices reach the private tier" : "every device of a trusted VPN reaches the private tier", [
      btn("Who was refused", function () { call("firewall log", "", {}, "Firewall log"); }, "sm", "logs"),
      btn("Apply the firewall", function () { call("firewall apply", "", {}, "Apply the firewall"); }, "sm", "shield")],
      el("div", { class: "card-body" }, [
        el("div", { class: "chips mb" }, ifs.length ? ifs : [el("span", { class: "muted", text: "No VPN tunnel on this machine." })]),
        devs.length ? el("div", { class: "scroll mb" }, [el("table", null, [el("thead", null, [el("tr", null, ["Device", "Address", "Private tier", "Connected / refused", ""].map(function (h) { return el("th", { text: h }); }))]), el("tbody", null, devs)])]) : null,
        el("pre", { class: "cmd", text: String(fw || "").trim() })]));
  }

  // ---------- History: each workspace's deploys, drift and integrity, and rolling back ----------
  function historyPage() {
    var holder = el("div", null, [skeleton(2)]);
    main.replaceChildren(pageHead("History", "Every deploy of every workspace, from its signed, hash-chained generation log. Roll back to any earlier one."), holder);
    return getJSON("/api/workspaces").then(function (list) {
      known.workspaces = list;
      holder.replaceChildren();
      return Promise.all(list.filter(function (w) { return w.exists; }).map(function (w) {
        var body = el("div", { class: "card-body flush" }, [el("div", { class: "skel" })]);
        holder.append(card(w.id, w.path, [
          btn("Drift", function () { call("drift", w.id, {}, "Drift of " + w.id); }, "ghost sm", "layers"),
          btn("Verify (fsck)", function () { call("fsck", w.id, {}, "fsck " + w.id); }, "ghost sm", "shield"),
          btn("Sync from git", function () { call("sync", w.id, {}, "Sync " + w.id); }, "sm", "refresh")], body));
        return capture("log", w.id, { json: true }).then(function (x) {
          var d = JSON.parse(x.body), gens = (d.generations || []).slice().sort(function (a, b) { return b.n - a.n; });
          if (!gens.length) { body.replaceChildren(el("p", { class: "empty", text: "No deploy recorded yet." })); return; }
          var limit = 15;
          function rows() {
            return gens.slice(0, limit).map(function (g, i) {
              return el("tr", null, [
                el("td", { class: "num" }, [el("strong", { text: "#" + g.n })]),
                el("td", { class: "num", text: String(g.time || "").slice(0, 19).replace("T", " ") }),
                el("td", { text: String(g.kind || "") }),
                el("td", null, [code(String(g.commit || "").slice(0, 8)), g.dirty ? badge("dirty", "warn") : null]),
                el("td", { text: g.signer ? String(g.signer) : "—" }),
                el("td", null, [badge(String(g.result || "—"), g.result === "running" || g.result === "ok" ? "ok" : /fail|rolled/.test(String(g.result)) ? "bad" : "")]),
                el("td", { class: "num" }, [i === 0 ? badge("current", "accent") : btn("Roll back to this", function () { call("rollback", w.id, { generation: g.n }, "Roll " + w.id + " back to #" + g.n); }, "ghost sm", "refresh")]),
              ]);
            });
          }
          var tb = el("tbody", null, rows());
          var kids = [];
          if ((d.problems || []).length) kids.push(el("div", { class: "card-body" }, d.problems.map(function (p) { return el("p", { class: "req hot", text: String(p) }); })));
          kids.push(el("div", { class: "scroll" }, [el("table", null, [el("thead", null, [el("tr", null, ["", "When", "What", "Commit", "Signed by", "Result", ""].map(function (h) { return el("th", { text: h }); }))]), tb])]));
          if (gens.length > limit) {
            var more = el("div", { class: "card-body" }, [el("button", { type: "button", class: "btn ghost sm", text: "Show all " + gens.length, on: { click: function () { limit = gens.length; tb.replaceChildren.apply(tb, rows()); more.remove(); } } })]);
            kids.push(more);
          }
          body.replaceChildren.apply(body, kids);
        }).catch(function (e) { fail(body, e); });
      }));
    }).catch(function (e) { fail(holder, e); });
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
    if (coreDoctor) docBody.replaceChildren(doctorView(coreDoctor));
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
  var coreDoctor = null;
  function runDoctor(where) {
    where.replaceChildren(el("div", { class: "skel" }));
    return capture("doctor", "", { json: true }).then(function (x) { coreDoctor = x.body; where.replaceChildren(doctorView(x.body)); }).catch(function (e) { fail(where, e); });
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
    var when = el("select", { "aria-label": "Schedule" }, ["daily", "weekly", "monthly", "yearly", "off", "status"].map(function (x) { return el("option", { value: x, text: x === "status" ? "show the schedule" : x === "off" ? "no schedule" : x }); }));
    var at = el("input", { type: "time", "aria-label": "Time of day" });
    var day = el("input", { type: "text", size: "6", "aria-label": "Day" });
    var month = el("input", { type: "text", size: "6", "aria-label": "Month", placeholder: "month (1-12)" });
    var every = el("input", { type: "number", min: "1", style: "width:6.5em", "aria-label": "Every N years", placeholder: "every N yrs" });
    // which fields a schedule takes: a time for all four, a weekday or a day of the month, a month and a year step for yearly
    function fields() {
      var k = when.value, timed = k === "daily" || k === "weekly" || k === "monthly" || k === "yearly";
      at.hidden = !timed;
      day.hidden = !(k === "weekly" || k === "monthly" || k === "yearly");
      day.placeholder = k === "weekly" ? "weekday (mon-sun)" : "day (1-31)";
      month.hidden = every.hidden = k !== "yearly";
    }
    when.addEventListener("change", fields);
    fields();
    function applySchedule() {
      var args = { arg: when.value };
      if (!at.hidden && at.value) args.at = at.value;
      if (!day.hidden && day.value.trim()) args.day = day.value.trim();
      if (!month.hidden && month.value.trim()) args.month = month.value.trim();
      if (!every.hidden && every.value) args.every = Number(every.value);
      call("backup schedule", "", args, "Backup schedule: " + when.value);
    }
    main.replaceChildren(pageHead("Backups", "Each workspace's volumes and data folders, copied while its services stop for a moment. Restoring backs up the current data first."),
      card("On a timer", "every workspace, kept per OM_BACKUP_KEEP", [when, at, day, month, every, btn("Apply", applySchedule, "sm")],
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
  var tabTitles = { overview: ["Overview", "grid"], core: ["Core", "cpu"], backups: ["Backups", "archive"], domains: ["Domains", "globe"], catalog: ["Catalog", "download"], security: ["Security", "shield"], history: ["History", "logs"], resources: ["Resources", "box"], settings: ["Settings", "sliders"], commands: ["All commands", "terminal"] };
  function paletteEntries() {
    var out = [];
    Object.keys(tabTitles).forEach(function (t) { out.push({ label: "Go to " + tabTitles[t][0], hint: "page", ico: tabTitles[t][1], run: function () { show(t); } }); });
    known.workspaces.filter(function (w) { return w.exists; }).forEach(function (w) {
      (known.services[w.id] || []).forEach(function (s) {
        var svc = s.service, name = w.id + " / " + svc;
        out.push({ label: "Logs: " + name, hint: "service", ico: "logs", run: function () { openLogs(w.id, svc); } });
        out.push({ label: "Console: " + name, hint: "service", ico: "terminal", run: function () { openConsole(w.id, svc); } });
        out.push({ label: "Details: " + name, hint: "service", ico: "search", run: function () { openDetails(w.id, svc); } });
        out.push({ label: "Compose file: " + name, hint: "service", ico: "edit", run: function () { openEditor(w.id, svc); } });
        out.push({ label: "Restart: " + name, hint: "service", ico: "refresh", run: function () { call("restart", w.id, { target: svc }, "Restart " + name); } });
        out.push({ label: "Stop: " + name, hint: "service", ico: "stop", run: function () { call("stop", w.id, { target: svc }, "Stop " + name); } });
        out.push({ label: "Start: " + name, hint: "service", ico: "play", run: function () { call("start", w.id, { target: svc }, "Start " + name); } });
        out.push({ label: "Edit: " + name, hint: "service", ico: "edit", run: function () { openSettings(w.id, svc); } });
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

  // ---------- live: CPU and memory every few seconds; everything else the page read, when it changed ----------
  var live = document.getElementById("live"), liveText = document.getElementById("live-text"), refreshTimer = null;
  // A page someone is using keeps the session; one left alone does not, however often it checks.
  var usedAt = Date.now(), touched = [], lastStats = null, checking = false;
  ["pointermove", "pointerdown", "keydown", "wheel"].forEach(function (name) {
    document.addEventListener(name, function () { usedAt = Date.now(); }, { passive: true });
  });
  function quiet() { return Date.now() - usedAt < 60000 ? {} : { "X-Om-Poll": "1" }; }
  ["input", "change"].forEach(function (name) { main.addEventListener(name, function (e) { touched.push(e.target); }); });
  // holding: a redraw now would take something away from the person
  function holding() {
    return editing() || String(window.getSelection()) !== "" || !!document.querySelector("details.menu[open], dialog[open]") ||
      touched.some(function (f) { return main.contains(f) && (f.type === "checkbox" || f.value !== ""); });
  }
  function statsTick() {
    if (document.visibilityState !== "visible") { setTimeout(statsTick, 3000); return; }
    api("/api/stats", { headers: quiet() }).then(bodyOf).then(function (t) {
      lastStats = t;
      known.stats = statsByName(JSON.parse(t));
      meters.forEach(function (draw) { draw(); });
      var tiles = document.getElementById("tiles");
      if (tiles && tiles.firstChild) renderTiles();
      else renderHealth();
    }).catch(function () {}).then(function () { setTimeout(statsTick, 3000); });
  }
  // the counts in the top bar, on the pages that do not read them themselves
  function topBar() {
    if (current === "overview") return Promise.resolve();
    var paths = ["/api/core"].concat(Object.keys(known.services).map(function (w) { return "/api/workspace/" + encodeURIComponent(w); }));
    return Promise.all(paths.map(function (path) {
      return api(path, { headers: quiet() }).then(bodyOf).then(function (t) {
        var d = JSON.parse(t);
        if (path === "/api/core") known.core = d;
        else known.services[decodeURIComponent(path.slice("/api/workspace/".length))] = (d.status && d.status.workspace && d.status.workspace.services) || [];
      }).catch(function () {});
    })).then(renderHealth);
  }
  function sheetCheck() {
    var s = sheetLive;
    if (!s) return Promise.resolve();
    return api(s.path, { headers: quiet() }).then(bodyOf).then(function (t) {
      var list = JSON.parse(t), now = JSON.stringify(list);
      if (s !== sheetLive || now === s.text || String(window.getSelection()) !== "") return;
      s.text = now;
      var y = sheet.body.scrollTop;
      s.draw(list);
      sheet.body.scrollTop = y;
    }).catch(function () {});
  }
  function pageCheck() {
    if (checking || running || document.visibilityState !== "visible") return Promise.resolve();
    checking = true;
    var at = turn, mine = reads, got = {}, differ = [];
    return Object.keys(mine).reduce(function (done, key) {
      return done.then(function () {
        return mine[key].get(quiet()).then(function (t) { got[key] = t; if (t !== mine[key].text) differ.push(key); }).catch(function () {});
      });
    }, Promise.all([topBar(), sheetCheck()])).then(function () {
      checking = false;
      if (at !== turn || running || !differ.length) return;
      // reports with a card of their own are redrawn there
      if (Object.keys(mine).some(function (k) { return mine[k].apply; })) {
        differ.forEach(function (k) { if (mine[k].apply) { mine[k].text = got[k]; mine[k].apply(got[k]); } });
        return;
      }
      if (holding()) return; // the next check finds the same difference
      fresh = got;
      if (lastStats) fresh["/api/stats"] = lastStats;
      show(current, true);
    });
  }
  function pageTick() {
    var from = Date.now();
    pageCheck().catch(function () { checking = false; }).then(function () { setTimeout(pageTick, Math.max(10000, 5 * (Date.now() - from))); });
  }
  function liveState(text, cls) { liveText.textContent = text; live.className = "live " + (cls || ""); }
  function editing() {
    var a = document.activeElement;
    return a && main.contains(a) && /^(INPUT|SELECT|TEXTAREA)$/.test(a.tagName);
  }
  function changed() {
    clearTimeout(refreshTimer);
    refreshTimer = setTimeout(pageCheck, 800);
  }
  function watch() {
    api("/api/events", { headers: quiet() }).then(function (r) {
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
    if (document.visibilityState === "visible") changed();
  });
  live.addEventListener("click", function () { show(current, true); });

  // ---------- tabs ----------
  var tabs = { overview: overview, core: core, backups: backups, domains: domains, catalog: catalog, security: security, history: historyPage, resources: resources, settings: settings, data: allData, commands: commands };
  function show(name, keepScroll) {
    var y = window.scrollY;
    current = name;
    Array.prototype.forEach.call(nav.querySelectorAll("button"), function (b) {
      if (b.getAttribute("data-tab") === name) b.setAttribute("aria-current", "true");
      else b.removeAttribute("aria-current");
    });
    var open = !!(keepScroll && more.querySelector("details[open]"));
    var folds = keepScroll ? Array.prototype.map.call(main.querySelectorAll("details:not(.menu)"), function (d) { return d.open; }) : [];
    if (!keepScroll) fresh = {};
    turn++;
    loaded = {};
    reads = {};
    touched = [];
    meters = [];
    more.replaceChildren();
    var p = tabs[name](), own = name !== "data" && name !== "commands";
    if (own) foldOut(false);
    if (p && p.then) p.then(function () {
      fresh = {};
      setBusy(running);
      if (own && open) foldOut(true);
      Array.prototype.forEach.call(main.querySelectorAll("details:not(.menu)"), function (d, i) { if (folds[i]) d.open = true; });
      if (keepScroll) window.scrollTo(0, y);
    });
  }
  nav.addEventListener("click", function (e) {
    var b = e.target.closest("button[data-tab]");
    if (b) { show(b.getAttribute("data-tab")); main.focus(); }
  });
  // ---------- Machines: another machine's panel, opened here through SSH ----------
  function loadMachines() {
    getJSON("/api/machines").then(function (list) {
      if (!list.length) return;
      var box = document.getElementById("machine-list");
      box.replaceChildren(el("button", { type: "button", class: "machine", disabled: true }, [dot("ok"), el("span", { class: "grow", text: "This machine" })]));
      list.forEach(function (m) {
        var b = el("button", { type: "button", class: "machine", title: m.host }, [dot(m.url ? "ok" : ""), el("span", { class: "grow", text: m.name }), icon("external")]);
        b.addEventListener("click", function () {
          var win = window.open("", "_blank"); // opened on the click, so no pop-up blocker stops it
          if (win) { win.opener = null; win.document.title = "Opening " + m.name + "…"; }
          b.disabled = true;
          b.querySelector(".dot").className = "dot warn";
          api("/api/machine", { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ name: m.name }) })
            .then(function (r) { return r.ok ? r.json() : r.text().then(function (t) { throw new Error(t || r.statusText); }); })
            .then(function (d) {
              b.querySelector(".dot").className = "dot ok";
              if (win) win.location = d.url; else window.open(d.url, "_blank", "noopener");
            })
            .catch(function (e) {
              if (win) win.close();
              b.querySelector(".dot").className = "dot bad";
              activity("Open " + m.name, null, "failed", "bad");
              act.out.textContent = String(e.message || e) + "\n\nThe panel opens other machines with key-based SSH (no password prompt): ssh-copy-id " + m.host + " once, and om must be installed there.\n";
            })
            .then(function () { b.disabled = false; });
        });
        box.append(b);
      });
      document.getElementById("machines").hidden = false;
    }).catch(function () {});
  }
  loadMachines();
  loadOps().catch(function () {});
  show("overview");
  watch();
  statsTick();
  setTimeout(pageTick, 10000);
})();
