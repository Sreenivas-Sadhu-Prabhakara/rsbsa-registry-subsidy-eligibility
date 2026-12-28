/* RSBSA Registry & Subsidy Eligibility — the local interface.
 *
 * Every rule lives in the Go package behind /api; this file only reads the
 * answers and draws them. Areas travel as whole square metres and money as
 * whole centavos: text typed here is converted with string arithmetic, never
 * through a binary float. Everything typed by the user goes into the page with
 * textContent, never as markup. */
(function () {
  "use strict";

  var state = null;
  var editingMember = null;   // id or null
  var editingProgram = null;
  var editingClaim = null;

  /* ---------- helpers ---------- */

  function el(tag, className, text) {
    var node = document.createElement(tag);
    if (className) node.className = className;
    if (text !== undefined && text !== null) node.textContent = String(text);
    return node;
  }
  function clear(node) { while (node.firstChild) node.removeChild(node.firstChild); }
  function byId(id) { return document.getElementById(id); }
  function td(text, className) { return el("td", className, text); }

  function flash(message, level) {
    var box = byId("flash");
    box.textContent = message || "";
    if (level) box.setAttribute("data-level", level); else box.removeAttribute("data-level");
    box.hidden = !message;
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

  /* Fixed-point text <-> integer, e.g. ("1.25", 4) -> 12500. */
  function parseFixed(text, places, what) {
    var s = String(text || "").replace(/,/g, "").trim();
    if (s === "") return 0;
    if (!/^\d*(\.\d*)?$/.test(s)) throw new Error(what + " \"" + text + "\" is not a number");
    var parts = s.split(".");
    var whole = parts[0] || "0";
    var frac = parts[1] || "";
    if (frac.length > places) throw new Error(what + " \"" + text + "\" has more than " + places + " decimal places");
    while (frac.length < places) frac += "0";
    var n = parseInt(whole + frac, 10);
    if (!Number.isSafeInteger(n)) throw new Error(what + " \"" + text + "\" is too large");
    return n;
  }
  function formatFixed(n, places, keepZeros) {
    var neg = n < 0; n = Math.abs(n);
    var s = String(n);
    while (s.length <= places) s = "0" + s;
    var whole = s.slice(0, s.length - places), frac = s.slice(s.length - places);
    if (!keepZeros) frac = frac.replace(/0+$/, "");
    return (neg ? "-" : "") + whole + (frac ? "." + frac : "");
  }
  function ha(sqm) { return formatFixed(sqm || 0, 4, false); }
  function peso(c) {
    var s = formatFixed(c || 0, 2, true), p = s.split(".");
    return "₱" + p[0].replace(/\B(?=(\d{3})+(?!\d))/g, ",") + "." + p[1];
  }
  function list(text) { return String(text || "").split(",").map(function (s) { return s.trim(); }).filter(Boolean); }
  function intVal(id) { var n = parseInt(byId(id).value, 10); return isNaN(n) ? 0 : n; }

  function memberName(id) {
    var m = state.members.find(function (x) { return x.id === id; });
    return m ? m.name : id;
  }
  function programName(id) {
    var p = state.programs.find(function (x) { return x.id === id; });
    return p ? p.name : id;
  }

  function option(select, value, label) {
    var o = el("option", null, label); o.value = value; select.appendChild(o);
  }

  /* ---------- tabs ---------- */

  function showTab(name) {
    document.querySelectorAll("[data-tab]").forEach(function (b) {
      b.setAttribute("aria-pressed", b.getAttribute("data-tab") === name ? "true" : "false");
    });
    document.querySelectorAll(".panel").forEach(function (p) { p.hidden = p.id !== "panel-" + name; });
    flash("");
    if (name === "board") loadBoard();
  }
  document.querySelectorAll("[data-tab]").forEach(function (b) {
    b.addEventListener("click", function () { showTab(b.getAttribute("data-tab")); });
  });

  /* ---------- state ---------- */

  function load() {
    return api("GET", "api/state").then(function (s) {
      state = s;
      byId("data-file").textContent = s.dataFile;
      byId("coop-name").value = s.coop || "";
      byId("csv-columns").textContent = s.columns.join(",");
      var dl = byId("season-list"); clear(dl);
      s.seasons.forEach(function (season) { option(dl, season, season); });
      if (!byId("board-season").value) byId("board-season").value = s.seasons.length ? s.seasons[s.seasons.length - 1] : String(new Date().getFullYear()) + " DS";
      fillProgramSelects();
      fillMemberSelect();
      drawMembers();
      drawPrograms();
      drawClaims();
      drawPresets();
      drawStale();
    }).catch(function (e) { flash(e.message, "bad"); });
  }

  function fillProgramSelects() {
    ["board-program", "c-program"].forEach(function (id) {
      var sel = byId(id), keep = sel.value; clear(sel);
      state.programs.forEach(function (p) { option(sel, p.id, p.name); });
      if (keep && state.programs.some(function (p) { return p.id === keep; })) sel.value = keep;
    });
  }
  function fillMemberSelect() {
    var sel = byId("c-member"), keep = sel.value; clear(sel);
    state.members.slice().sort(function (a, b) { return a.name.localeCompare(b.name); })
      .forEach(function (m) { option(sel, m.id, m.name + (m.rsbsaNo ? " · " + m.rsbsaNo : "")); });
    if (keep) sel.value = keep;
  }

  /* ---------- board ---------- */

  var stateLabel = {
    "ineligible-claimed": ["Claimed, not eligible", "red"],
    "over-claimed": ["Over-claimed", "red"],
    "not-claimed": ["Eligible, not claimed", "amber"],
    "listed": ["Listed", "amber"],
    "released": ["Released", "amber"],
    "received": ["Received", "green"],
    "ineligible": ["Not eligible", ""]
  };

  function benefit(units, centavos, prog) {
    var parts = [];
    if (prog.unitsPerHa > 0) parts.push(units + " " + (prog.unit || "units"));
    if (prog.fixedCentavos > 0 || prog.perHaCentavos > 0) parts.push(peso(centavos));
    return parts.join(" + ") || "—";
  }

  function loadBoard() {
    var program = byId("board-program").value;
    var season = byId("board-season").value.trim();
    var tbody = document.querySelector("#board-table tbody");
    clear(tbody); clear(byId("board-counts"));
    byId("board-basis").textContent = "";
    byId("board-empty").hidden = !!(program && state && state.members.length);
    byId("board-csv").href = "api/board.csv?program=" + encodeURIComponent(program) + "&season=" + encodeURIComponent(season);
    if (!program) return;
    api("GET", "api/board?program=" + encodeURIComponent(program) + "&season=" + encodeURIComponent(season)).then(function (b) {
      var prog = b.program, t = b.totals;
      byId("board-basis").textContent = (prog.basis ? "Basis: " + prog.basis + ". " : "") + (prog.note || "");
      var counts = [
        [t.eligible + " / " + t.members, "eligible / members", "green"],
        [(t.byState["not-claimed"] || 0), "eligible, not claimed", "amber"],
        [(t.byState["ineligible-claimed"] || 0) + (t.byState["over-claimed"] || 0), "claims to check", "red"],
        [ha(t.eligibleAreaSqm), "eligible hectares", ""],
        [benefit(t.entitledUnits, t.entitledCentavos, prog), "total entitlement", ""],
        [benefit(t.receivedUnits, t.receivedCentavos, prog), "received so far", "green"]
      ];
      counts.forEach(function (c) {
        var box = el("div", "c " + c[2]);
        box.appendChild(el("div", "n", c[0])); box.appendChild(el("div", "l", c[1]));
        byId("board-counts").appendChild(box);
      });
      b.rows.forEach(function (row) {
        var tr = el("tr", stateLabel[row.state][1] === "red" ? "bad" : null);
        var chipCell = td(); chipCell.appendChild(el("span", "chip " + stateLabel[row.state][1], stateLabel[row.state][0])); tr.appendChild(chipCell);
        var nameCell = td(row.name); nameCell.appendChild(el("span", "sub2", row.barangay)); tr.appendChild(nameCell);
        tr.appendChild(td(row.rsbsaNo || "—", "mono"));
        tr.appendChild(td(ha(row.entitlement.countedAreaSqm), "num"));
        tr.appendChild(td(row.entitlement.eligible ? benefit(row.entitlement.units, row.entitlement.amountCentavos, prog) : "—", "num"));
        tr.appendChild(td(row.claims.length ? benefit(row.claimUnits, row.claimAmountCentavos, prog) : "—", "num"));
        var why = td(null, "why");
        row.entitlement.checks.filter(function (c) { return !c.pass; }).forEach(function (c) {
          why.appendChild(el("span", "sub2", c.rule + ": " + c.detail));
        });
        row.flags.forEach(function (f) { why.appendChild(el("span", "flag", f)); });
        if (!why.firstChild && row.entitlement.eligible) why.textContent = "All rules pass";
        tr.appendChild(why);
        var acts = td(null, "acts");
        if (row.entitlement.eligible && row.state === "not-claimed") {
          var btn = el("button", null, "Record claim"); btn.type = "button";
          btn.addEventListener("click", function () {
            resetClaimForm();
            byId("c-member").value = row.memberId; byId("c-program").value = prog.id; byId("c-season").value = b.season;
            byId("c-units").value = row.entitlement.units; byId("c-amount").value = formatFixed(row.entitlement.amountCentavos, 2, true);
            showTab("claims"); byId("c-status").focus();
          });
          acts.appendChild(btn);
        }
        tr.appendChild(acts);
        tbody.appendChild(tr);
      });
    }).catch(function (e) { flash(e.message, "bad"); });
  }
  byId("board-refresh").addEventListener("click", loadBoard);
  byId("board-program").addEventListener("change", loadBoard);
  byId("board-season").addEventListener("change", loadBoard);

  /* ---------- members ---------- */

  function drawMembers() {
    var q = byId("member-filter").value.trim().toLowerCase();
    var tbody = document.querySelector("#member-table tbody"); clear(tbody);
    state.members.filter(function (m) {
      return !q || (m.name + " " + m.rsbsaNo + " " + m.barangay).toLowerCase().indexOf(q) >= 0;
    }).forEach(function (m) {
      var tr = el("tr");
      tr.appendChild(td(m.name));
      tr.appendChild(td(m.rsbsaNo || "—", "mono"));
      tr.appendChild(td(m.rsbsaStatus));
      tr.appendChild(td(m.barangay));
      tr.appendChild(td(m.parcels.length, "num"));
      tr.appendChild(td(ha(m.parcels.reduce(function (s, p) { return s + p.areaSqm; }, 0)), "num"));
      var acts = td(null, "acts"), edit = el("button", null, "Edit"); edit.type = "button";
      edit.addEventListener("click", function () { editMember(m); });
      acts.appendChild(edit); tr.appendChild(acts);
      tbody.appendChild(tr);
    });
  }
  byId("member-filter").addEventListener("input", drawMembers);

  function parcelRow(p) {
    var tr = el("tr");
    function input(value, label, mode) {
      var cell = td(), i = el("input"); i.type = "text"; i.value = value || ""; i.setAttribute("aria-label", label);
      if (mode) i.inputMode = mode;
      cell.appendChild(i); tr.appendChild(cell); return i;
    }
    input(p.barangay, "Parcel barangay").dataset.k = "barangay";
    input(p.municipality, "Parcel municipality").dataset.k = "municipality";
    input(p.areaSqm ? ha(p.areaSqm) : "", "Parcel area in hectares", "decimal").dataset.k = "area";
    var cell = td(), sel = el("select"); sel.setAttribute("aria-label", "Tenure"); sel.dataset.k = "tenure";
    state.tenures.forEach(function (t) { option(sel, t, t); });
    sel.value = p.tenure || "owner"; cell.appendChild(sel); tr.appendChild(cell);
    input((p.crops || []).join(", "), "Crops").dataset.k = "crops";
    var acts = td(null, "acts"), rm = el("button", "danger", "Remove"); rm.type = "button";
    rm.addEventListener("click", function () { tr.remove(); });
    acts.appendChild(rm); tr.appendChild(acts);
    tr.dataset.id = p.id || "";
    document.querySelector("#parcel-table tbody").appendChild(tr);
  }
  byId("parcel-add").addEventListener("click", function () { parcelRow({}); });

  function editMember(m) {
    editingMember = m ? m.id : null;
    byId("member-form-title").textContent = m ? "Edit " + m.name : "Add a member";
    byId("m-name").value = m ? m.name : "";
    byId("m-rsbsa").value = m ? m.rsbsaNo : "";
    byId("m-status").value = m ? m.rsbsaStatus : "registered";
    byId("m-updated").value = m ? m.rsbsaUpdated : "";
    byId("m-sector").value = m ? m.sector : "farmer";
    byId("m-province").value = m ? m.province : "";
    byId("m-barangay").value = m ? m.barangay : "";
    byId("m-municipality").value = m ? m.municipality : "";
    byId("m-active").checked = m ? m.activeMember : true;
    byId("m-machinery").checked = m ? m.usesMachinery : false;
    byId("m-notes").value = m ? m.notes : "";
    clear(document.querySelector("#parcel-table tbody"));
    (m ? m.parcels : [{}]).forEach(parcelRow);
    byId("member-delete").disabled = !m;
    if (m) byId("m-name").focus();
  }

  byId("member-form").addEventListener("submit", function (ev) {
    ev.preventDefault();
    var parcels;
    try {
      parcels = Array.prototype.map.call(document.querySelectorAll("#parcel-table tbody tr"), function (tr) {
        function v(k) { return tr.querySelector("[data-k=" + k + "]").value; }
        return { id: tr.dataset.id, barangay: v("barangay").trim(), municipality: v("municipality").trim(),
          areaSqm: parseFixed(v("area"), 4, "Parcel area"), tenure: v("tenure"), crops: list(v("crops")) };
      }).filter(function (p) { return p.areaSqm > 0 || p.barangay || p.crops.length; });
    } catch (e) { flash(e.message, "bad"); return; }
    var body = {
      id: editingMember || "", name: byId("m-name").value, rsbsaNo: byId("m-rsbsa").value,
      rsbsaStatus: byId("m-status").value, rsbsaUpdated: byId("m-updated").value, sector: byId("m-sector").value,
      barangay: byId("m-barangay").value, municipality: byId("m-municipality").value, province: byId("m-province").value,
      activeMember: byId("m-active").checked, usesMachinery: byId("m-machinery").checked, notes: byId("m-notes").value,
      parcels: parcels
    };
    api("PUT", "api/member", body).then(function (saved) {
      flash("Saved " + saved.name + ".", "ok");
      return load().then(function () { editMember(null); });
    }).catch(function (e) { flash(e.message, "bad"); });
  });
  byId("member-new").addEventListener("click", function () { editMember(null); });
  byId("member-delete").addEventListener("click", function () {
    if (!editingMember || !window.confirm("Delete this member?")) return;
    api("DELETE", "api/member?id=" + encodeURIComponent(editingMember)).then(function () {
      flash("Member deleted.", "ok"); return load().then(function () { editMember(null); });
    }).catch(function (e) { flash(e.message, "bad"); });
  });

  /* ---------- programmes ---------- */

  function ruleSummary(p) {
    var bits = [];
    if (p.requireRegistered) bits.push("RSBSA registered");
    if (p.updatedSince) bits.push("updated since " + p.updatedSince);
    if (p.requireActiveMember) bits.push("active member");
    if (p.requireMachinery) bits.push("machinery");
    if (p.sectors.length) bits.push(p.sectors.join("/"));
    if (p.crops.length) bits.push("crops: " + p.crops.join(", "));
    if (p.tenures.length) bits.push("tenure: " + p.tenures.join(", "));
    if (p.municipalities.length) bits.push("in " + p.municipalities.join(", "));
    if (p.minAreaSqm) bits.push("≥ " + ha(p.minAreaSqm) + " ha");
    if (p.maxAreaSqm) bits.push("≤ " + ha(p.maxAreaSqm) + " ha");
    return bits.join(" · ") || "everyone";
  }
  function benefitSummary(p) {
    var bits = [];
    if (p.unitsPerHa) bits.push(p.unitsPerHa + " " + (p.unit || "units") + "/ha" + (p.roundUnitsUp ? " (round up)" : "") + (p.maxUnits ? ", max " + p.maxUnits : ""));
    if (p.fixedCentavos) bits.push(peso(p.fixedCentavos) + " flat");
    if (p.perHaCentavos) bits.push(peso(p.perHaCentavos) + "/ha");
    if (p.maxCentavos) bits.push("cap " + peso(p.maxCentavos));
    return bits.join(" + ") || "not set yet";
  }

  function drawPrograms() {
    var tbody = document.querySelector("#program-table tbody"); clear(tbody);
    state.programs.forEach(function (p) {
      var tr = el("tr");
      var name = td(p.name); name.appendChild(el("span", "sub2", p.basis)); tr.appendChild(name);
      tr.appendChild(td(ruleSummary(p), "why"));
      tr.appendChild(td(benefitSummary(p)));
      var acts = td(null, "acts"), edit = el("button", null, "Edit"); edit.type = "button";
      edit.addEventListener("click", function () { editProgram(p); });
      acts.appendChild(edit); tr.appendChild(acts);
      tbody.appendChild(tr);
    });
  }

  // Programmes saved from an old preset whose amount was out of date. Nothing
  // changes until the coop picks one of the two answers.
  function drawStale() {
    var box = byId("stale"); clear(box);
    (state.stale || []).forEach(function (n) {
      var div = el("div", "note"); div.setAttribute("role", "status");
      div.appendChild(el("p", null, "Out of date since " + n.since + ": " + n.name + ". " + n.message));
      var row = el("div", "btnrow");
      [["current", "This is the FY 2023-2024 round or later: use PHP 7,000"],
       ["earlier", "This is an earlier round: keep PHP 5,000"]].forEach(function (c) {
        var b = el("button", "btn", c[1]); b.type = "button";
        b.addEventListener("click", function () {
          api("POST", "api/program/rffa-round?id=" + encodeURIComponent(n.programId) + "&round=" + c[0]).then(function (p) {
            flash("Saved " + p.name + ".", "ok");
            return load();
          }).catch(function (e) { flash(e.message, "bad"); });
        });
        row.appendChild(b);
      });
      div.appendChild(row);
      box.appendChild(div);
    });
  }

  function drawPresets() {
    var box = byId("preset-buttons"); clear(box);
    state.presets.forEach(function (preset) {
      var b = el("button", "btn ghost", "+ " + preset.program.name); b.type = "button";
      b.addEventListener("click", function () {
        api("POST", "api/preset?key=" + encodeURIComponent(preset.key)).then(function (p) {
          flash("Added " + p.name + ". Check its numbers against this season's guidelines.", "ok");
          return load().then(function () { editProgram(state.programs.find(function (x) { return x.id === p.id; })); });
        }).catch(function (e) { flash(e.message, "bad"); });
      });
      box.appendChild(b);
    });
  }

  function editProgram(p) {
    editingProgram = p ? p.id : null;
    byId("program-form-title").textContent = p ? "Edit " + p.name : "Add a programme";
    byId("p-name").value = p ? p.name : "";
    byId("p-basis").value = p ? p.basis : "";
    byId("p-note").value = p ? p.note : "";
    byId("p-registered").checked = p ? p.requireRegistered : true;
    byId("p-active").checked = p ? p.requireActiveMember : false;
    byId("p-machinery").checked = p ? p.requireMachinery : false;
    byId("p-updated").value = p ? p.updatedSince : "";
    byId("p-sectors").value = p ? p.sectors.join(", ") : "";
    byId("p-crops").value = p ? p.crops.join(", ") : "";
    byId("p-tenures").value = p ? p.tenures.join(", ") : "";
    byId("p-munis").value = p ? p.municipalities.join(", ") : "";
    byId("p-minarea").value = p && p.minAreaSqm ? ha(p.minAreaSqm) : "";
    byId("p-maxarea").value = p && p.maxAreaSqm ? ha(p.maxAreaSqm) : "";
    byId("p-perseason").value = p ? p.claimsPerSeason : 1;
    byId("p-unit").value = p ? p.unit : "";
    byId("p-unitsperha").value = p ? p.unitsPerHa : 0;
    byId("p-maxunits").value = p ? p.maxUnits : 0;
    byId("p-roundup").checked = p ? p.roundUnitsUp : false;
    byId("p-fixed").value = formatFixed(p ? p.fixedCentavos : 0, 2, true);
    byId("p-perha").value = formatFixed(p ? p.perHaCentavos : 0, 2, true);
    byId("p-maxcash").value = formatFixed(p ? p.maxCentavos : 0, 2, true);
    byId("program-delete").disabled = !p;
  }

  byId("program-form").addEventListener("submit", function (ev) {
    ev.preventDefault();
    var body;
    try {
      body = {
        id: editingProgram || "", name: byId("p-name").value, basis: byId("p-basis").value, note: byId("p-note").value,
        requireRegistered: byId("p-registered").checked, updatedSince: byId("p-updated").value,
        requireActiveMember: byId("p-active").checked, requireMachinery: byId("p-machinery").checked,
        sectors: list(byId("p-sectors").value), crops: list(byId("p-crops").value),
        tenures: list(byId("p-tenures").value), municipalities: list(byId("p-munis").value),
        minAreaSqm: parseFixed(byId("p-minarea").value, 4, "Minimum area"),
        maxAreaSqm: parseFixed(byId("p-maxarea").value, 4, "Maximum area"),
        unit: byId("p-unit").value, unitsPerHa: intVal("p-unitsperha"), roundUnitsUp: byId("p-roundup").checked,
        maxUnits: intVal("p-maxunits"),
        fixedCentavos: parseFixed(byId("p-fixed").value, 2, "Fixed cash"),
        perHaCentavos: parseFixed(byId("p-perha").value, 2, "Cash per hectare"),
        maxCentavos: parseFixed(byId("p-maxcash").value, 2, "Cash cap"),
        claimsPerSeason: intVal("p-perseason")
      };
    } catch (e) { flash(e.message, "bad"); return; }
    api("PUT", "api/program", body).then(function (saved) {
      flash("Saved " + saved.name + ".", "ok");
      return load().then(function () { editProgram(null); });
    }).catch(function (e) { flash(e.message, "bad"); });
  });
  byId("program-new").addEventListener("click", function () { editProgram(null); });
  byId("program-delete").addEventListener("click", function () {
    if (!editingProgram || !window.confirm("Delete this programme?")) return;
    api("DELETE", "api/program?id=" + encodeURIComponent(editingProgram)).then(function () {
      flash("Programme deleted.", "ok"); return load().then(function () { editProgram(null); });
    }).catch(function (e) { flash(e.message, "bad"); });
  });

  /* ---------- claims ---------- */

  function drawClaims() {
    var tbody = document.querySelector("#claim-table tbody"); clear(tbody);
    state.claims.slice().reverse().forEach(function (c) {
      var tr = el("tr");
      tr.appendChild(td(c.season));
      tr.appendChild(td(memberName(c.memberId)));
      tr.appendChild(td(programName(c.programId)));
      tr.appendChild(td(c.status));
      tr.appendChild(td(c.date || "—"));
      tr.appendChild(td(c.units, "num"));
      tr.appendChild(td(peso(c.amountCentavos), "num"));
      tr.appendChild(td(c.reference || "—", "mono"));
      var acts = td(null, "acts");
      var edit = el("button", null, "Edit"); edit.type = "button";
      edit.addEventListener("click", function () { editClaim(c); });
      var del = el("button", "danger", "Delete"); del.type = "button";
      del.addEventListener("click", function () {
        if (!window.confirm("Delete this claim record? Set it to cancelled instead to keep a trail.")) return;
        api("DELETE", "api/claim?id=" + encodeURIComponent(c.id)).then(function () { flash("Claim deleted.", "ok"); return load(); })
          .catch(function (e) { flash(e.message, "bad"); });
      });
      acts.appendChild(edit); acts.appendChild(document.createTextNode(" ")); acts.appendChild(del);
      tr.appendChild(acts);
      tbody.appendChild(tr);
    });
  }

  function resetClaimForm() { editClaim(null); }
  function editClaim(c) {
    editingClaim = c ? c.id : null;
    byId("claim-form-title").textContent = c ? "Edit claim " + c.id : "Record a claim";
    if (c) { byId("c-member").value = c.memberId; byId("c-program").value = c.programId; }
    byId("c-season").value = c ? c.season : byId("board-season").value;
    byId("c-status").value = c ? c.status : "listed";
    byId("c-date").value = c ? c.date : "";
    byId("c-ref").value = c ? c.reference : "";
    byId("c-units").value = c ? c.units : 0;
    byId("c-amount").value = formatFixed(c ? c.amountCentavos : 0, 2, true);
    byId("c-note").value = c ? c.note : "";
  }

  byId("claim-form").addEventListener("submit", function (ev) {
    ev.preventDefault();
    var body;
    try {
      body = {
        id: editingClaim || "", memberId: byId("c-member").value, programId: byId("c-program").value,
        season: byId("c-season").value, status: byId("c-status").value, date: byId("c-date").value,
        units: intVal("c-units"), amountCentavos: parseFixed(byId("c-amount").value, 2, "Amount"),
        reference: byId("c-ref").value, note: byId("c-note").value
      };
    } catch (e) { flash(e.message, "bad"); return; }
    api("PUT", "api/claim", body).then(function () {
      flash("Claim saved for " + memberName(body.memberId) + ".", "ok");
      return load().then(resetClaimForm);
    }).catch(function (e) { flash(e.message, "bad"); });
  });
  byId("claim-new").addEventListener("click", resetClaimForm);

  /* ---------- data ---------- */

  byId("coop-save").addEventListener("click", function () {
    api("PUT", "api/coop", { coop: byId("coop-name").value }).then(function () { flash("Saved.", "ok"); })
      .catch(function (e) { flash(e.message, "bad"); });
  });
  byId("import-go").addEventListener("click", function () {
    var file = byId("import-file").files[0];
    if (!file) { flash("Choose a CSV file first.", "bad"); return; }
    file.text().then(function (text) { return api("POST", "api/members.csv", undefined, text); }).then(function (r) {
      flash("Imported " + r.rows + " rows: " + r.added + " members added, " + r.updated + " updated.", "ok");
      return load();
    }).catch(function (e) { flash(e.message, "bad"); });
  });

  load().then(function () { editMember(null); editProgram(null); resetClaimForm(); loadBoard(); });
})();
