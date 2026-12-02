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
  var known = { workspaces: [], services: {} }; // what the pages have loaded, for the palette and the forms
  var focusOp = null; // the command the All commands page opens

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
    (kids || []).forEach(function (c) { if (c) e.append(c); });
    return e;
  }
  function button(label, onclick, cls) {
    return el("button", { type: "button", class: cls || "", text: label, "data-act": "1", on: { click: onclick } });
  }
  function pill(text, cls) { return el("span", { class: "pill " + (cls || ""), text: text }); }
  function note(kids) { return el("p", { class: "note" }, kids); }
  function code(t) { return el("code", { text: t }); }
  function heading(title, lead) {
    return [el("h1", { text: title })].concat(lead ? [el("p", { class: "lead", text: lead })] : []);
  }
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
    where.replaceChildren(el("pre", { class: "out", text: String((e && e.message) || e) }));
  }
  function safeURL(u) { return typeof u === "string" && /^https?:\/\//.test(u) ? u : null; }
  function setBusy(b) {
    running = b;
    document.querySelectorAll("[data-act]").forEach(function (x) { x.disabled = b; });
  }
  function copy(text, btn) {
    var done = function () { if (btn) { var t = btn.textContent; btn.textContent = "Copied"; setTimeout(function () { btn.textContent = t; }, 1200); } };
    if (navigator.clipboard) navigator.clipboard.writeText(text).then(done, function () {});
  }
  function exitOf(text) {
    var m = text.match(/\n?\[om exited with code (-?\d+)\]\s*$/);
    return m ? { code: Number(m[1]), body: text.slice(0, m.index) } : { code: null, body: text };
  }
  function shellLine(d) { return d.dir ? "cd " + quote(d.dir) + " && " + d.command : d.command; }
  function quote(s) { return /^[A-Za-z0-9_@%+=:,./-]+$/.test(s) ? s : "'" + s.replace(/'/g, "'\\''") + "'"; }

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
    act.state.className = "pill " + (stateCls || "");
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
        activity(label, d, d.class === "sudo" ? "needs sudo" : "terminal", "busy");
        act.out.textContent = (d.class === "sudo" ? "This needs sudo, so the panel does not run it." : "Not run from the panel: " + (d.reason || "it needs a terminal") + ".") +
          "\nRun it in a terminal (Copy puts it on the clipboard):\n\n  " + shellLine(d) + "\n";
        return;
      }
      if (d.class === "danger") {
        return confirmWord(label, "This changes something that is hard to undo. It runs exactly this:", d.confirm, shellLine(d)).then(function (word) {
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
        act.state.className = "pill " + (ok ? "ok" : "bad");
        act.state.textContent = ok ? "done" : "failed" + (x.code !== null ? " (" + x.code + ")" : "");
        if (ok) maybeTable(x.body.trim());
      })
      .catch(function (e) {
        append(act.out, String(e.message || e) + "\n");
        act.state.className = "pill bad";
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
    logs.target = [ws, svc];
    logs.ctl = new AbortController();
    logs.title.textContent = "Logs · " + ws + " / " + svc;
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

  // ---------- numbers ----------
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

  // ---------- Overview ----------
  function overview() {
    main.replaceChildren.apply(main, heading("Overview", "Every workspace on this machine. Each button runs the same om command you would type in that folder, and shows it."));
    var holder = el("div");
    main.append(holder);
    holder.append(el("p", { class: "muted", text: "Loading…" }));
    return Promise.all([getJSON("/api/workspaces"), getJSON("/api/stats").catch(function () { return []; })]).then(function (res) {
      var list = res[0] || [], stats = statsByName(res[1]);
      known.workspaces = list;
      holder.replaceChildren();
      if (!list.length) {
        holder.append(note(["No workspace yet. Start one from ", el("strong", { text: "All commands → om init" }), ", or in a terminal: ", code("cd <folder>; om init; om add web; om start")]));
        return;
      }
      return Promise.all(list.map(function (w) { var c = workspaceCard(w, stats); holder.append(c.node); return c.done; }));
    }).catch(function (e) { fail(holder, e); });
  }

  function workspaceCard(w, stats) {
    var body = el("div", { class: "card-body" }, [el("p", { class: "empty", text: "Loading…" })]);
    var head = el("div", { class: "card-head" }, [
      el("div", { class: "grow" }, [el("h2", { text: w.id }), el("div", { class: "muted", text: w.path || "" })]),
    ]);
    var done = Promise.resolve();
    if (w.exists) {
      head.append(el("div", { class: "row" }, [
        button("Start all", function () { call("start", w.id, {}, "Start " + w.id); }, "small"),
        button("Restart all", function () { call("restart", w.id, {}, "Restart " + w.id); }, "small"),
        button("Stop all", function () { call("stop", w.id, {}, "Stop " + w.id); }, "small"),
        button("Add a service", function () { openOp("add", { workspace: w.id }); }, "small primary"),
      ]));
      done = getJSON("/api/workspace/" + encodeURIComponent(w.id)).then(function (d) {
        body.replaceChildren(servicesTable(w.id, d, stats));
      }).catch(function (e) { fail(body, e); });
    } else {
      body.replaceChildren(el("p", { class: "empty" }, ["This folder is gone. ", code("om list --prune"), " forgets it."]));
    }
    return { node: el("section", { class: "card", "aria-label": "Workspace " + w.id }, [head, body]), done: done };
  }

  function servicesTable(ws, d, stats) {
    var services = (d.status && d.status.workspace && d.status.workspace.services) || [];
    known.services[ws] = services.map(function (s) { return s.service; });
    if (!services.length) return el("p", { class: "empty" }, ["No services. ", el("strong", { text: "Add a service" }), " above adds one."]);
    var urls = {};
    ((d.routes && d.routes.routes) || []).forEach(function (r) { urls[r.service] = r.urls || {}; });
    var t = el("table");
    t.append(el("thead", null, [el("tr", null, ["Service", "State", "Access", "Address", "CPU", "Memory", ""].map(function (h) { return el("th", { scope: "col", text: h }); }))]));
    var tb = el("tbody");
    services.forEach(function (s) {
      var names = Object.keys(s.containers || {});
      var states = names.map(function (n) { return s.containers[n]; });
      var up = states.filter(function (x) { return x === "running"; }).length;
      var stateText = !names.length ? "not created" : up === names.length ? "running" : up ? up + "/" + names.length + " running" : states[0];
      var cpu = 0, mem = 0;
      names.forEach(function (n) { if (stats[n]) { cpu += stats[n].cpu; mem += stats[n].mem; } });
      var u = urls[s.service] || {};
      var href = safeURL(u.this_machine) || safeURL(u.lan) || null;
      var svc = s.service;
      tb.append(el("tr", null, [
        el("td", null, [el("strong", { text: svc })]),
        el("td", null, [pill(stateText, up === names.length && names.length ? "running" : states[0] || "missing")]),
        el("td", { text: s.scope || "—" }),
        el("td", null, [href ? el("a", { href: href, target: "_blank", rel: "noopener noreferrer", text: href.replace(/^https?:\/\//, "").replace(/\/$/, "") }) : el("span", { class: "muted", text: "—" })]),
        el("td", { class: "num", text: names.length && up ? cpu.toFixed(1) + " %" : "—" }),
        el("td", { class: "num", text: human(mem) }),
        el("td", null, [el("div", { class: "svc-actions" }, [
          button("Start", function () { call("start", ws, { target: svc }, "Start " + ws + " / " + svc); }, "small"),
          button("Restart", function () { call("restart", ws, { target: svc }, "Restart " + ws + " / " + svc); }, "small"),
          button("Stop", function () { call("stop", ws, { target: svc }, "Stop " + ws + " / " + svc); }, "small"),
          button("Logs", function () { openLogs(ws, svc); }, "small ghost"),
          button("Edit", function () { openOp("edit", { workspace: ws, args: { service: svc } }); }, "small ghost"),
        ])]),
      ]));
    });
    t.append(tb);
    return el("div", { class: "scroll" }, [t]);
  }

  // ---------- Core ----------
  function core() {
    main.replaceChildren.apply(main, heading("Core", "om's own containers: the front door, the router, the outbound proxy and the dashboard."));
    var card = el("section", { class: "card" }, [el("p", { class: "empty", text: "Loading…" })]);
    var doc = el("section", { class: "card" }, [
      el("div", { class: "card-head" }, [el("h2", { class: "grow", text: "Doctor" }),
        button("Run doctor", function () { runDoctor(docBody); }, "small primary")]),
    ]);
    var docBody = el("div", { class: "card-body" }, [el("p", { class: "empty", text: "Checks the install and attacks the perimeter the way an outsider would. Takes a little while." })]);
    doc.append(docBody);
    main.append(card, doc);
    return getJSON("/api/core").then(function (d) {
      var t = el("table");
      t.append(el("thead", null, [el("tr", null, ["Container", "State", ""].map(function (h) { return el("th", { scope: "col", text: h }); }))]));
      var tb = el("tbody");
      Object.keys(d.core || {}).sort().forEach(function (name) {
        var st = d.core[name];
        tb.append(el("tr", null, [
          el("td", null, [code(name)]),
          el("td", null, [pill(st, st)]),
          el("td", null, [button("Restart", function () { call("core restart", "", { services: [name] }, "Restart " + name); }, "small")]),
        ]));
      });
      t.append(tb);
      card.replaceChildren(el("div", { class: "card-head" }, [
        el("h2", { class: "grow", text: "Containers" }), el("span", { class: "muted", text: "om " + (d.version || "") + " · " + (d.runtime || "") }),
        button("Reload routes", function () { call("core reload", "", {}, "Reload the core's routes"); }, "small"),
        button("Update images", function () { call("core update", "", {}, "Update the core"); }, "small"),
      ]), el("div", { class: "scroll" }, [t]));
    }).catch(function (e) { fail(card, e); });
  }

  function runDoctor(where) {
    where.replaceChildren(el("p", { class: "empty", text: "Running…" }));
    return capture("doctor", "", { json: true }).then(function (x) { where.replaceChildren(doctorTable(x.body)); }).catch(function (e) { fail(where, e); });
  }
  function doctorTable(body) {
    var data;
    try { data = JSON.parse(body); } catch (e) { return el("pre", { class: "out", text: body }); }
    var t = el("table");
    t.append(el("thead", null, [el("tr", null, ["", "Check", "Result", "Fix"].map(function (h) { return el("th", { scope: "col", text: h }); }))]));
    var tb = el("tbody");
    (data.checks || []).forEach(function (c) {
      tb.append(el("tr", null, [el("td", null, [pill(c.status, c.status)]), el("td", { text: c.check }), el("td", { text: c.detail || "" }), el("td", null, c.fix ? [code(c.fix)] : [])]));
    });
    t.append(tb);
    return el("div", { class: "scroll" }, [t]);
  }

  // ---------- Backups ----------
  function backups() {
    main.replaceChildren.apply(main, heading("Backups", "Each workspace's volumes and data folders, copied while its services stop for a moment. Restoring backs up the current data first."));
    var holder = el("div");
    var sched = el("div", { class: "row" }, ["daily", "weekly", "off", "status"].map(function (when) {
      return button(when === "status" ? "Schedule status" : when === "off" ? "No schedule" : "Every workspace, " + when, function () {
        call("backup schedule", "", { arg: when }, "Backup schedule: " + when);
      }, "small");
    }));
    main.append(holder, el("section", { class: "card" }, [el("div", { class: "card-head" }, [el("h2", { class: "grow", text: "On a timer" }), sched])]),
      note(["Copy the backup folder off this machine with borg, restic or rclone."]));
    holder.append(el("p", { class: "muted", text: "Loading…" }));
    return getJSON("/api/workspaces").then(function (list) {
      known.workspaces = list;
      holder.replaceChildren();
      list.filter(function (w) { return w.exists; }).forEach(function (w) {
        var body = el("div", { class: "card-body" }, [el("p", { class: "empty", text: "Loading…" })]);
        holder.append(el("section", { class: "card", "aria-label": "Backups of " + w.id }, [
          el("div", { class: "card-head" }, [el("h2", { class: "grow", text: w.id }),
            button("Back up now", function () { call("backup now", w.id, {}, "Back up " + w.id); }, "small primary")]),
          body]));
        getJSON("/api/backups/" + encodeURIComponent(w.id)).then(function (rows) {
          if (!rows.length) { body.replaceChildren(el("p", { class: "empty", text: "No backup yet." })); return; }
          var t = el("table");
          t.append(el("thead", null, [el("tr", null, ["Backup", "Files", "Size", "", ""].map(function (h) { return el("th", { scope: "col", text: h }); }))]));
          var tb = el("tbody");
          rows.forEach(function (b) {
            tb.append(el("tr", null, [
              el("td", null, [code(b.name), b.live ? el("span", { class: "muted", text: " live" }) : null, b.ok ? null : el("span", { class: "pill bad", text: "unreadable" })]),
              el("td", { class: "num", text: String(b.files) }),
              el("td", { class: "num", text: human(b.size) }),
              el("td", { class: "muted", text: b.commit ? "commit " + String(b.commit).slice(0, 8) : "" }),
              el("td", null, b.ok ? [el("div", { class: "svc-actions" }, [
                button("Verify", function () { call("backup verify", w.id, { arg: b.name }, "Verify " + b.name); }, "small"),
                button("Restore", function () { call("restore", w.id, { backup: b.name }, "Restore " + w.id + " from " + b.name); }, "small danger"),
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
    main.replaceChildren.apply(main, heading("Public domains", "Serve a service on the internet under a name you own, over HTTPS. Off by default."));
    var holder = el("div");
    main.append(holder);
    return Promise.all([capture("public status"), getJSON("/api/settings")]).then(function (res) {
      var on = String(res[1].OM_DOMAINS || "off").toLowerCase() === "on";
      var head = el("div", { class: "card-head" }, [
        el("div", { class: "grow" }, [el("h2", { text: "Status" })]),
        pill(on ? "on" : "off", on ? "running" : ""),
        on ? button("Refresh routes", function () { call("public enable", "", {}, "Refresh domain routes"); }, "small") : null,
        on ? button("Turn off", function () { call("public disable", "", {}, "Turn domains off"); }, "small danger")
          : button("Turn on", function () { call("public enable", "", {}, "Turn public domains on"); }, "small primary"),
      ]);
      var ca = el("input", { id: "acme-ca", class: "wide", value: res[1].OM_ACME_CA || "default", placeholder: "default, staging or https://…" });
      var mail = el("input", { id: "acme-email", class: "wide", type: "email", value: res[1].OM_ACME_EMAIL || "", placeholder: "you@example.com" });
      var cert = el("div", { class: "card-body pad" }, [
        el("label", { for: "acme-ca", text: "Certificate authority" }), el("div", { class: "row" }, [ca, button("Save", function () { call("config set", "", { arg: "OM_ACME_CA=" + ca.value.trim() }, "Set OM_ACME_CA"); }, "small")]),
        el("p", { class: "muted", text: "default is Let's Encrypt; staging is its test CA (use it for a first try)." }),
        el("label", { for: "acme-email", text: "Contact address for expiry notices" }), el("div", { class: "row" }, [mail, button("Save", function () { call("config set", "", { arg: "OM_ACME_EMAIL=" + mail.value.trim() }, "Set OM_ACME_EMAIL"); }, "small")]),
        el("p", { class: "muted" }, ["After a change, ", el("strong", { text: "Refresh routes" }), " writes it into the domain sites."]),
      ]);
      holder.replaceChildren(
        el("section", { class: "card" }, [head, el("pre", { class: "out", text: res[0].body })]),
        el("section", { class: "card" }, [el("div", { class: "card-head" }, [el("h2", { text: "Certificates" })]), cert]),
        note(["Give a service a name: its ", el("strong", { text: "Edit" }), " button on the Overview, label ", code("om.domain=app.example.com"), ". No public address (CGNAT)? Add ", code("om.domain.tls=external"), " and put a tunnel in front."])
      );
    }).catch(function (e) { fail(holder, e); });
  }

  // ---------- Settings ----------
  var ownCommand = { OM_VPN: "vpn trust", OM_VPN_ALLOW: "vpn allow" };
  function settings() {
    main.replaceChildren.apply(main, heading("Settings", "This machine's om.env. Each value is checked by om before it is saved."));
    var holder = el("section", { class: "card" }, [el("p", { class: "empty", text: "Loading…" })]);
    main.append(holder);
    return getJSON("/api/settings").then(function (cfg) {
      var t = el("table");
      t.append(el("thead", null, [el("tr", null, ["Setting", "Value", ""].map(function (h) { return el("th", { scope: "col", text: h }); }))]));
      var tb = el("tbody");
      Object.keys(cfg).sort().forEach(function (k) {
        var v = String(cfg[k] === null || cfg[k] === undefined ? "" : cfg[k]);
        var id = "set-" + k;
        if (ownCommand[k]) {
          tb.append(el("tr", null, [el("td", null, [code(k)]), el("td", { text: v || "—" }), el("td", null, [
            button("Change", function () { openOp(ownCommand[k], {}); }, "small ghost")])]));
          return;
        }
        var hidden = v === "***";
        var inp = el("input", { id: id, class: "wide", value: hidden ? "" : v, placeholder: hidden ? "(hidden; type a new value to replace it)" : "", "aria-label": k });
        tb.append(el("tr", null, [
          el("td", null, [el("label", { for: id }, [code(k)])]),
          el("td", null, [inp]),
          el("td", null, [el("div", { class: "svc-actions" }, [
            button("Save", function () {
              if (hidden && inp.value === "") return;
              call("config set", "", { arg: k + "=" + inp.value.trim() }, "Set " + k);
            }, "small"),
            button("Default", function () { call("config unset", "", { arg: k }, "Reset " + k); }, "small ghost"),
          ])]),
        ]));
      });
      t.append(tb);
      holder.replaceChildren(el("div", { class: "scroll" }, [t]));
    }).catch(function (e) { fail(holder, e); });
  }

  // ---------- All commands: a form for each, built from om's own command table ----------
  var classText = { read: "report", change: "change", danger: "asks first", sudo: "sudo: copy", terminal: "terminal: copy", never: "not here" };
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
  function commands() {
    main.replaceChildren.apply(main, heading("All commands", "Everything om does from a terminal, from the same command table. Each form shows the exact command before it runs."));
    var search = el("input", { type: "search", class: "wide", placeholder: "Filter: backup, vpn, logs…", "aria-label": "Filter commands" });
    var holder = el("div");
    main.append(el("div", { class: "mb" }, [search]), holder);
    return Promise.all([loadOps(), known.workspaces.length ? known.workspaces : getJSON("/api/workspaces").then(function (l) { known.workspaces = l; return l; }).catch(function () { return []; })]).then(function () {
      var groups = {}, order = [];
      ops.forEach(function (o) {
        if (!groups[o.group]) { groups[o.group] = []; order.push(o.group); }
        groups[o.group].push(o);
      });
      var items = [];
      order.forEach(function (g) {
        var sec = el("section", { class: "card ops" }, [el("div", { class: "card-head" }, [el("h2", { text: g })])]);
        groups[g].forEach(function (o) {
          var d = opDetails(o);
          items.push({ op: o, node: d, sec: sec });
          sec.append(d);
        });
        holder.append(sec);
      });
      search.addEventListener("input", function () {
        var q = search.value.toLowerCase().split(/\s+/).filter(Boolean);
        items.forEach(function (it) {
          var hay = ("om " + it.op.key + " " + it.op.help + " " + it.op.group).toLowerCase();
          it.node.hidden = !q.every(function (w) { return hay.indexOf(w) >= 0; });
        });
        holder.querySelectorAll("section.ops").forEach(function (s) {
          s.hidden = !Array.prototype.some.call(s.querySelectorAll("details"), function (d) { return !d.hidden; });
        });
      });
      if (focusOp) {
        var it = items.filter(function (x) { return x.op.key === focusOp.key; })[0];
        var preset = focusOp.preset;
        focusOp = null;
        if (it) {
          it.node.open = true;
          it.node.dispatchEvent(new Event("toggle"));
          fillForm(it.node, preset);
          it.node.scrollIntoView({ block: "start" });
          var first = it.node.querySelector("input:not([type=checkbox]),select,textarea");
          if (first) first.focus();
        }
      }
    }).catch(function (e) { fail(holder, e); });
  }
  function opDetails(o) {
    var d = el("details", { class: "op", "data-op": o.key }, [
      el("summary", null, [code("om " + o.key), pill(classText[o.class] || o.class, "cls-" + o.class), el("span", { class: "muted", text: o.help })]),
    ]);
    d.addEventListener("toggle", function () {
      if (d.open && !d.querySelector("form")) d.append(opForm(o));
    });
    return d;
  }
  function field(id, label, help, input) {
    return el("div", { class: "field" }, [el("label", { for: id }, [].concat(label)), input, help ? el("p", { class: "muted help", text: help }) : null]);
  }
  function opForm(o) {
    var form = el("form", { class: "op-form", novalidate: true });
    var uid = "f-" + o.key.replace(/\W+/g, "-");
    if (o.workspace === "need" || o.workspace === "may") {
      var sel = el("select", { id: uid + "-ws", name: "_workspace" });
      if (o.workspace === "may") sel.append(el("option", { value: "", text: "(none: the whole machine)" }));
      known.workspaces.filter(function (w) { return w.exists; }).forEach(function (w) { sel.append(el("option", { value: w.id, text: w.id })); });
      form.append(field(uid + "-ws", "Workspace", o.workspace === "need" ? "Runs in this workspace's folder." : "Leave empty for the whole machine.", sel));
    }
    if (o.workspace === "folder") {
      form.append(field(uid + "-folder", "Folder", "A full path to an existing folder, such as /home/me/apps.", el("input", { id: uid + "-folder", name: "_folder", class: "wide", placeholder: "/home/me/apps" })));
    }
    o.params.forEach(function (p) {
      var id = uid + "-" + p.name, input;
      var label = [p.kind === "secret" ? p.help : p.flag || p.name];
      if (p.required) label.push(el("span", { class: "req", text: " required" }));
      if (p.raise === "danger") label.push(el("span", { class: "req", text: " asks first" }));
      if (p.kind === "bool") {
        input = el("input", { id: id, name: p.name, type: "checkbox" });
        return form.append(el("div", { class: "field check-field" }, [el("label", { class: "check" }, [input, " ", code(p.flag)].concat(p.raise === "danger" ? [el("span", { class: "req", text: " asks first" })] : [])),
          el("p", { class: "muted help", text: p.help })]));
      }
      if (p.choices && p.choices.length) {
        input = el("select", { id: id, name: p.name });
        if (!p.required) input.append(el("option", { value: "", text: p.default ? "(default: " + p.default + ")" : "(none)" }));
        p.choices.forEach(function (c) { input.append(el("option", { value: c, text: c })); });
      } else if (p.kind === "list") {
        input = el("textarea", { id: id, name: p.name, rows: 2, class: "wide", placeholder: "one per line" });
      } else if (p.kind === "secret") {
        input = el("input", { id: id, name: p.name, type: "password", class: "wide", autocomplete: "new-password" });
        if (o.stdin === "raw") input = el("textarea", { id: id, name: p.name, rows: 3, class: "wide secret", autocomplete: "off", spellcheck: "false" });
      } else {
        input = el("input", { id: id, name: p.name, class: "wide", type: p.kind === "int" ? "number" : "text", placeholder: p.default || "" });
      }
      form.append(field(id, label, p.kind === "secret" ? "Sent to the command on its input, never on its command line." : p.help, input));
    });
    var preview = el("pre", { class: "cmd", hidden: true });
    var runnable = o.class === "read" || o.class === "change" || o.class === "danger";
    var go = button(runnable ? (o.class === "danger" ? "Run…" : "Run") : "Show the command", function () {
      var v = collect(form, o);
      call(o.key, v.workspace, v.args, "om " + o.key, v.folder ? { folder: v.folder } : null);
    }, runnable ? (o.class === "danger" ? "danger" : "primary") : "");
    if (!runnable) go.removeAttribute("data-act");
    var showBtn = button("Show command", function () {
      var v = collect(form, o);
      dry(Object.assign({ op: o.key, workspace: v.workspace, args: v.args }, v.folder ? { folder: v.folder } : {})).then(function (d) {
        preview.textContent = shellLine(d);
      }).catch(function (e) { preview.textContent = String(e.message || e); }).then(function () { preview.hidden = false; });
    }, "ghost");
    showBtn.removeAttribute("data-act");
    form.append(el("div", { class: "row" }, [go, runnable ? showBtn : null, o.reason ? el("span", { class: "muted", text: "Not run here: " + o.reason + "." }) : null]), preview);
    form.addEventListener("submit", function (e) { e.preventDefault(); go.click(); });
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
  function fillForm(details, preset) {
    var form = details.querySelector("form");
    if (!form) return;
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
  var tabTitles = { overview: "Overview", core: "Core", backups: "Backups", domains: "Domains", settings: "Settings", commands: "All commands" };
  function paletteEntries() {
    var out = [];
    Object.keys(tabTitles).forEach(function (t) { out.push({ label: "Go to " + tabTitles[t], hint: "page", run: function () { show(t); } }); });
    known.workspaces.filter(function (w) { return w.exists; }).forEach(function (w) {
      (known.services[w.id] || []).forEach(function (svc) {
        var name = w.id + " / " + svc;
        out.push({ label: "Logs: " + name, hint: "service", run: function () { openLogs(w.id, svc); } });
        out.push({ label: "Restart: " + name, hint: "service", run: function () { call("restart", w.id, { target: svc }, "Restart " + name); } });
        out.push({ label: "Stop: " + name, hint: "service", run: function () { call("stop", w.id, { target: svc }, "Stop " + name); } });
        out.push({ label: "Start: " + name, hint: "service", run: function () { call("start", w.id, { target: svc }, "Start " + name); } });
        out.push({ label: "Edit: " + name, hint: "service", run: function () { openOp("edit", { workspace: w.id, args: { service: svc } }); } });
      });
    });
    ops.forEach(function (o) { out.push({ label: "om " + o.key, hint: o.help, run: function () { openOp(o.key, {}); } }); });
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
      var li = el("li", { role: "option", "aria-selected": i === palSel ? "true" : "false", id: "pal-" + i }, [el("span", { text: it.label }), el("span", { class: "muted", text: it.hint })]);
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
  var live = document.getElementById("live"), missed = false, refreshTimer = null;
  function liveState(text, cls) { live.textContent = text; live.className = "pill " + (cls || ""); }
  function editing() {
    var a = document.activeElement;
    return a && main.contains(a) && /^(INPUT|SELECT|TEXTAREA)$/.test(a.tagName);
  }
  function changed() {
    if (current !== "overview" && current !== "core") return;
    if (document.visibilityState !== "visible" || running || editing()) { missed = true; return; }
    clearTimeout(refreshTimer);
    refreshTimer = setTimeout(function () { show(current, true); }, 800);
  }
  function watch() {
    api("/api/events").then(function (r) {
      if (r.status === 404) { liveState("live updates off", ""); return; }
      if (!r.ok) throw new Error(r.statusText);
      liveState("● live", "ok");
      var buf = "";
      return readStream(r, function (t) {
        buf += t;
        var lines = buf.split("\n");
        buf = lines.pop();
        lines.forEach(function (l) { if (l === "change") changed(); });
      }).then(function () { throw new Error("ended"); });
    }).catch(function () {
      liveState("reconnecting…", "busy");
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
