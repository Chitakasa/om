(function () {
  "use strict";

  // The session token comes in the address' fragment (never sent to any server); keep it out of history.
  var token = location.hash.slice(1);
  history.replaceState(null, "", location.pathname);

  var main = document.getElementById("main");
  var nav = document.getElementById("nav");
  var current = "overview";
  var running = false;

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
  function getText(path) { return api(path).then(function (r) { return r.text(); }); }
  function fail(where, e) {
    where.replaceChildren(el("pre", { class: "out", text: String((e && e.message) || e) }));
  }
  function safeURL(u) { return typeof u === "string" && /^https?:\/\//.test(u) ? u : null; }
  function setBusy(b) {
    running = b;
    document.querySelectorAll("[data-act]").forEach(function (x) { x.disabled = b; });
  }

  // ---------- streaming: actions and logs ----------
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

  var act = { box: document.getElementById("activity"), out: document.getElementById("activity-out"), state: document.getElementById("activity-state"), title: document.getElementById("activity-title") };
  document.getElementById("activity-close").addEventListener("click", function () { act.box.hidden = true; });

  // run posts one action, shows its output live and refreshes the page when it is done.
  function run(label, body) {
    if (running) return Promise.resolve();
    setBusy(true);
    act.title.textContent = label;
    act.out.textContent = "";
    act.state.className = "pill busy";
    act.state.textContent = "running";
    act.box.hidden = false;
    return api("/api/action", { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify(body) })
      .then(function (r) {
        if (!r.ok) return r.text().then(function (t) { throw new Error(t || r.statusText); });
        return readStream(r, function (t) { append(act.out, t); });
      })
      .then(function () {
        var m = act.out.textContent.match(/\[om exited with code (-?\d+)\]\s*$/);
        var ok = m && m[1] === "0";
        act.state.className = "pill " + (ok ? "ok" : "bad");
        act.state.textContent = ok ? "done" : "failed" + (m ? " (" + m[1] + ")" : "");
      })
      .catch(function (e) {
        append(act.out, String(e.message || e) + "\n");
        act.state.className = "pill bad";
        act.state.textContent = "refused";
      })
      .then(function () { setBusy(false); show(current); });
  }

  var logs = { box: document.getElementById("logs"), out: document.getElementById("logs-out"), title: document.getElementById("logs-title"), follow: document.getElementById("logs-follow"), ctl: null, target: null };
  function closeLogs() {
    if (logs.ctl) logs.ctl.abort();
    logs.ctl = null;
    logs.box.hidden = true;
  }
  function openLogs(ws, svc) {
    if (logs.ctl) logs.ctl.abort();
    logs.target = [ws, svc];
    logs.ctl = new AbortController();
    logs.title.textContent = "Logs · " + ws + " / " + svc;
    logs.out.textContent = "";
    logs.box.hidden = false;
    var ctl = logs.ctl;
    api("/api/logs/" + encodeURIComponent(ws) + "/" + encodeURIComponent(svc) + (logs.follow.checked ? "?follow=1" : ""), { signal: ctl.signal })
      .then(function (r) {
        if (!r.ok) return r.text().then(function (t) { throw new Error(t); });
        return readStream(r, function (t) { append(logs.out, t); });
      })
      .catch(function (e) { if (e.name !== "AbortError") append(logs.out, "\n" + String(e.message || e) + "\n"); });
  }
  document.getElementById("logs-close").addEventListener("click", closeLogs);
  logs.follow.addEventListener("change", function () { if (logs.target && !logs.box.hidden) openLogs(logs.target[0], logs.target[1]); });

  // confirm asks the user to type word; resolves to it, or to null when cancelled.
  var dlg = document.getElementById("confirm"), dlgIn = document.getElementById("confirm-input"), dlgOk = document.getElementById("confirm-ok");
  function confirmWord(title, text, word) {
    return new Promise(function (resolve) {
      document.getElementById("confirm-title").textContent = title;
      document.getElementById("confirm-text").textContent = text;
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
    main.replaceChildren.apply(main, heading("Overview", "Every workspace on this machine. Each button runs the same om command you would type in that folder."));
    var holder = el("div");
    main.append(holder);
    holder.append(el("p", { class: "muted", text: "Loading…" }));
    return Promise.all([getJSON("/api/workspaces"), getJSON("/api/stats").catch(function () { return []; })]).then(function (res) {
      var list = res[0] || [], stats = statsByName(res[1]);
      holder.replaceChildren();
      if (!list.length) {
        holder.append(note(["No workspace yet. In a terminal: ", code("cd <folder>; om init; om add web; om start")]));
        return;
      }
      list.forEach(function (w) { holder.append(workspaceCard(w, stats)); });
    }).catch(function (e) { fail(holder, e); });
  }

  function workspaceCard(w, stats) {
    var body = el("div", { class: "card-body" }, [el("p", { class: "empty", text: "Loading…" })]);
    var head = el("div", { class: "card-head" }, [
      el("div", { class: "grow" }, [el("h2", { text: w.id }), el("div", { class: "muted", text: w.path || "" })]),
    ]);
    if (w.exists) {
      head.append(el("div", { class: "row" }, [
        button("Start all", function () { run("Start " + w.id, { action: "start", workspace: w.id }); }, "small"),
        button("Restart all", function () { run("Restart " + w.id, { action: "restart", workspace: w.id }); }, "small"),
        button("Stop all", function () { run("Stop " + w.id, { action: "stop", workspace: w.id }); }, "small"),
      ]));
      getJSON("/api/workspace/" + encodeURIComponent(w.id)).then(function (d) {
        body.replaceChildren(servicesTable(w.id, d, stats));
      }).catch(function (e) { fail(body, e); });
    } else {
      body.replaceChildren(el("p", { class: "empty" }, ["This folder is gone. ", code("om list --prune"), " forgets it."]));
    }
    return el("section", { class: "card", "aria-label": "Workspace " + w.id }, [head, body]);
  }

  function servicesTable(ws, d, stats) {
    var services = (d.status && d.status.workspace && d.status.workspace.services) || [];
    if (!services.length) return el("p", { class: "empty" }, ["No services. ", code("om add <name>"), " in this folder adds one."]);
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
      tb.append(el("tr", null, [
        el("td", null, [el("strong", { text: s.service })]),
        el("td", null, [pill(stateText, up === names.length && names.length ? "running" : states[0] || "missing")]),
        el("td", { text: s.scope || "—" }),
        el("td", null, [href ? el("a", { href: href, target: "_blank", rel: "noopener noreferrer", text: href.replace(/^https?:\/\//, "").replace(/\/$/, "") }) : el("span", { class: "muted", text: "—" })]),
        el("td", { class: "num", text: names.length && up ? cpu.toFixed(1) + " %" : "—" }),
        el("td", { class: "num", text: human(mem) }),
        el("td", null, [el("div", { class: "svc-actions" }, [
          button("Start", function () { run("Start " + ws + " / " + s.service, { action: "start", workspace: ws, target: s.service }); }, "small"),
          button("Restart", function () { run("Restart " + ws + " / " + s.service, { action: "restart", workspace: ws, target: s.service }); }, "small"),
          button("Stop", function () { run("Stop " + ws + " / " + s.service, { action: "stop", workspace: ws, target: s.service }); }, "small"),
          button("Logs", function () { openLogs(ws, s.service); }, "small ghost"),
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
          el("td", null, [button("Restart", function () {
            confirmWord("Restart " + name, "Requests through it fail for a few seconds.", name).then(function (w) {
              if (w) run("Restart " + name, { action: "core.restart", target: name, confirm: w });
            });
          }, "small")]),
        ]));
      });
      t.append(tb);
      card.replaceChildren(el("div", { class: "card-head" }, [el("h2", { class: "grow", text: "Containers" }), el("span", { class: "muted", text: "om " + (d.version || "") + " · " + (d.runtime || "") })]), el("div", { class: "scroll" }, [t]));
    }).catch(function (e) { fail(card, e); });
  }

  function runDoctor(where) {
    where.replaceChildren(el("p", { class: "empty", text: "Running…" }));
    return getText("/api/view/doctor").then(function (body) { where.replaceChildren(doctorTable(body)); }).catch(function (e) { fail(where, e); });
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
    main.append(holder, note(["Back up every workspace on a timer: ", code("om backup schedule daily"), ". Copy the backup folder off this machine with borg, restic or rclone."]));
    holder.append(el("p", { class: "muted", text: "Loading…" }));
    return getJSON("/api/workspaces").then(function (list) {
      holder.replaceChildren();
      list.filter(function (w) { return w.exists; }).forEach(function (w) {
        var body = el("div", { class: "card-body" }, [el("p", { class: "empty", text: "Loading…" })]);
        holder.append(el("section", { class: "card", "aria-label": "Backups of " + w.id }, [
          el("div", { class: "card-head" }, [el("h2", { class: "grow", text: w.id }),
            button("Back up now", function () { run("Back up " + w.id, { action: "backup", workspace: w.id }); }, "small primary")]),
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
                button("Verify", function () { run("Verify " + b.name, { action: "backup.verify", workspace: w.id, value: b.name }); }, "small"),
                button("Restore", function () {
                  confirmWord("Restore " + w.id + " from " + b.name, "Replaces this workspace's data with the backup's. The current data is backed up first, so this can be undone.", w.id).then(function (word) {
                    if (word) run("Restore " + w.id + " from " + b.name, { action: "restore", workspace: w.id, value: b.name, confirm: word });
                  });
                }, "small danger"),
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
    return Promise.all([getText("/api/view/domains"), getJSON("/api/settings")]).then(function (res) {
      var on = String(res[1].OM_DOMAINS || "off").toLowerCase() === "on";
      var head = el("div", { class: "card-head" }, [
        el("div", { class: "grow" }, [el("h2", { text: "Status" })]),
        pill(on ? "on" : "off", on ? "running" : ""),
        on ? button("Refresh routes", function () {
          confirmWord("Refresh domain routes", "Rewrites every domain site with the current settings.", "on").then(function (w) {
            if (w) run("Refresh domains", { action: "domains.enable", confirm: w });
          });
        }, "small") : null,
        on ? button("Turn off", function () { run("Turn domains off", { action: "domains.disable" }); }, "small danger")
          : button("Turn on", function () {
            confirmWord("Turn public domains on", "Every service labelled om.domain becomes reachable from the internet.", "on").then(function (w) {
              if (w) run("Turn domains on", { action: "domains.enable", confirm: w });
            });
          }, "small primary"),
      ]);
      var ca = el("input", { id: "acme-ca", class: "wide", value: res[1].OM_ACME_CA || "default", placeholder: "default, staging or https://…" });
      var mail = el("input", { id: "acme-email", class: "wide", type: "email", value: res[1].OM_ACME_EMAIL || "", placeholder: "you@example.com" });
      var cert = el("div", { class: "card-body pad" }, [
        el("label", { for: "acme-ca", text: "Certificate authority" }), el("div", { class: "row" }, [ca, button("Save", function () { run("Set OM_ACME_CA", { action: "config.set", key: "OM_ACME_CA", value: ca.value.trim() }); }, "small")]),
        el("p", { class: "muted", text: "default is Let's Encrypt; staging is its test CA (use it for a first try)." }),
        el("label", { for: "acme-email", text: "Contact address for expiry notices" }), el("div", { class: "row" }, [mail, button("Save", function () { run("Set OM_ACME_EMAIL", { action: "config.set", key: "OM_ACME_EMAIL", value: mail.value.trim() }); }, "small")]),
        el("p", { class: "muted" }, ["After a change, ", el("strong", { text: "Refresh routes" }), " writes it into the domain sites."]),
      ]);
      holder.replaceChildren(
        el("section", { class: "card" }, [head, el("pre", { class: "out", text: res[0] })]),
        el("section", { class: "card" }, [el("div", { class: "card-head" }, [el("h2", { text: "Certificates" })]), cert]),
        note(["Give a service a name with ", code("om edit <service> --label om.domain=app.example.com"), ". No public address (CGNAT)? Add ", code("om.domain.tls=external"), " and put a tunnel in front."])
      );
    }).catch(function (e) { fail(holder, e); });
  }

  // ---------- Settings ----------
  var ownCommand = { OM_VPN: "om vpn trust|untrust <interface>", OM_VPN_ALLOW: "om vpn allow|disallow <device>" };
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
          tb.append(el("tr", null, [el("td", null, [code(k)]), el("td", { text: v || "—" }), el("td", null, [el("span", { class: "muted" }, ["Terminal: ", code(ownCommand[k])])])]));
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
              run("Set " + k, { action: "config.set", key: k, value: inp.value.trim() });
            }, "small"),
            button("Default", function () { run("Reset " + k, { action: "config.unset", key: k }); }, "small ghost"),
          ])]),
        ]));
      });
      t.append(tb);
      holder.replaceChildren(el("div", { class: "scroll" }, [t]));
    }).catch(function (e) { fail(holder, e); });
  }

  // ---------- Reports ----------
  function reports() {
    main.replaceChildren.apply(main, heading("Reports", "Read-only views of the same commands."));
    var bar = el("div", { class: "row mb" });
    var out = el("section", { class: "card" }, [el("p", { class: "empty", text: "Pick a report." })]);
    main.append(bar, out,
      note(["Applying the host firewall and start-at-boot need sudo, so they are not buttons here: run ", code("om firewall apply"), " or ", code("om boot enable"), " in a terminal."]));
    return getJSON("/api/views").then(function (views) {
      views.forEach(function (v) {
        bar.append(button(v.title, function () {
          out.replaceChildren(el("p", { class: "empty", text: "Loading…" }));
          getText("/api/view/" + encodeURIComponent(v.name)).then(function (body) {
            out.replaceChildren(el("div", { class: "card-head" }, [el("h2", { text: v.title })]), v.json ? doctorTable(body) : el("pre", { class: "out", text: body }));
          }).catch(function (e) { fail(out, e); });
        }, "small"));
      });
    }).catch(function (e) { fail(out, e); });
  }

  // ---------- tabs ----------
  var tabs = { overview: overview, core: core, backups: backups, domains: domains, settings: settings, reports: reports };
  function show(name) {
    current = name;
    Array.prototype.forEach.call(nav.querySelectorAll("button"), function (b) {
      if (b.getAttribute("data-tab") === name) b.setAttribute("aria-current", "true");
      else b.removeAttribute("aria-current");
    });
    var p = tabs[name]();
    if (p && p.then) p.then(function () { setBusy(running); });
  }
  nav.addEventListener("click", function (e) {
    var b = e.target.closest("button[data-tab]");
    if (b) { show(b.getAttribute("data-tab")); main.focus(); }
  });
  document.getElementById("refresh").addEventListener("click", function () { show(current); });
  show("overview");
})();
