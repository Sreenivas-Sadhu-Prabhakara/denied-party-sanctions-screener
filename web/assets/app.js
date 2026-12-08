/* Denied-Party & Sanctions Screener — the local interface.
 *
 * Every rule lives in the Go package behind /api: the parsing of the lists, the
 * name scoring, the thresholds, the outcome and the log. This file sends what
 * the owner typed and draws the answers; it works nothing out for itself.
 *
 * Everything is built with createElement and textContent rather than
 * innerHTML: a buyer's name or a list's remarks is whatever somebody typed,
 * and it goes into the page as text and never as markup. */
(function () {
  "use strict";

  /* ---------- small helpers ---------- */

  function el(tag, className, text) {
    var node = document.createElement(tag);
    if (className) node.className = className;
    if (text !== undefined && text !== null) node.textContent = String(text);
    return node;
  }

  function clear(node) { while (node.firstChild) node.removeChild(node.firstChild); }
  function byId(id) { return document.getElementById(id); }

  function flash(message, level) {
    var box = byId("flash");
    box.textContent = message || "";
    if (level) box.setAttribute("data-level", level); else box.removeAttribute("data-level");
    box.hidden = !message;
  }

  function query(params) {
    var parts = [];
    Object.keys(params).forEach(function (key) {
      var value = params[key];
      if (value === undefined || value === null || value === "") return;
      parts.push(encodeURIComponent(key) + "=" + encodeURIComponent(value));
    });
    return parts.length ? "?" + parts.join("&") : "";
  }

  function handle(response) {
    var type = response.headers.get("Content-Type") || "";
    if (type.indexOf("application/json") < 0) {
      if (!response.ok) throw new Error("the tool returned " + response.status);
      return response.text();
    }
    return response.json().then(function (payload) {
      if (!response.ok) throw new Error((payload && payload.error) || ("the tool returned " + response.status));
      return payload;
    });
  }

  function api(method, path, body, contentType) {
    var options = { method: method, headers: {} };
    if (body !== undefined) {
      if (contentType) {
        options.headers["Content-Type"] = contentType;
        options.body = body;
      } else if (body instanceof FormData) {
        options.body = body;
      } else {
        options.headers["Content-Type"] = "application/json";
        options.body = JSON.stringify(body);
      }
    }
    return fetch(path, options).then(handle);
  }

  function fail(err) { flash(err && err.message ? err.message : String(err), "bad"); }

  function busy(button, on, label) {
    if (on) { button.dataset.label = button.textContent; button.textContent = label || "Working…"; }
    else if (button.dataset.label) { button.textContent = button.dataset.label; }
    button.disabled = on;
  }

  function when(iso) { return iso ? String(iso).replace("T", " ").replace(/\.\d+/, "").replace("Z", "") : ""; }
  function day(iso) { return iso ? String(iso).slice(0, 10) : ""; }

  /* ---------- state ---------- */

  var state = null;
  var countryNames = {};

  function countryName(code) { return countryNames[code] || code; }

  function screener() { return byId("by").value.trim(); }

  try { byId("by").value = localStorage.getItem("omsme-screener") || ""; } catch (e) { /* private mode */ }
  byId("by").addEventListener("change", function () {
    try { localStorage.setItem("omsme-screener", screener()); } catch (e) { /* private mode */ }
  });

  function loadState() {
    return api("GET", "api/state").then(function (s) {
      state = s;
      countryNames = {};
      s.countries.forEach(function (c) { countryNames[c.code] = c.name; });
      byId("data-file").textContent = s.dataFile;
      byId("data-file-full").textContent = s.dataFile;
      byId("simple-header").textContent = s.simpleHeader;
      drawListLine();
      drawSources();
      drawSettings();
      return s;
    });
  }

  /* ---------- tabs ---------- */

  var tabs = Array.prototype.slice.call(document.querySelectorAll("[data-tab]"));

  function show(name) {
    tabs.forEach(function (button) {
      var on = button.getAttribute("data-tab") === name;
      button.setAttribute("aria-pressed", on ? "true" : "false");
      byId("panel-" + button.getAttribute("data-tab")).hidden = !on;
    });
    flash("");
    if (name === "log") loadLog();
  }

  tabs.forEach(function (button) {
    button.addEventListener("click", function () { show(button.getAttribute("data-tab")); });
  });

  /* ---------- list status line ---------- */

  function drawListLine() {
    var host = byId("listline");
    clear(host);
    var official = state.lists.filter(function (l) { return l.source !== "demo"; });
    if (official.length === 0) {
      var none = el("span", "chip red", "No official list loaded — import one under Sanctions lists");
      host.appendChild(none);
    }
    state.lists.forEach(function (l) {
      var tone = l.source === "demo" ? "" : (l.stale ? "amber" : "green");
      var chip = el("span", "chip " + tone, shortLabel(l.source) + " · " + l.entries + " · " + (l.ageDays === 0 ? "today" : l.ageDays + "d old"));
      chip.title = l.label + " — imported " + when(l.importedAt) + " UTC";
      host.appendChild(chip);
    });
  }

  function shortLabel(source) {
    var map = { "ofac-sdn": "OFAC SDN", "ofac-cons": "OFAC non-SDN", "un": "UN", "eu": "EU", "uk": "UK", "demo": "DEMO" };
    if (map[source]) return map[source];
    return source.replace(/^custom-/, "Own: ");
  }

  /* ---------- party rows ---------- */

  function countrySelect(id) {
    var select = el("select");
    select.id = id;
    select.appendChild(new Option("— not known —", ""));
    state.countries.forEach(function (c) { select.appendChild(new Option(c.name, c.code)); });
    return select;
  }

  var partySeq = 0;

  function addParty(role) {
    var host = byId("parties");
    if (host.children.length >= 8) { flash("Screen at most 8 parties at a time.", "bad"); return; }
    partySeq++;
    var row = el("div", "party");

    var rf = el("div", "field");
    var rl = el("label", "", "Role"); rl.htmlFor = "role-" + partySeq;
    var rs = el("select"); rs.id = "role-" + partySeq; rs.className = "p-role";
    state.roles.forEach(function (r) { rs.appendChild(new Option(r.charAt(0).toUpperCase() + r.slice(1), r)); });
    rs.value = role || "buyer";
    rf.appendChild(rl); rf.appendChild(rs);

    var nf = el("div", "field namef");
    var nl = el("label", "", "Name as on the paperwork"); nl.htmlFor = "name-" + partySeq;
    var ni = el("input"); ni.type = "text"; ni.id = "name-" + partySeq; ni.className = "p-name"; ni.maxLength = 300; ni.autocomplete = "off";
    nf.appendChild(nl); nf.appendChild(ni);

    var cf = el("div", "field");
    var cl = el("label", "", "Country"); cl.htmlFor = "country-" + partySeq;
    var cs = countrySelect("country-" + partySeq); cs.className = "p-country";
    cf.appendChild(cl); cf.appendChild(cs);

    var rm = el("button", "rm", "×"); rm.type = "button"; rm.setAttribute("aria-label", "Remove this party");
    rm.addEventListener("click", function () { row.remove(); syncRemove(); });

    row.appendChild(rf); row.appendChild(nf); row.appendChild(cf); row.appendChild(rm);
    host.appendChild(row);
    syncRemove();
    return ni;
  }

  function syncRemove() {
    var rows = byId("parties").children;
    for (var i = 0; i < rows.length; i++) rows[i].querySelector(".rm").disabled = rows.length === 1;
  }

  byId("add-party").addEventListener("click", function () {
    var n = byId("parties").children.length;
    var input = addParty(n === 1 ? "consignee" : "end user");
    if (input) input.focus();
  });

  function drawRedFlags() {
    var host = byId("redflags");
    clear(host);
    state.redFlags.forEach(function (f) {
      var label = el("label");
      var box = el("input"); box.type = "checkbox"; box.value = f.id; box.className = "rf";
      label.appendChild(box);
      label.appendChild(el("span", "", f.text));
      host.appendChild(label);
    });
  }

  function resetForm() {
    clear(byId("parties"));
    addParty("buyer");
    byId("goods").value = "";
    byId("reference").value = "";
    Array.prototype.forEach.call(document.querySelectorAll(".rf"), function (b) { b.checked = false; });
  }

  byId("screen-reset").addEventListener("click", function () { resetForm(); clear(byId("screen-result")); flash(""); });

  byId("screen-form").addEventListener("submit", function (event) {
    event.preventDefault();
    var parties = [];
    Array.prototype.forEach.call(byId("parties").children, function (row) {
      parties.push({
        role: row.querySelector(".p-role").value,
        name: row.querySelector(".p-name").value,
        country: row.querySelector(".p-country").value
      });
    });
    var flags = [];
    Array.prototype.forEach.call(document.querySelectorAll(".rf"), function (b) { if (b.checked) flags.push(b.value); });
    var body = { parties: parties, goods: byId("goods").value, redFlags: flags, reference: byId("reference").value, by: screener() };
    var button = byId("screen-btn");
    busy(button, true, "Screening…");
    api("POST", "api/screen", body).then(function (entry) {
      flash("Logged as " + entry.id + ".", "ok");
      drawResult(byId("screen-result"), entry, null);
      byId("screen-result").scrollIntoView({ behavior: "smooth", block: "start" });
    }).catch(fail).then(function () { busy(button, false); });
  });

  /* ---------- a screening result ---------- */

  var headlines = {
    "stop": "Strong match — do not proceed until this is cleared",
    "review": "Review before you proceed",
    "clear": "No match on the lists loaded",
    "not-screened": "Not screened — no official list is loaded"
  };
  var tones = { "stop": "no", "review": "review", "clear": "yes", "not-screened": "unknown" };

  function drawResult(host, entry, latest) {
    clear(host);
    var res = entry.screening;
    var box = el("div", "verdict " + tones[res.outcome]);
    box.appendChild(el("p", "k", "Screening " + entry.id + " · " + when(entry.at) + " UTC" + (entry.by ? " · " + entry.by : "") + (entry.reference ? " · ref " + entry.reference : "")));
    box.appendChild(el("p", "v", headlines[res.outcome] || res.outcome));
    box.appendChild(el("p", "sub", "Names scoring " + res.reviewAt + " or more are shown; " + res.strongAt + " or more is a strong match."));
    var reasons = el("ul", "reasons");
    res.reasons.forEach(function (r) { reasons.appendChild(el("li", "", r)); });
    box.appendChild(reasons);
    host.appendChild(box);

    res.parties.forEach(function (p) {
      var sec = el("div", "partyres");
      var h = el("h3");
      h.appendChild(el("span", "role", p.party.role));
      h.appendChild(el("span", "", p.party.name));
      if (p.party.country) h.appendChild(el("span", "chip" + (p.watchedDestination ? " amber" : ""), countryName(p.party.country) + (p.watchedDestination ? " — watched destination" : "")));
      sec.appendChild(h);
      if (p.matches.length === 0) {
        sec.appendChild(el("p", "okline", "No listed name scored " + res.reviewAt + " or more."));
      }
      p.matches.forEach(function (m) { sec.appendChild(drawMatch(m, p.party)); });
      host.appendChild(sec);
    });

    if (res.goodsHits.length) {
      var g = el("div", "partyres");
      g.appendChild(el("h3", "", "Goods: possible SCOMET / dual-use items"));
      var ul = el("ul", "reasons");
      res.goodsHits.forEach(function (hit) {
        var li = el("li");
        li.appendChild(el("span", "what", "“" + hit.term + "”"));
        li.appendChild(el("span", "where", hit.group + " — check the item's specification against the SCOMET list (Appendix 3 to Schedule 2, ITC(HS)) before export."));
        ul.appendChild(li);
      });
      g.appendChild(ul);
      host.appendChild(g);
    }
    if (res.redFlags.length) {
      var f = el("div", "partyres");
      f.appendChild(el("h3", "", "End-use red flags ticked"));
      var fl = el("ul", "reasons");
      res.redFlags.forEach(function (x) { fl.appendChild(el("li", "", x.text)); });
      f.appendChild(fl);
      host.appendChild(f);
    }

    var lists = el("details", "assumptions");
    lists.appendChild(el("summary", "", "Lists this screening ran against (" + res.lists.length + ")"));
    var lu = el("ul");
    res.lists.forEach(function (l) {
      lu.appendChild(el("li", "", l.label + " — " + l.entries + " entries, imported " + when(l.importedAt) + " UTC" +
        (l.publishedOn ? ", file dated " + l.publishedOn : "") + (l.stale ? " (out of date)" : "") +
        " · " + l.files.map(function (x) { return x.name + " sha256 " + x.sha256.slice(0, 12) + "…"; }).join(", ")));
    });
    if (res.lists.length === 0) lu.appendChild(el("li", "", "none"));
    lists.appendChild(lu);
    host.appendChild(lists);

    host.appendChild(drawDecide(entry, latest, function () {
      api("GET", "api/log/entry" + query({ id: entry.id })).then(function (row) {
        drawResult(host, row, row.latest || null);
      }).catch(fail);
    }));
  }

  function drawMatch(m, party) {
    var card = el("div", "match " + m.strength);
    var head = el("div", "head");
    head.appendChild(el("span", "score", m.score));
    head.appendChild(el("span", "name", m.name));
    head.appendChild(el("span", "chip " + (m.strength === "strong" ? "red" : "amber"), m.strength === "strong" ? "strong match" : "possible match"));
    card.appendChild(head);
    var dl = el("dl");
    function item(k, v) {
      if (!v) return;
      var d = el("div"); d.appendChild(el("dt", "", k)); d.appendChild(el("dd", "", v)); dl.appendChild(d);
    }
    item("List", shortLabel(m.source) + " · " + m.entryId);
    if (m.matchedName !== m.name) item("Matched on alias", m.matchedName);
    item("Type", m.type);
    var cs = (m.countries || []).map(countryName).concat(m.places || []);
    item("Listed countries", cs.join(", ") || "none given");
    if (party.country) {
      item("Country check", { same: "same as " + countryName(party.country), different: "differs from " + countryName(party.country), none: "list gives no country" }[m.countryCheck]);
    }
    item("Programme", (m.programs || []).join(", "));
    card.appendChild(dl);
    if (m.remarks) card.appendChild(el("p", "remarks", m.remarks));
    return card;
  }

  var dispositionText = {};

  function drawDecide(entry, latest, after) {
    var box = el("div", "decide");
    box.appendChild(el("h3", "", "Record a decision"));
    if (latest) {
      box.appendChild(el("p", "decided", "Latest: " + (dispositionText[latest.decision.disposition] || latest.decision.disposition) +
        " — " + latest.id + ", " + when(latest.at) + " UTC" + (latest.by ? " by " + latest.by : "") + (latest.decision.note ? ". “" + latest.decision.note + "”" : "")));
    } else {
      box.appendChild(el("p", "decided", "No decision recorded yet. A decision is a new log entry; the screening itself is never changed."));
    }
    var form = el("form");
    form.noValidate = true;
    var f1 = el("div", "field");
    var l1 = el("label", "", "Decision"); l1.htmlFor = "disp-" + entry.id;
    var sel = el("select"); sel.id = "disp-" + entry.id;
    state.dispositions.forEach(function (d) {
      var blocked = d.id === "no-match" && (entry.screening.outcome === "stop" || entry.screening.outcome === "not-screened");
      if (!blocked) sel.appendChild(new Option(d.text, d.id));
    });
    f1.appendChild(l1); f1.appendChild(sel);
    var f2 = el("div", "field");
    var l2 = el("label", "", "Note for the record"); l2.htmlFor = "note-" + entry.id;
    l2.appendChild(el("span", "hint", " required when clearing a possible match or refusing a party — what you compared (address, registration number, date of birth) and what you found"));
    var note = el("textarea"); note.id = "note-" + entry.id; note.rows = 2; note.maxLength = 2000;
    f2.appendChild(l2); f2.appendChild(note);
    var row = el("div", "btnrow tight");
    var btn = el("button", "btn primary", "Record decision"); btn.type = "submit";
    row.appendChild(btn);
    form.appendChild(f1); form.appendChild(f2); form.appendChild(row);
    form.addEventListener("submit", function (event) {
      event.preventDefault();
      busy(btn, true, "Recording…");
      api("POST", "api/decision", { screeningId: entry.id, disposition: sel.value, note: note.value, by: screener() }).then(function (d) {
        flash("Decision logged as " + d.id + ".", "ok");
        after();
      }).catch(fail).then(function () { busy(btn, false); });
    });
    box.appendChild(form);
    return box;
  }

  /* ---------- batch ---------- */

  byId("batch-btn").addEventListener("click", function () {
    var file = byId("batch-file").files[0];
    if (!file) { flash("Choose a CSV file first.", "bad"); return; }
    var button = byId("batch-btn");
    busy(button, true, "Screening…");
    file.text().then(function (text) {
      return api("POST", "api/batch" + query({ by: screener() }), text, "text/csv");
    }).then(function (out) {
      drawBatch(out.rows);
      flash(out.rows.length + " rows screened and logged.", "ok");
    }).catch(fail).then(function () { busy(button, false); });
  });

  function drawBatch(rows) {
    var host = byId("batch-result");
    clear(host);
    var counts = { stop: 0, review: 0, clear: 0, "not-screened": 0, error: 0 };
    rows.forEach(function (r) { counts[r.error ? "error" : r.outcome]++; });
    var strip = el("div", "counts");
    [["stop", "Strong match", "red"], ["review", "Review", "amber"], ["clear", "No match", "green"], ["not-screened", "Not screened", "grey"], ["error", "Not read", "grey"]].forEach(function (c) {
      var d = el("div", "c " + c[2]); d.appendChild(el("div", "n", counts[c[0]])); d.appendChild(el("div", "l", c[1])); strip.appendChild(d);
    });
    host.appendChild(strip);
    var wrap = el("div", "tablewrap");
    var table = el("table", "breakdown board");
    var thead = el("thead"); var tr = el("tr");
    ["Line", "Name", "Country", "Outcome", "Best match", "Log"].forEach(function (h) { tr.appendChild(el("th", "", h)); });
    thead.appendChild(tr); table.appendChild(thead);
    var tbody = el("tbody");
    rows.forEach(function (r) {
      var row = el("tr");
      row.appendChild(el("td", "mono", r.line));
      row.appendChild(el("td", "", r.party.name));
      row.appendChild(el("td", "", r.party.country ? countryName(r.party.country) : ""));
      var oc = el("td");
      oc.appendChild(r.error ? el("span", "chip", r.error) : outcomeChip(r.outcome));
      row.appendChild(oc);
      row.appendChild(el("td", "", r.top ? r.top.score + " · " + r.top.name + " (" + shortLabel(r.top.source) + ")" : ""));
      var lc = el("td");
      if (r.id) {
        var b = el("button", "", r.id); b.type = "button";
        b.addEventListener("click", function () { show("log"); openEntry(r.id); });
        lc.appendChild(b);
      }
      row.appendChild(lc);
      tbody.appendChild(row);
    });
    table.appendChild(tbody); wrap.appendChild(table); host.appendChild(wrap);
  }

  function outcomeChip(outcome) {
    var tone = { stop: "red", review: "amber", clear: "green" }[outcome] || "";
    var text = { stop: "strong match", review: "review", clear: "no match", "not-screened": "not screened" }[outcome] || outcome;
    return el("span", "chip " + tone, text);
  }

  /* ---------- log ---------- */

  var logTimer = null;
  byId("log-q").addEventListener("input", function () { clearTimeout(logTimer); logTimer = setTimeout(loadLog, 250); });
  byId("log-kind").addEventListener("change", loadLog);
  byId("log-pending").addEventListener("change", loadLog);

  function loadLog() {
    api("GET", "api/log" + query({ kind: byId("log-kind").value, q: byId("log-q").value.trim(), limit: 500 })).then(function (out) {
      var pending = byId("log-pending").value === "open";
      var rows = out.entries.filter(function (e) {
        return !pending || (e.kind === "screening" && !e.latest && e.screening.outcome !== "clear");
      });
      var tbody = byId("log-table").querySelector("tbody");
      clear(tbody);
      byId("log-empty").hidden = rows.length > 0;
      rows.forEach(function (e) { tbody.appendChild(logRow(e)); });
    }).catch(fail);
  }

  function logRow(e) {
    var tr = el("tr");
    tr.appendChild(el("td", "mono", e.id));
    tr.appendChild(el("td", "mono", when(e.at)));
    tr.appendChild(el("td", "", e.by || ""));
    tr.appendChild(el("td", "", e.reference || ""));
    var what = el("td");
    var outcome = el("td");
    var decision = el("td");
    if (e.kind === "screening") {
      what.textContent = e.screening.parties.map(function (p) { return p.party.name; }).join("; ");
      outcome.appendChild(outcomeChip(e.screening.outcome));
      if (e.latest) decision.textContent = dispositionText[e.latest.decision.disposition] || e.latest.decision.disposition;
      else if (e.screening.outcome !== "clear") decision.appendChild(el("span", "chip amber", "needs a decision"));
    } else if (e.kind === "decision") {
      what.textContent = "Decision on " + e.decision.screeningId;
      decision.textContent = dispositionText[e.decision.disposition] || e.decision.disposition;
      if (e.decision.note) decision.appendChild(el("span", "sub2", e.decision.note));
    } else if (e.kind === "list") {
      what.textContent = e.list.stamp.label + " " + e.list.action;
      outcome.textContent = e.list.stamp.entries + " entries";
    } else if (e.kind === "settings") {
      what.textContent = "Settings changed: review " + e.settings.reviewAt + ", strong " + e.settings.strongAt + ", out of date after " + e.settings.staleDays + " days";
    }
    tr.appendChild(what); tr.appendChild(outcome); tr.appendChild(decision);
    var act = el("td");
    if (e.kind === "screening" || e.kind === "decision") {
      var b = el("button", "", "Open"); b.type = "button";
      b.addEventListener("click", function () { openEntry(e.kind === "decision" ? e.decision.screeningId : e.id); });
      act.appendChild(b);
    }
    tr.appendChild(act);
    return tr;
  }

  function openEntry(id) {
    api("GET", "api/log/entry" + query({ id: id })).then(function (row) {
      var host = byId("log-detail");
      if (row.kind !== "screening") { clear(host); return; }
      drawResult(host, row, row.latest || null);
      host.scrollIntoView({ behavior: "smooth", block: "start" });
    }).catch(fail);
  }

  byId("verify-btn").addEventListener("click", function () {
    api("GET", "api/log/verify").then(function (v) {
      var host = byId("verify-result");
      clear(host);
      var box = el("div", "verify " + (v.ok ? "ok" : "bad"));
      if (v.ok) {
        box.appendChild(el("span", "", "All " + v.entries + " entries check. Head hash — note it somewhere else to pin the log as it stands today: "));
        box.appendChild(el("code", "", v.head || "(empty log)"));
      } else {
        box.textContent = "The log does not check from entry " + v.brokenAt + ": " + v.problem + ".";
      }
      host.appendChild(box);
    }).catch(fail);
  });

  /* ---------- lists ---------- */

  function listFor(source) {
    for (var i = 0; i < state.lists.length; i++) if (state.lists[i].source === source) return state.lists[i];
    return null;
  }

  function drawSources() {
    var host = byId("sources");
    clear(host);
    state.sources.forEach(function (src) { host.appendChild(sourceCard(src.source, src.label, src.publisher, src.format, src.where)); });
    state.lists.forEach(function (l) {
      if (l.source.indexOf("custom-") === 0 || l.source === "demo") host.appendChild(sourceCard(l.source, l.label, l.source === "demo" ? "Invented names" : "Your own list", "", ""));
    });
  }

  function sourceCard(source, label, publisher, format, where) {
    var l = listFor(source);
    var card = el("div", "source" + (l ? (l.stale ? " stale" : " loaded") : ""));
    card.appendChild(el("h3", "", label));
    card.appendChild(el("p", "pub", publisher));
    if (format) card.appendChild(el("p", "how", "File: " + format));
    if (where) card.appendChild(el("p", "how", "Where: " + where));
    if (l) {
      card.appendChild(el("p", "stat", l.entries + " listed parties · imported " + when(l.importedAt) + " UTC" +
        (l.publishedOn ? " · file dated " + l.publishedOn : "") + (l.stale ? " · OUT OF DATE — import the current file" : "")));
      card.appendChild(el("p", "hashes", l.files.map(function (f) { return f.name + " · " + f.bytes + " bytes · sha256 " + f.sha256; }).join("\n")));
    } else {
      card.appendChild(el("p", "stat", "Not loaded."));
    }
    var acts = el("div", "acts");
    var builtIn = source.indexOf("custom-") !== 0 && source !== "demo";
    if (builtIn) {
      var input = el("input"); input.type = "file"; input.multiple = source.indexOf("ofac") === 0;
      input.setAttribute("aria-label", "File for " + label);
      var go = el("button", "", l ? "Import new version" : "Import"); go.type = "button";
      go.addEventListener("click", function () {
        if (!input.files.length) { flash("Choose the file" + (input.multiple ? "s" : "") + " for " + label + " first.", "bad"); return; }
        var form = new FormData();
        form.append("source", source);
        form.append("by", screener());
        Array.prototype.forEach.call(input.files, function (f) { form.append("file", f, f.name); });
        importList(form, go);
      });
      acts.appendChild(input); acts.appendChild(go);
    }
    if (l) {
      var rm = el("button", "danger", "Remove"); rm.type = "button";
      rm.addEventListener("click", function () {
        if (!window.confirm("Remove " + label + "? Screenings after this will not check it. The removal is logged.")) return;
        api("DELETE", "api/lists" + query({ source: source, by: screener() })).then(function () {
          flash(label + " removed.", "ok");
          return loadState();
        }).catch(fail);
      });
      acts.appendChild(rm);
    }
    card.appendChild(acts);
    return card;
  }

  function importList(form, button) {
    busy(button, true, "Reading…");
    api("POST", "api/lists", form).then(function (out) {
      var stamp = out.entry.list.stamp;
      var host = byId("import-report");
      clear(host);
      flash(stamp.label + ": " + stamp.entries + " listed parties imported (" + out.entry.id + ").", "ok");
      if (out.warnings.length) {
        var ul = el("ul", "warn-list");
        out.warnings.forEach(function (w) { ul.appendChild(el("li", "", w)); });
        host.appendChild(ul);
      }
      return loadState();
    }).catch(fail).then(function () { busy(button, false); });
  }

  byId("custom-btn").addEventListener("click", function () {
    var file = byId("custom-file").files[0];
    var label = byId("custom-label").value.trim();
    if (!label) { flash("Give your list a name.", "bad"); return; }
    if (!file) { flash("Choose the CSV file for your list.", "bad"); return; }
    var form = new FormData();
    form.append("source", "custom");
    form.append("label", label);
    form.append("by", screener());
    form.append("file", file, file.name);
    importList(form, byId("custom-btn"));
  });

  byId("demo-btn").addEventListener("click", function () {
    api("POST", "api/demo" + query({ by: screener() })).then(function () {
      flash("Fictional demo list loaded. Try screening “Orlik Machine Works” or “Boris Kalymenko”.", "ok");
      return loadState();
    }).catch(fail);
  });

  /* ---------- settings ---------- */

  function fillSettings(s) {
    byId("s-business").value = s.business || "";
    byId("s-review").value = s.reviewAt;
    byId("s-strong").value = s.strongAt;
    byId("s-stale").value = s.staleDays;
    byId("s-watch").value = (s.watchCountries || []).join(", ");
    byId("s-keywords").value = (s.keywords || []).map(function (k) { return k.term + " | " + k.group; }).join("\n");
  }

  function drawSettings() { fillSettings(state.settings); }

  byId("s-defaults").addEventListener("click", function () {
    var keep = byId("s-business").value;
    fillSettings(state.defaults);
    byId("s-business").value = keep;
    flash("Defaults filled in — save to apply them.", "ok");
  });

  byId("settings-form").addEventListener("submit", function (event) {
    event.preventDefault();
    var keywords = byId("s-keywords").value.split("\n").map(function (line) {
      var parts = line.split("|");
      return { term: parts[0].trim(), group: (parts.slice(1).join("|") || "").trim() };
    }).filter(function (k) { return k.term; });
    var body = {
      business: byId("s-business").value,
      reviewAt: parseInt(byId("s-review").value, 10) || 0,
      strongAt: parseInt(byId("s-strong").value, 10) || 0,
      staleDays: parseInt(byId("s-stale").value, 10) || 0,
      watchCountries: byId("s-watch").value.split(",").map(function (x) { return x.trim(); }).filter(Boolean),
      keywords: keywords,
      by: screener()
    };
    api("PUT", "api/settings", body).then(function (s) {
      state = s;
      drawSettings();
      drawListLine();
      flash("Settings saved and logged.", "ok");
    }).catch(fail);
  });

  /* ---------- start ---------- */

  loadState().then(function (s) {
    s.dispositions.forEach(function (d) { dispositionText[d.id] = d.text.split(" (")[0]; });
    drawRedFlags();
    resetForm();
  }).catch(fail);
})();
