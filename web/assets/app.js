/* Mandi Net-Realization Advisor — the local interface.
 *
 * Every rupee is worked out in the Go package behind /api and arrives here as
 * a rupee string ("14804.00"). This file formats those strings and draws
 * them; it does no arithmetic on money, so there is no second copy of the
 * net-realization rules to drift out of step with the tested one. The chart
 * turns strings into numbers only to place points on the screen.
 *
 * Everything is built with createElement and textContent: a market name or a
 * note is whatever the file or the farmer typed, and it goes into the page as
 * text, never as markup. */
(function () {
  "use strict";

  /* ---------- helpers ---------- */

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
  function fail(err) { flash(err && err.message ? err.message : String(err), "bad"); }

  function query(params) {
    var parts = [];
    Object.keys(params).forEach(function (k) {
      var v = params[k];
      if (v === undefined || v === null || v === "") return;
      parts.push(encodeURIComponent(k) + "=" + encodeURIComponent(v));
    });
    return parts.length ? "?" + parts.join("&") : "";
  }

  function api(method, path, body, raw) {
    var options = { method: method, headers: {} };
    if (raw !== undefined) {
      options.headers["Content-Type"] = "text/csv";
      options.body = raw;
    } else if (body !== undefined) {
      options.headers["Content-Type"] = "application/json";
      options.body = JSON.stringify(body);
    }
    return fetch(path, options).then(function (response) {
      return response.json().then(function (payload) {
        if (!response.ok) throw new Error((payload && payload.error) || ("the tool returned " + response.status));
        return payload;
      });
    });
  }

  /* Indian digit grouping on a rupee string, with no float in between:
     "1480400.50" → "₹14,80,400.50". */
  function inr(s) {
    s = String(s === undefined || s === null ? "0.00" : s);
    var neg = s.charAt(0) === "-";
    if (neg) s = s.slice(1);
    var parts = s.split(".");
    var whole = parts[0], frac = parts[1] || "00";
    var grouped = whole;
    if (whole.length > 3) {
      var head = whole.slice(0, -3), tail = whole.slice(-3);
      head = head.replace(/\B(?=(\d{2})+(?!\d))/g, ",");
      grouped = head + "," + tail;
    }
    return (neg ? "−₹" : "₹") + grouped + "." + frac;
  }
  function isZero(s) { return /^-?0+(\.0+)?$/.test(String(s)); }
  function isNeg(s) { return String(s).charAt(0) === "-"; }
  function pct(s) { return isZero(s) ? "—" : s.replace(/\.00$/, "") + "%"; }
  function kg(n) { return Number(n).toLocaleString("en-IN") + " kg"; }
  function qtl(n) { var q = Number(n) / 100; return (Math.round(q * 100) / 100).toLocaleString("en-IN") + " q"; }

  /* ---------- state ---------- */

  var state = null;

  function commodity(name) {
    var list = (state && state.commodities) || [];
    for (var i = 0; i < list.length; i++) if (list[i].name === name) return list[i];
    return null;
  }

  function fillSelect(select, values, keep, allLabel) {
    var previous = keep !== undefined ? keep : select.value;
    clear(select);
    if (allLabel) select.appendChild(new Option(allLabel, ""));
    values.forEach(function (v) { select.appendChild(new Option(v || "(none)", v)); });
    var found = Array.prototype.some.call(select.options, function (o) { return o.value === previous; });
    if (found) select.value = previous;
  }

  function fillPickers() {
    var names = state.commodities.map(function (c) { return c.name; });
    ["r", "t"].forEach(function (p) {
      fillSelect(byId(p + "-commodity"), names);
      fillVarieties(p);
    });
    var dl = byId("market-names");
    clear(dl);
    state.marketNames.forEach(function (n) { dl.appendChild(new Option(n, n)); });
  }

  function fillVarieties(p) {
    var c = commodity(byId(p + "-commodity").value);
    fillSelect(byId(p + "-variety"), c ? c.varieties : [], undefined, p === "r" ? "All varieties, each ranked separately" : "All varieties, each shown separately");
  }

  function loadState() {
    return api("GET", "api/state").then(function (s) {
      state = s;
      byId("data-file").textContent = s.dataFile;
      byId("data-file-full").textContent = s.dataFile;
      byId("price-count").textContent = s.priceCount.toLocaleString("en-IN");
      fillPickers();
      renderMarkets();
      fillSettings();
      byId("rank-nodata").hidden = s.commodities.length > 0;
      byId("rank-form").hidden = s.commodities.length === 0;
      return s;
    });
  }

  /* ---------- tabs ---------- */

  function showTab(name) {
    Array.prototype.forEach.call(document.querySelectorAll("[data-tab]"), function (b) {
      b.setAttribute("aria-pressed", String(b.getAttribute("data-tab") === name));
    });
    Array.prototype.forEach.call(document.querySelectorAll(".panel"), function (p) {
      p.hidden = p.id !== "panel-" + name;
    });
    flash("");
    if (name === "trend" && byId("t-commodity").value) runTrend();
  }

  /* ---------- ranking ---------- */

  function rankParams() {
    return {
      commodity: byId("r-commodity").value, variety: byId("r-variety").value, asOf: byId("r-asof").value,
      quantityKg: byId("r-qty").value, vehicleCapacityKg: byId("r-cap").value, basis: byId("r-basis").value,
      averageDays: byId("r-avg").value, maxAgeDays: byId("r-age").value
    };
  }

  function runRank() {
    var params = rankParams();
    byId("rank-csv").href = "api/rank.csv" + query(params);
    if (!params.commodity) return Promise.resolve();
    return api("GET", "api/rank" + query(params)).then(renderRank).catch(fail);
  }

  function renderRank(r) {
    var out = byId("rank-out");
    clear(out);
    var rows = r.rows;
    var label = r.query.commodity + (r.query.variety ? " (" + r.query.variety + ")" : "");

    if (!rows.length) {
      var none = el("div", "verdict warn");
      none.appendChild(el("div", "k", label));
      none.appendChild(el("div", "v", "No set-up market has a price for this yet"));
      none.appendChild(el("div", "sub", "Set up the costs for a market under Markets & costs, or import prices for the markets you have."));
      out.appendChild(none);
    } else {
      var top = rows[0];
      var v = el("div", top.stale ? "verdict warn" : "verdict");
      v.appendChild(el("div", "k", "Best for " + kg(r.query.lot.quantityKg) + " of " + label));
      v.appendChild(el("div", "v", "Sell at " + top.market + ": " + inr(top.net) + " in hand"));
      var sub = inr(top.netPerQuintal) + " per quintal after every charge, on a " + r.query.basis + " price of " +
        inr(top.pricePerQuintal) + " from " + top.priceDate + ".";
      if (rows.length > 1) sub += " " + inr(rows[1].behindBest) + " more than " + rows[1].market + ", the next best.";
      if (top.stale) sub += " Every price here is older than " + r.query.maxAgeDays + " days — import fresher prices before you decide.";
      v.appendChild(el("div", "sub", sub));
      out.appendChild(v);

      var wrap = el("div", "tablewrap");
      var table = el("table", "breakdown board");
      var head = el("tr");
      ["#", "Market", "Price / q", "Gross", "Charges", "Freight", "Net in hand", "Net / q", "Behind best", "Price to match"].forEach(function (h, i) {
        head.appendChild(el("th", i >= 2 ? "num" : "", h));
      });
      var thead = el("thead"); thead.appendChild(head); table.appendChild(thead);
      var tbody = el("tbody");
      var working = el("div");
      rows.forEach(function (row, i) {
        var tr = el("tr", (i === 0 ? "top " : "") + (isNeg(row.net) ? "loss" : ""));
        tr.appendChild(el("td", "", row.rank));
        var name = el("td");
        var btn = el("button", "mk", row.market);
        btn.type = "button";
        btn.title = "Show the working";
        btn.addEventListener("click", function () { showWorking(working, row, r.query); });
        name.appendChild(btn);
        if (row.enam) name.appendChild(el("span", "chip enam", "eNAM"));
        if (row.stale) name.appendChild(el("span", "chip stale", row.ageDays + " d old"));
        var detail = [row.variety, row.grade, row.priceDate + (row.quotes > 1 ? " · " + row.quotes + "-day mean" : "")].filter(Boolean).join(" · ");
        name.appendChild(el("span", "sub2", detail));
        tr.appendChild(name);
        var charges = sumStrings([row.commission, row.marketFee, row.labour, row.other]);
        [inr(row.pricePerQuintal), inr(row.gross), charges, inr(row.freight)].forEach(function (t) { tr.appendChild(el("td", "num", t)); });
        tr.appendChild(el("td", "num net", inr(row.net)));
        tr.appendChild(el("td", "num", inr(row.netPerQuintal)));
        tr.appendChild(el("td", "num", isZero(row.behindBest) ? "—" : inr(row.behindBest)));
        tr.appendChild(el("td", "num", i === 0 ? "—" : (row.canMatch ? inr(row.priceToMatch) : "cannot")));
        tbody.appendChild(tr);
      });
      table.appendChild(tbody);
      wrap.appendChild(table);
      out.appendChild(wrap);
      out.appendChild(el("p", "hint", "Charges are commission, market fee, labour and other deductions together. Price to match is the price per quintal a market would have to report to leave as much in hand as the top one. Select a market for the full working."));
      out.appendChild(working);
      showWorking(working, top, r.query);
    }

    var lists = el("div", "lists");
    if (r.unconfigured.length) {
      var box = el("div");
      box.appendChild(el("h4", "", "Quoted, but no costs set up — not ranked"));
      var ul = el("ul");
      r.unconfigured.forEach(function (u) {
        var li = el("li", "", u.market + (u.variety ? " · " + u.variety : "") + " — " + inr(u.price) + " / q gross on " + u.priceDate);
        var b = el("button", "", "Set up costs");
        b.type = "button";
        b.addEventListener("click", function () { editMarket({ name: u.market, roundTrip: true }); showTab("markets"); });
        li.appendChild(b);
        ul.appendChild(li);
      });
      box.appendChild(ul);
      lists.appendChild(box);
    }
    if (r.noPrice.length) {
      var box2 = el("div");
      box2.appendChild(el("h4", "", "Set up, but no " + label + " price on or before " + r.query.asOf));
      var ul2 = el("ul");
      r.noPrice.forEach(function (n) { ul2.appendChild(el("li", "", n)); });
      box2.appendChild(ul2);
      lists.appendChild(box2);
    }
    if (lists.firstChild) out.appendChild(lists);
  }

  /* Display-only sum of rupee strings, done in integer paise so the total
     shown is exact. */
  function toPaise(s) {
    var neg = s.charAt(0) === "-"; if (neg) s = s.slice(1);
    var p = s.split("."); var v = parseInt(p[0], 10) * 100 + parseInt((p[1] || "0").padEnd(2, "0"), 10);
    return neg ? -v : v;
  }
  function sumStrings(list) {
    var total = list.reduce(function (a, s) { return a + toPaise(s); }, 0);
    var neg = total < 0; total = Math.abs(total);
    var str = Math.floor(total / 100) + "." + String(total % 100).padStart(2, "0");
    return inr((neg ? "-" : "") + str);
  }

  function showWorking(box, row, q) {
    clear(box);
    var w = el("div", "working");
    w.appendChild(el("h3", "", "The working: " + row.market));
    var t = el("table", "breakdown");
    function line(label, value, cls) {
      var tr = el("tr", cls || "");
      tr.appendChild(el("td", "", label));
      tr.appendChild(el("td", "num", value));
      t.appendChild(tr);
    }
    line("Quantity leaving the farm", kg(row.quantityKg) + " (" + qtl(row.quantityKg) + ")");
    if (row.lostKg) line("Lost on the road", "− " + kg(row.lostKg));
    line("Sold at the weighbridge", kg(row.soldKg));
    line(q.basis + " price per quintal, " + row.priceDate, inr(row.pricePerQuintal));
    line("Gross sale value", inr(row.gross), "sub");
    line("Commission", "− " + inr(row.commission));
    line("Market fee", "− " + inr(row.marketFee));
    line("Labour / hamali", "− " + inr(row.labour));
    line("Other charges", "− " + inr(row.other));
    line("Freight: " + row.trips + " trip" + (row.trips === 1 ? "" : "s") + (row.kmCharged ? ", " + row.kmCharged + " km charged each" : ""), "− " + inr(row.freight));
    line("Net in hand", inr(row.net), "total");
    line("Net per quintal sent", inr(row.netPerQuintal), "sub");
    w.appendChild(t);
    box.appendChild(w);
  }

  /* ---------- trends ---------- */

  function runTrend() {
    var params = { commodity: byId("t-commodity").value, variety: byId("t-variety").value, from: byId("t-from").value, to: byId("t-to").value };
    if (!params.commodity) return Promise.resolve();
    return api("GET", "api/trend" + query(params)).then(renderTrend).catch(fail);
  }

  var SVGNS = "http://www.w3.org/2000/svg";
  function svg(tag, attrs) {
    var n = document.createElementNS(SVGNS, tag);
    Object.keys(attrs || {}).forEach(function (k) { n.setAttribute(k, attrs[k]); });
    return n;
  }
  function dayIndex(d) { return Date.UTC(+d.slice(0, 4), +d.slice(5, 7) - 1, +d.slice(8, 10)) / 86400000; }

  function renderTrend(tr) {
    var out = byId("trend-out");
    clear(out);
    var metric = byId("t-metric").value;
    var series = tr.series.filter(function (s) { return metric === "modal" || s.configured; }).slice(0, 8);
    if (!series.length) {
      out.appendChild(el("p", "empty", metric === "net" ? "No set-up market has prices in this window." : "No prices in this window."));
      return;
    }
    function val(p) { return parseFloat(metric === "net" ? p.netPerQuintal : p.modal); }

    var x0 = dayIndex(tr.from), x1 = Math.max(dayIndex(tr.to), x0 + 1);
    var lo = Infinity, hi = -Infinity;
    series.forEach(function (s) { s.points.forEach(function (p) { lo = Math.min(lo, val(p)); hi = Math.max(hi, val(p)); }); });
    if (hi === lo) { hi += 1; lo -= 1; }
    var pad = (hi - lo) * 0.08; lo -= pad; hi += pad;

    var W = 760, H = 300, L = 70, R = 12, T = 12, B = 30;
    function X(d) { return L + (dayIndex(d) - x0) / (x1 - x0) * (W - L - R); }
    function Y(v) { return T + (hi - v) / (hi - lo) * (H - T - B); }

    var chart = svg("svg", { "class": "chart", viewBox: "0 0 " + W + " " + H, role: "img",
      "aria-label": (metric === "net" ? "Net per quintal" : "Modal price per quintal") + " for " + tr.commodity + " from " + tr.from + " to " + tr.to });
    for (var i = 0; i <= 4; i++) {
      var v = lo + (hi - lo) * i / 4, y = Y(v);
      chart.appendChild(svg("line", { "class": "grid", x1: L, x2: W - R, y1: y, y2: y }));
      var label = svg("text", { "class": "axis", x: L - 6, y: y + 4, "text-anchor": "end" });
      label.textContent = "₹" + Math.round(v).toLocaleString("en-IN");
      chart.appendChild(label);
    }
    [tr.from, tr.to].forEach(function (d, j) {
      var t = svg("text", { "class": "axis", x: X(d), y: H - 8, "text-anchor": j ? "end" : "start" });
      t.textContent = d;
      chart.appendChild(t);
    });
    var legend = el("div", "legend");
    series.forEach(function (s, k) {
      var cls = "s" + k;
      var pts = s.points.map(function (p) { return X(p.date).toFixed(1) + "," + Y(val(p)).toFixed(1); });
      chart.appendChild(svg("polyline", { "class": "line " + cls, points: pts.join(" ") }));
      s.points.forEach(function (p) {
        var c = svg("circle", { "class": "dot " + cls, cx: X(p.date), cy: Y(val(p)), r: 2.6 });
        var tip = svg("title");
        tip.textContent = s.market + " · " + p.date + " · " + inr(metric === "net" ? p.netPerQuintal : p.modal);
        c.appendChild(tip);
        chart.appendChild(c);
      });
      var item = el("span");
      item.appendChild(el("span", "sw " + cls));
      item.appendChild(document.createTextNode(seriesName(s)));
      legend.appendChild(item);
    });
    out.appendChild(legend);
    out.appendChild(chart);
    if (tr.series.length > series.length && metric === "modal") out.appendChild(el("p", "hint", "Showing the first 8 lines; choose a variety to narrow it."));

    var wrap = el("div", "tablewrap");
    var table = el("table", "breakdown board");
    var head = el("tr");
    ["Market", "Days quoted", "First", "Latest", "Change", "Mean", "Low", "High"].forEach(function (h, i) { head.appendChild(el("th", i ? "num" : "", h)); });
    var thead = el("thead"); thead.appendChild(head); table.appendChild(thead);
    var tbody = el("tbody");
    tr.series.forEach(function (s) {
      var row = el("tr");
      row.appendChild(el("td", "", seriesName(s)));
      row.appendChild(el("td", "num", s.points.length));
      row.appendChild(el("td", "num", inr(s.stats.first)));
      row.appendChild(el("td", "num", inr(s.stats.latest)));
      var ch = s.stats.changeBps;
      row.appendChild(el("td", "num " + (ch > 0 ? "up" : ch < 0 ? "down" : ""), (ch > 0 ? "+" : "") + (ch / 100).toFixed(2) + "%"));
      [s.stats.mean, s.stats.low, s.stats.high].forEach(function (m) { row.appendChild(el("td", "num", inr(m))); });
      tbody.appendChild(row);
    });
    table.appendChild(tbody);
    wrap.appendChild(table);
    out.appendChild(el("h3", "sub", "Modal price per quintal over the window"));
    out.appendChild(wrap);
  }
  function seriesName(s) { return s.market + (s.variety ? " · " + s.variety : "") + (s.grade ? " · " + s.grade : ""); }

  /* ---------- markets ---------- */

  var marketFields = {
    "m-trip": "freightPerTrip", "m-km": "freightPerKm", "m-fq": "freightPerQuintal",
    "m-comm": "commissionPct", "m-fee": "marketFeePct", "m-loss": "transitLossPct",
    "m-labour": "labourPerQuintal", "m-oq": "otherPerQuintal", "m-ol": "otherPerLot"
  };

  function renderMarkets() {
    var tbody = byId("market-table").querySelector("tbody");
    clear(tbody);
    byId("market-empty").hidden = state.markets.length > 0;
    state.markets.forEach(function (m) {
      var tr = el("tr");
      var name = el("td", "", m.name);
      if (m.enam) name.appendChild(el("span", "chip enam", "eNAM"));
      if (m.notes) name.appendChild(el("span", "sub2", m.notes));
      tr.appendChild(name);
      tr.appendChild(el("td", "num", m.distanceKm));
      var f = [];
      if (!isZero(m.freightPerTrip)) f.push(inr(m.freightPerTrip) + "/trip");
      if (!isZero(m.freightPerKm)) f.push(inr(m.freightPerKm) + "/km" + (m.roundTrip ? " ×2" : ""));
      if (!isZero(m.freightPerQuintal)) f.push(inr(m.freightPerQuintal) + "/q");
      tr.appendChild(el("td", "", f.join(" + ") || "—"));
      tr.appendChild(el("td", "num", pct(m.commissionPct)));
      tr.appendChild(el("td", "num", pct(m.marketFeePct)));
      tr.appendChild(el("td", "num", isZero(m.labourPerQuintal) ? "—" : inr(m.labourPerQuintal)));
      tr.appendChild(el("td", "num", pct(m.transitLossPct)));
      var acts = el("td", "acts");
      var edit = el("button", "", "Edit"); edit.type = "button";
      edit.addEventListener("click", function () { editMarket(m); });
      var del = el("button", "danger", "Delete"); del.type = "button";
      del.addEventListener("click", function () {
        if (!window.confirm("Delete the costs for " + m.name + "? Its prices are kept.")) return;
        api("DELETE", "api/market" + query({ name: m.name })).then(loadState).then(function () { flash("Deleted " + m.name + ".", "ok"); }).catch(fail);
      });
      acts.appendChild(edit); acts.appendChild(document.createTextNode(" ")); acts.appendChild(del);
      tr.appendChild(acts);
      tbody.appendChild(tr);
    });
  }

  function editMarket(m) {
    byId("market-form-title").textContent = m.name ? "Edit " + m.name : "Add a market";
    byId("m-name").value = m.name || "";
    byId("m-distance").value = m.distanceKm || 0;
    byId("m-roundtrip").checked = m.roundTrip !== false;
    byId("m-enam").checked = !!m.enam;
    byId("m-notes").value = m.notes || "";
    Object.keys(marketFields).forEach(function (id) {
      var v = m[marketFields[id]];
      byId(id).value = v && !isZero(v) ? v : "";
    });
    byId("m-name").focus();
  }

  function saveMarket(e) {
    e.preventDefault();
    var m = {
      name: byId("m-name").value, distanceKm: parseInt(byId("m-distance").value || "0", 10),
      roundTrip: byId("m-roundtrip").checked, enam: byId("m-enam").checked, notes: byId("m-notes").value
    };
    Object.keys(marketFields).forEach(function (id) { m[marketFields[id]] = byId(id).value.trim(); });
    api("PUT", "api/market", m).then(function (saved) {
      editMarket({});
      return loadState().then(function () { flash("Saved " + saved.name + ".", "ok"); runRank(); });
    }).catch(fail);
  }

  /* ---------- import ---------- */

  function importFile() {
    var file = byId("i-file").files[0];
    if (!file) { flash("Choose a CSV file first.", "bad"); return; }
    file.text().then(function (text) { return api("POST", "api/prices.csv", undefined, text); }).then(function (res) {
      var box = byId("import-report");
      clear(box);
      box.appendChild(el("p", "", "Read " + res.read + " quotes: " + res.added + " new, " + res.replaced + " replaced. Now holding " + res.total + "."));
      if (res.warnings.length) {
        var ul = el("ul");
        res.warnings.slice(0, 50).forEach(function (w) { ul.appendChild(el("li", "", w)); });
        if (res.warnings.length > 50) ul.appendChild(el("li", "", "… and " + (res.warnings.length - 50) + " more"));
        box.appendChild(ul);
      }
      flash("Imported " + file.name + ".", "ok");
      return loadState().then(runRank);
    }).catch(fail);
  }

  /* ---------- settings ---------- */

  function fillSettings() {
    var s = state.settings;
    byId("s-place").value = s.place || "";
    byId("s-qty").value = s.quantityKg;
    byId("s-cap").value = s.vehicleCapacityKg;
    byId("s-basis").value = s.basis;
    byId("s-avg").value = s.averageDays;
    byId("s-age").value = s.maxAgeDays;
  }

  function applyDefaultsToRank() {
    var s = state.settings;
    byId("r-qty").value = s.quantityKg;
    byId("r-cap").value = s.vehicleCapacityKg;
    byId("r-basis").value = s.basis;
    byId("r-avg").value = s.averageDays;
    byId("r-age").value = s.maxAgeDays;
  }

  function saveSettings(e) {
    e.preventDefault();
    var body = {
      place: byId("s-place").value, quantityKg: parseInt(byId("s-qty").value, 10) || 0,
      vehicleCapacityKg: parseInt(byId("s-cap").value, 10) || 0, basis: byId("s-basis").value,
      averageDays: parseInt(byId("s-avg").value, 10) || 0, maxAgeDays: parseInt(byId("s-age").value, 10) || 0
    };
    api("PUT", "api/settings", body).then(function (s) {
      state = s; applyDefaultsToRank(); flash("Defaults saved.", "ok");
    }).catch(fail);
  }

  /* ---------- wiring ---------- */

  function init() {
    Array.prototype.forEach.call(document.querySelectorAll("[data-tab]"), function (b) {
      b.addEventListener("click", function () { showTab(b.getAttribute("data-tab")); });
    });
    byId("rank-form").addEventListener("submit", function (e) { e.preventDefault(); runRank(); });
    byId("r-commodity").addEventListener("change", function () { fillVarieties("r"); runRank(); });
    ["r-variety", "r-basis"].forEach(function (id) { byId(id).addEventListener("change", runRank); });
    byId("trend-form").addEventListener("submit", function (e) { e.preventDefault(); runTrend(); });
    byId("t-commodity").addEventListener("change", function () { fillVarieties("t"); runTrend(); });
    ["t-variety", "t-metric"].forEach(function (id) { byId(id).addEventListener("change", runTrend); });
    byId("market-form").addEventListener("submit", saveMarket);
    byId("m-reset").addEventListener("click", function () { editMarket({}); });
    byId("i-go").addEventListener("click", importFile);
    byId("i-sample").addEventListener("click", function () {
      api("POST", "api/sample").then(function (res) {
        flash("Loaded the illustrative sample: " + res.added + " made-up quotes and three sample markets. Remove them with Clear all prices and Delete.", "ok");
        return loadState().then(runRank);
      }).catch(fail);
    });
    byId("i-clear").addEventListener("click", function () {
      if (!window.confirm("Remove every imported price? Your markets and costs are kept.")) return;
      api("DELETE", "api/prices").then(function (res) {
        flash("Removed " + res.removed + " quotes.", "ok");
        clear(byId("rank-out")); clear(byId("trend-out"));
        return loadState();
      }).catch(fail);
    });
    byId("settings-form").addEventListener("submit", saveSettings);

    loadState().then(function (s) {
      byId("r-asof").value = s.today;
      byId("t-to").value = s.today;
      var d = new Date(s.today + "T00:00:00Z"); d.setUTCDate(d.getUTCDate() - 29);
      byId("t-from").value = d.toISOString().slice(0, 10);
      applyDefaultsToRank();
      return runRank();
    }).catch(fail);
  }

  init();
})();
