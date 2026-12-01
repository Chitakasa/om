(function () {
  "use strict";
  var token = location.hash.slice(1);
  history.replaceState(null, "", location.pathname); // keep the token out of history and the address bar
  var nav = document.getElementById("nav"), title = document.getElementById("title"), out = document.getElementById("out");

  function api(path) {
    return fetch(path, { headers: { "X-Om-Token": token }, cache: "no-store" });
  }
  function text(tag, s, cls) {
    var e = document.createElement(tag);
    e.textContent = s;
    if (cls) e.className = cls;
    return e;
  }
  function show(view, btn) {
    Array.prototype.forEach.call(nav.children, function (b) { b.removeAttribute("aria-current"); });
    btn.setAttribute("aria-current", "true");
    title.textContent = view.title;
    out.replaceChildren(text("p", "Loading…", "muted"));
    api("/api/view/" + encodeURIComponent(view.name)).then(function (r) {
      if (r.status === 401) throw new Error("The session token is missing or expired: start `om ui` again.");
      return r.text();
    }).then(function (body) {
      out.replaceChildren(view.json ? table(body) : text("pre", body));
    }).catch(function (e) { out.replaceChildren(text("pre", String(e.message || e))); });
  }
  function table(body) {
    var data;
    try { data = JSON.parse(body); } catch (e) { return text("pre", body); }
    var rows = data.checks || data;
    if (!Array.isArray(rows)) return text("pre", body);
    var t = document.createElement("table"), head = t.insertRow();
    ["", "Check", "Result", "Fix"].forEach(function (h) { head.appendChild(text("th", h)); });
    rows.forEach(function (c) {
      var tr = t.insertRow(), st = String(c.status || "");
      tr.appendChild(text("td", st, st));
      tr.appendChild(text("td", String(c.check || "")));
      tr.appendChild(text("td", String(c.detail || "")));
      tr.appendChild(text("td", String(c.fix || "")));
    });
    return t;
  }
  api("/api/views").then(function (r) {
    if (r.status === 401) throw new Error("Open the address `om ui` printed, including the part after #.");
    return r.json();
  }).then(function (views) {
    views.forEach(function (v) {
      var b = text("button", v.title);
      b.type = "button";
      b.addEventListener("click", function () { show(v, b); });
      nav.appendChild(b);
    });
  }).catch(function (e) { out.replaceChildren(text("pre", String(e.message || e))); });
})();
