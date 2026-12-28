/* Supplier Voucher & Service-Confirmation Issuer: the local interface.
 *
 * Every rule lives in the Go package behind /api: numbering, revisions,
 * matching a reply to a revision, bill checks and every total. This file
 * draws the answers. Everything a person typed goes into the page with
 * textContent, never as markup. */
(function () {
  "use strict";

  function el(tag, className, text) {
    var node = document.createElement(tag);
    if (className) node.className = className;
    if (text !== undefined && text !== null) node.textContent = String(text);
    return node;
  }
  function clear(node) { while (node.firstChild) node.removeChild(node.firstChild); }
  function byId(id) { return document.getElementById(id); }
  function append(parent) { for (var i = 1; i < arguments.length; i++) if (arguments[i]) parent.appendChild(arguments[i]); return parent; }

  function flash(message, level) {
    var box = byId("flash");
    box.textContent = message || "";
    if (level) box.setAttribute("data-level", level); else box.removeAttribute("data-level");
    box.hidden = !message;
    if (message) box.scrollIntoView({ block: "nearest" });
  }
  function fail(err) { flash(err && err.message ? err.message : String(err), "bad"); }

  function api(method, path, body) {
    var options = { method: method, headers: {} };
    if (body !== undefined) { options.headers["Content-Type"] = "application/json"; options.body = JSON.stringify(body); }
    return fetch(path, options).then(function (response) {
      return response.json().then(function (payload) {
        if (!response.ok) throw new Error((payload && payload.error) || ("the tool returned " + response.status));
        return payload;
      }, function () { throw new Error("the tool returned " + response.status + " with no readable answer"); });
    });
  }

  /* Money arrives in minor units; printed with its currency, never rounded. */
  function money(minor, currency) {
    var neg = minor < 0, m = Math.abs(minor);
    var whole = String(Math.floor(m / 100)).replace(/\B(?=(\d{3})+(?!\d))/g, ",");
    var frac = String(m % 100); if (frac.length < 2) frac = "0" + frac;
    return (neg ? "-" : "") + currency + " " + whole + "." + frac;
  }
  var MONTHS = ["Jan", "Feb", "Mar", "Apr", "May", "Jun", "Jul", "Aug", "Sep", "Oct", "Nov", "Dec"];
  var DAYS = ["Sun", "Mon", "Tue", "Wed", "Thu", "Fri", "Sat"];
  function utc(iso) { var p = iso.split("-"); return Date.UTC(+p[0], +p[1] - 1, +p[2]); }
  /* The same unambiguous form the voucher uses: "Sat 03 Apr 2027". */
  function longDate(iso) {
    if (!iso) return "";
    var d = new Date(utc(iso));
    var dd = String(d.getUTCDate()); if (dd.length < 2) dd = "0" + dd;
    return DAYS[d.getUTCDay()] + " " + dd + " " + MONTHS[d.getUTCMonth()] + " " + d.getUTCFullYear();
  }
  function when(rev) {
    if (rev.end && rev.end !== rev.start) return longDate(rev.start) + " to " + longDate(rev.end);
    return longDate(rev.start);
  }
  var SERVICE = { hotel: "Hotel", transport: "Transport", activity: "Activity", other: "Other" };

  var state = null;
  var openNumber = "";
  var amending = "";

  function load() {
    return api("GET", "api/state").then(function (s) { state = s; render(); }).catch(fail);
  }

  /* ---------- tabs ---------- */
  var tabs = document.querySelectorAll("[data-tab]");
  function showTab(name) {
    tabs.forEach(function (b) {
      var on = b.getAttribute("data-tab") === name;
      b.setAttribute("aria-pressed", on ? "true" : "false");
      byId("panel-" + b.getAttribute("data-tab")).hidden = !on;
    });
  }
  tabs.forEach(function (b) { b.addEventListener("click", function () { flash(""); showTab(b.getAttribute("data-tab")); }); });

  function voucherByNumber(n) {
    var found = null;
    state.view.vouchers.forEach(function (v) { if (v.number === n) found = v; });
    return found;
  }
  function levelOf(v) {
    var l = "ok";
    v.flags.forEach(function (f) { if (f.level === "bad") l = "bad"; else if (f.level === "warn" && l !== "bad") l = "warn"; });
    if (v.status === "Cancelled" && l === "ok") l = "";
    return l;
  }

  function render() {
    var b = byId("chain-banner");
    b.hidden = state.chain.ok;
    b.textContent = state.chain.ok ? "" : "The register does not verify: " + state.chain.problem + ". Nothing new can be recorded until your backup copy of the data file is put back.";
    renderAttention();
    renderSupplierSelects();
    renderVouchers();
    renderBills();
    renderSuppliers();
    renderSettings();
  }

  /* ---------- attention ---------- */
  function totalsStrip(container) {
    clear(container);
    if (!state.view.totals.length) {
      container.appendChild(el("p", "empty", "No supplier bills recorded and no used vouchers awaiting a bill. That is not the same as nothing being owed: a bill you have not entered is not counted."));
      return;
    }
    state.view.totals.forEach(function (t) {
      var row = el("div", "counts");
      [["Billed to you", t.billedMinor, ""], ["Paid", t.paidMinor, ""], ["Still to pay", t.outstandingMinor, t.outstandingMinor > 0 ? "amber" : ""],
        ["Not on any voucher", t.unmappedMinor, t.unmappedMinor > 0 ? "red" : ""], ["Used, bill not yet in", t.accruedMinor, ""]].forEach(function (c) {
        append(row, append(el("div", "c " + c[2]), el("div", "n", money(c[1], t.currency)), el("div", "l", c[0])));
      });
      container.appendChild(row);
      if (t.unpriced) container.appendChild(el("p", "hint", t.unpriced + " used voucher(s) awaiting a bill have no agreed amount, so the expected total above leaves them out."));
    });
  }

  function renderAttention() {
    byId("as-of").textContent = "As of " + longDate(state.today) + ", from " + state.view.vouchers.length + " voucher(s) and " + state.view.invoices.length + " bill(s) recorded here.";
    totalsStrip(byId("totals"));
    var list = byId("attention-list");
    clear(list);
    if (!state.settings.operatorName || !state.suppliers.length) {
      var li = el("li", "");
      append(li, el("span", "txt", "To start: put your business name under Settings & data, and add a supplier under Suppliers."));
      list.appendChild(li);
    }
    if (!state.attention.length) {
      list.appendChild(el("li", "empty", state.view.vouchers.length ? "Nothing flagged in what is recorded here." : "No vouchers recorded yet."));
      return;
    }
    state.attention.forEach(function (it) {
      var li = el("li", it.level);
      append(li, el("span", "ref", it.ref), document.createTextNode(" "), el("span", "what", it.what),
        el("span", "txt", it.text));
      var btn = el("button", "small", "Open");
      btn.type = "button";
      btn.addEventListener("click", function () {
        if (/^B-/.test(it.ref)) { showTab("bills"); var c = byId("bill-" + it.ref); if (c) c.scrollIntoView(); }
        else openVoucher(it.ref);
      });
      li.appendChild(btn);
      list.appendChild(li);
    });
  }

  /* ---------- issue / amend ---------- */
  function renderSupplierSelects() {
    [["v-supplier", "Choose a supplier"], ["b-supplier", "Choose the supplier who billed you"]].forEach(function (pair) {
      var sel = byId(pair[0]), keep = sel.value;
      clear(sel);
      var o = el("option", "", pair[1]); o.value = ""; sel.appendChild(o);
      state.suppliers.forEach(function (s) {
        var opt = el("option", "", s.name + (s.city ? ", " + s.city : "") + " (" + s.id + ")");
        opt.value = s.id; sel.appendChild(opt);
      });
      sel.value = keep;
      if (sel.value !== keep) sel.value = "";
    });
  }

  var svcFields = { hotel: ["v-roomtype", "v-rooms", "v-meal"], transport: ["v-vehicle", "v-ptime", "v-pickup", "v-drop"], activity: ["v-activity", "v-atime"], other: [] };
  function applyService(clearOthers) {
    var svc = byId("v-service").value;
    document.querySelectorAll(".svc").forEach(function (box) {
      var on = box.getAttribute("data-svc") === svc;
      box.hidden = !on;
    });
    if (clearOthers) {
      /* A room type typed for a hotel must not ride along on a transport voucher. */
      Object.keys(svcFields).forEach(function (k) { if (k !== svc) svcFields[k].forEach(function (id) { byId(id).value = ""; }); });
    }
    var labels = { hotel: ["Check-in", "Check-out"], transport: ["Date", "Last day, if more than one"], activity: ["Date", ""], other: ["Date", "Last day, if more than one"] }[svc];
    byId("v-start-label").textContent = labels[0];
    byId("v-end-label").textContent = labels[1];
    byId("f-end").hidden = svc === "activity";
    if (svc === "activity") byId("v-end").value = "";
    byId("v-details-label").firstChild.textContent = svc === "other" ? "What the service is " : "Details ";
    nightsHint();
  }
  function nightsHint() {
    var s = byId("v-start").value, e = byId("v-end").value, svc = byId("v-service").value, out = "";
    if (s) {
      out = longDate(s);
      if (e) {
        var n = Math.round((utc(e) - utc(s)) / 86400000);
        out += " to " + longDate(e);
        if (svc === "hotel") out += n > 0 ? " · " + n + (n === 1 ? " night" : " nights") : " · check-out must be after check-in";
        else if (n < 0) out += " · ends before it starts";
      }
    }
    byId("v-nights").textContent = out;
  }
  byId("v-service").addEventListener("change", function () { applyService(true); });
  byId("v-start").addEventListener("input", nightsHint);
  byId("v-end").addEventListener("input", nightsHint);

  function int(id) { var v = byId(id).value.trim(); return v === "" ? 0 : parseInt(v, 10) || 0; }
  function voucherInput() {
    return {
      supplierId: byId("v-supplier").value, service: byId("v-service").value, bookingRef: byId("v-ref").value,
      leadGuest: byId("v-lead").value, guests: byId("v-guests").value, adults: int("v-adults"), children: int("v-children"),
      start: byId("v-start").value, end: byId("v-end").value, roomType: byId("v-roomtype").value, rooms: int("v-rooms"),
      mealPlan: byId("v-meal").value, vehicle: byId("v-vehicle").value, pickup: byId("v-pickup").value, pickupTime: byId("v-ptime").value,
      drop: byId("v-drop").value, activityName: byId("v-activity").value, activityTime: byId("v-atime").value, details: byId("v-details").value,
      inclusions: byId("v-incl").value, billing: byId("v-billing").value, billingNote: byId("v-billnote").value,
      currency: byId("v-currency").value, agreed: byId("v-agreed").value, showAmount: byId("v-show").checked, reason: byId("v-reason").value
    };
  }
  function resetVoucherForm() {
    byId("voucher-form").reset();
    amending = "";
    byId("v-supplier").disabled = false;
    byId("issue-title").textContent = "Issue a voucher";
    byId("v-submit").textContent = "Issue the voucher";
    byId("amend-note").hidden = true;
    byId("f-reason").hidden = true;
    byId("v-adults").value = "";
    byId("v-currency").value = (state && state.settings.defaultCurrency) || "INR";
    applyService(false);
  }
  byId("v-reset").addEventListener("click", function () { resetVoucherForm(); flash(""); });

  function startAmend(v) {
    var r = v.latest;
    resetVoucherForm();
    amending = v.number;
    var set = { "v-supplier": r.supplier.id, "v-service": r.service, "v-ref": r.bookingRef, "v-lead": r.leadGuest, "v-guests": (r.guests || []).join("\n"),
      "v-adults": r.adults, "v-children": r.children || "", "v-start": r.start, "v-end": r.end, "v-roomtype": r.roomType || "", "v-rooms": r.rooms || "",
      "v-meal": r.mealPlan || "", "v-vehicle": r.vehicle || "", "v-pickup": r.pickup || "", "v-ptime": r.pickupTime || "", "v-drop": r.drop || "",
      "v-activity": r.activityName || "", "v-atime": r.activityTime || "", "v-details": r.details || "", "v-incl": (r.inclusions || []).join("\n"),
      "v-billing": r.billing, "v-billnote": r.billingNote, "v-currency": r.currency, "v-agreed": r.agreedMinor ? money(r.agreedMinor, "").trim().replace(/,/g, "") : "" };
    Object.keys(set).forEach(function (id) { byId(id).value = set[id]; });
    if (r.service === "activity") byId("v-end").value = "";
    byId("v-show").checked = r.showAmount;
    byId("v-supplier").disabled = true;
    byId("issue-title").textContent = "Amend " + v.number + ": revision " + r.rev + " becomes revision " + (r.rev + 1);
    byId("v-submit").textContent = "Issue revision " + (r.rev + 1);
    var note = byId("amend-note");
    note.hidden = false;
    note.textContent = "Revision " + r.rev + " stays in the register, marked superseded. The new revision gets a new check code; until you mark it sent, the voucher shows red. A voucher cannot move to another supplier: cancel it and issue a new one instead.";
    byId("f-reason").hidden = false;
    applyService(false);
    showTab("issue");
  }

  byId("voucher-form").addEventListener("submit", function (ev) {
    ev.preventDefault();
    var input = voucherInput();
    var req = amending ? api("POST", "api/voucher/amend", { number: amending, voucher: input }) : api("POST", "api/voucher", input);
    var wasAmend = !!amending;
    req.then(function (res) {
      var rv = wasAmend ? res.result : res;
      var warn = wasAmend ? (res.warnings || []) : [];
      resetVoucherForm();
      return load().then(function () {
        openVoucher(rv.number);
        flash("Voucher " + rv.number + " revision " + rv.rev + (wasAmend ? " (amendment)" : "") + " recorded. It is prepared, not sent: send it from here, then mark it sent." + (warn.length ? "\n" + warn.join("\n") : ""), warn.length ? "warn" : "ok");
      });
    }).catch(fail);
  });

  /* ---------- vouchers ---------- */
  function chipClass(v) { var l = levelOf(v); return "chip " + l; }
  function renderVouchers() {
    var list = byId("voucher-list");
    clear(list);
    var filter = byId("vl-filter").value, q = byId("vl-search").value.trim().toLowerCase();
    var shown = state.view.vouchers.slice().reverse().filter(function (v) {
      if (filter === "open" && (v.cancelled || v.redemption)) return v.flags.some(function (f) { return f.level !== "info"; });
      if (filter === "flagged" && !v.flags.some(function (f) { return f.level !== "info"; })) return false;
      if (!q) return true;
      var hay = [v.number, v.latest.leadGuest, v.latest.supplier.name, (v.latest.guests || []).join(" ")].join(" ").toLowerCase();
      return hay.indexOf(q) >= 0;
    });
    if (!shown.length) list.appendChild(el("p", "empty", state.view.vouchers.length ? "No voucher matches." : "No vouchers recorded yet."));
    shown.forEach(function (v) {
      var r = v.latest, card = el("div", "vcard");
      append(card, append(el("div", "top"), el("span", "num", v.number + " · rev " + r.rev), el("span", chipClass(v), v.status)));
      card.appendChild(el("p", "meta", SERVICE[r.service] + " · " + r.supplier.name + " · " + r.leadGuest + " · " + when(r)));
      if (v.flags.length) {
        var ul = el("ul", "flags");
        v.flags.forEach(function (f) { ul.appendChild(el("li", f.level, f.text)); });
        card.appendChild(ul);
      }
      var acts = el("div", "acts"), open = el("button", "small", "Open, send or record");
      open.type = "button";
      open.addEventListener("click", function () { openVoucher(v.number); });
      card.appendChild(append(acts, open));
      list.appendChild(card);
    });
    if (openNumber) drawDetail();
  }
  byId("vl-filter").addEventListener("change", renderVouchers);
  byId("vl-search").addEventListener("input", renderVouchers);

  function openVoucher(number) {
    openNumber = number;
    showTab("vouchers");
    drawDetail();
    byId("voucher-detail").scrollIntoView({ block: "start" });
  }

  function labelled(labelText, control) {
    var f = el("div", "field"), id = "x-" + Math.random().toString(36).slice(2);
    control.id = id;
    var l = el("label", "", labelText); l.htmlFor = id;
    var wrap = control.tagName === "SELECT" ? control : append(el("div", "inp"), control);
    return append(f, l, wrap);
  }
  function selectOf(options) {
    var s = document.createElement("select");
    options.forEach(function (o) { var opt = el("option", "", o[1]); opt.value = o[0]; s.appendChild(opt); });
    return s;
  }
  function textInput(max, type) { var i = document.createElement("input"); i.type = type || "text"; if (max) i.maxLength = max; return i; }
  function button(text, cls, fn) { var b = el("button", cls || "small", text); b.type = "button"; b.addEventListener("click", fn); return b; }

  function previewNode(msg) {
    var box = el("div", "preview");
    msg.lines.forEach(function (l) {
      if (l.bold) box.appendChild(el("p", l.value.indexOf("***") === 0 ? "ph stamp" : "ph", l.value));
      else if (l.label) { var d = el("dl", "pl"); append(d, el("dt", "", l.label), el("dd", "", l.value)); box.appendChild(d); }
      else box.appendChild(el("p", "pp", l.value));
    });
    return box;
  }

  function drawDetail() {
    var box = byId("voucher-detail");
    clear(box);
    var v = voucherByNumber(openNumber);
    if (!v) return;
    var r = v.latest, d = el("div", "detail");
    append(d, el("h3", "", v.number + " · " + SERVICE[r.service] + " · " + r.supplier.name),
      append(el("div", "top"), el("span", chipClass(v), v.status)),
      el("p", "meta", r.leadGuest + " · " + when(r) + (r.agreedMinor ? " · agreed " + money(r.agreedMinor, r.currency) : " · no agreed amount recorded")));
    if (v.flags.length) {
      var ul = el("ul", "flags");
      v.flags.forEach(function (f) { ul.appendChild(el("li", f.level, f.text)); });
      d.appendChild(ul);
    }
    var holder = el("div", "");
    d.appendChild(holder);
    box.appendChild(d);

    api("GET", "api/voucher/message?number=" + encodeURIComponent(v.number)).then(function (msg) {
      holder.appendChild(el("p", "hint", msg.cancel ? "Cancellation notice to send to the supplier:" : "Revision " + r.rev + " as the supplier will see it:"));
      holder.appendChild(previewNode(msg));
      var acts = el("div", "acts");
      if (msg.link) {
        var a = el("a", "small", "Open WhatsApp with this message");
        a.href = msg.link; a.target = "_blank"; a.rel = "noopener noreferrer";
        acts.appendChild(a);
      }
      acts.appendChild(button("Copy the message", "small", function () {
        var done = function () { flash("Message copied. It is not sent until you send it and mark it sent here.", "ok"); };
        if (navigator.clipboard && navigator.clipboard.writeText) navigator.clipboard.writeText(msg.text).then(done, function () { fail(new Error("The browser would not copy; select the text in the preview instead.")); });
        else fail(new Error("This browser cannot copy from here; select the text in the preview instead."));
      }));
      var pdf = el("a", "small", "Download PDF");
      pdf.href = "api/voucher/pdf?number=" + encodeURIComponent(v.number);
      pdf.addEventListener("click", function (ev) {
        // Fetch first, so a PDF the fonts cannot draw says why instead of saving an error page.
        ev.preventDefault();
        fetch(pdf.href).then(function (res) {
          if (!res.ok) return res.json().then(function (p) { throw new Error(p.error); });
          return res.blob().then(function (blob) {
            var url = URL.createObjectURL(blob), link = document.createElement("a");
            link.href = url; link.download = (res.headers.get("Content-Disposition") || "").replace(/.*filename="([^"]+)".*/, "$1") || "voucher.pdf";
            document.body.appendChild(link); link.click(); link.remove();
            setTimeout(function () { URL.revokeObjectURL(url); }, 1000);
          });
        }).catch(fail);
      });
      acts.appendChild(pdf);
      acts.appendChild(button("Print or save as PDF from the browser", "small", function () {
        var pa = byId("print-area"); clear(pa); pa.appendChild(previewNode(msg)); window.print();
      }));
      holder.appendChild(acts);
      if (!msg.link) holder.appendChild(el("p", "hint", msg.phone ? "" : "This supplier has no WhatsApp number on the Suppliers tab, so there is no WhatsApp link. Copy the message or send the PDF instead."));
      else holder.appendChild(el("p", "hint", "Opening WhatsApp puts the message in front of you, to " + "+" + msg.phone + ". It is not sent until you press send there, and this tool does not know whether you did."));

      // Mark sent
      var canSend = !v.redemption && (!v.cancelled || !v.cancelSent);
      if (canSend) {
        var f = el("div", "inline-form"), ch = selectOf([["whatsapp", "WhatsApp"], ["email", "Email"], ["printed", "Printed copy handed over"], ["other", "Other"]]);
        var label = v.cancelled ? "I have sent the cancellation notice" : "I have sent revision " + r.rev;
        append(f, el("p", "hint", v.cancelled ? "Record that you sent the cancellation notice." : (v.sentRevs.indexOf(r.rev) >= 0 ? "Revision " + r.rev + " is already marked sent. Mark it again only if you sent it again another way." : "Revision " + r.rev + " is prepared, not marked sent.")),
          append(el("div", "row2"), labelled("How you sent it", ch), el("div", "")),
          append(el("div", "btnrow"), button(label, "btn ghost", function () {
            api("POST", "api/voucher/sent", { number: v.number, rev: r.rev, cancellation: !!v.cancelled, channel: ch.value }).then(function () { return load(); }).then(function () { flash("Recorded as sent by you.", "ok"); }).catch(fail);
          })));
        holder.appendChild(f);
      }

      // Revisions
      var revs = el("ul", "revs");
      v.revisions.forEach(function (x) {
        var li = el("li", "", "Revision " + x.rev + " · code " + x.code + " · issued " + longDate(x.issuedOn) + (x.reason ? " · " + x.reason : "") +
          (v.sentRevs.indexOf(x.rev) >= 0 ? " · marked sent" : " · not marked sent") +
          (v.confirmed[x.rev] ? " · confirmed (" + (v.confirmed[x.rev].supplierRef || v.confirmed[x.rev].confirmedBy) + ")" : "") +
          (x.rev < r.rev ? " · superseded" : "") + " ");
        var a = el("a", "", "PDF"); a.href = "api/voucher/pdf?number=" + encodeURIComponent(v.number) + "&rev=" + x.rev;
        li.appendChild(a);
        revs.appendChild(li);
      });
      holder.appendChild(el("h3", "sub", "Revisions"));
      holder.appendChild(revs);
      if (v.redemption) {
        var rd = v.redemption;
        holder.appendChild(el("p", "meta", "Supplier reports " + (rd.outcome === "used" ? "used" : "a no-show") + " on " + longDate(rd.on) + ", against revision " + rd.rev + ", by " + rd.via.replace("-", " ") + (rd.codeMatched ? ", with the check code" : ", without the check code") + (rd.note ? ". " + rd.note : "")));
      }
      if (v.bills.length) {
        holder.appendChild(el("h3", "sub", "Bills against it"));
        var bl = el("ul", "revs");
        v.bills.forEach(function (b) { bl.appendChild(el("li", "", b.invoiceId + " · bill " + b.invoiceNo + " · " + money(b.amountMinor, r.currency))); });
        holder.appendChild(bl);
      }

      var more = el("div", "acts");
      if (!v.cancelled && !v.redemption) {
        more.appendChild(button("Amend", "small", function () { startAmend(v); }));
        more.appendChild(button("Record a supplier reply", "small", function () { byId("r-number").value = v.number; showTab("replies"); }));
      }
      holder.appendChild(more);
      if (!v.cancelled && !v.redemption) {
        var cf = el("div", "inline-form"), reason = textInput(200);
        append(cf, labelled("Cancel this voucher: the reason", reason), append(el("div", "btnrow"), button("Cancel the voucher", "small danger", function () {
          api("POST", "api/voucher/cancel", { number: v.number, reason: reason.value }).then(function (res) {
            return load().then(function () { flash("Cancelled. The number is never reused." + (res.warnings && res.warnings.length ? "\n" + res.warnings.join("\n") : ""), "warn"); });
          }).catch(fail);
        })));
        holder.appendChild(cf);
      }
    }).catch(fail);
  }

  /* ---------- replies ---------- */
  function applyAction() {
    var a = byId("r-action").value;
    document.querySelectorAll(".r-confirm").forEach(function (n) { n.hidden = a !== "confirm"; });
    document.querySelectorAll(".r-redeem").forEach(function (n) { n.hidden = a === "confirm"; });
  }
  byId("r-action").addEventListener("change", applyAction);
  byId("r-parse").addEventListener("click", function () {
    api("POST", "api/reply", { text: byId("r-text").value }).then(function (rp) {
      byId("r-action").value = rp.action === "redeem" ? "used" : rp.action;
      byId("r-number").value = rp.number;
      byId("r-code").value = rp.code;
      byId("r-ref").value = rp.action === "confirm" ? rp.rest : "";
      byId("r-note").value = rp.action !== "confirm" ? rp.rest : "";
      byId("r-on").value = "";
      byId("r-via").value = "whatsapp-reply";
      applyAction();
      flash("Read into the form below. Check it, " + (rp.action === "confirm" ? "" : "give the date the supplier reports, ") + "then record it. Nothing is recorded yet.", "warn");
    }).catch(fail);
  });
  byId("reply-form").addEventListener("submit", function (ev) {
    ev.preventDefault();
    var a = byId("r-action").value, req;
    if (a === "confirm") req = api("POST", "api/voucher/confirm", { number: byId("r-number").value, code: byId("r-code").value, supplierRef: byId("r-ref").value, confirmedBy: byId("r-by").value });
    else req = api("POST", "api/voucher/redeem", { number: byId("r-number").value, code: byId("r-code").value, outcome: a, on: byId("r-on").value, via: byId("r-via").value, note: byId("r-note").value });
    req.then(function (res) {
      byId("reply-form").reset(); byId("r-text").value = ""; applyAction();
      return load().then(function () {
        openVoucher(res.number);
        flash("Recorded against " + res.number + " revision " + res.rev + (a !== "confirm" && !res.codeMatched ? ", matched by number only (no check code)." : "."), "ok");
      });
    }).catch(fail);
  });

  /* ---------- bills ---------- */
  function addBillLine() {
    var sup = byId("b-supplier").value, row = el("div", "bline");
    var opts = [["", sup ? "Choose a voucher" : "Choose the supplier first"]];
    state.view.vouchers.forEach(function (v) {
      if (v.latest.supplier.id === sup) opts.push([v.number, v.number + " · " + v.latest.leadGuest + " · " + longDate(v.latest.start) + " · " + v.status]);
    });
    var sel = selectOf(opts), amt = textInput(20);
    amt.inputMode = "decimal"; amt.className = "b-amt"; sel.className = "b-vou";
    append(row, labelled("Voucher", sel), labelled("Amount for it", amt), button("Remove", "small", function () { row.remove(); }));
    byId("b-lines").appendChild(row);
  }
  byId("b-addline").addEventListener("click", addBillLine);
  /* Lines chosen for one supplier must not survive a change of supplier. */
  byId("b-supplier").addEventListener("change", function () { clear(byId("b-lines")); addBillLine(); });
  byId("bill-form").addEventListener("submit", function (ev) {
    ev.preventDefault();
    var lines = [];
    byId("b-lines").querySelectorAll(".bline").forEach(function (row) {
      var n = row.querySelector(".b-vou").value, a = row.querySelector(".b-amt").value;
      if (n || a.trim()) lines.push({ number: n, amount: a });
    });
    api("POST", "api/bill", { supplierId: byId("b-supplier").value, invoiceNo: byId("b-no").value, date: byId("b-date").value, currency: byId("b-currency").value, total: byId("b-total").value, lines: lines, note: byId("b-note").value })
      .then(function (inv) {
        byId("bill-form").reset(); clear(byId("b-lines")); addBillLine();
        return load().then(function () { flash("Bill " + inv.id + " recorded. Check the flags on it below.", "ok"); var c = byId("bill-" + inv.id); if (c) c.scrollIntoView(); });
      }).catch(fail);
  });

  function renderBills() {
    totalsStrip(byId("bill-totals"));
    if (!byId("b-lines").children.length) addBillLine();
    var list = byId("bill-list");
    clear(list);
    if (!state.view.invoices.length) list.appendChild(el("p", "empty", "No bills recorded yet."));
    state.view.invoices.slice().reverse().forEach(function (inv) {
      var c = el("div", "bcard" + (inv.voided ? " void" : "")), cur = inv.currency;
      c.id = "bill-" + inv.id;
      append(c, append(el("div", "top"), el("span", "num", inv.id + " · " + inv.supplier + " bill " + inv.invoiceNo), document.createTextNode(" "), el("span", inv.voided ? "chip" : (inv.outstandingMinor > 0 ? "chip warn" : "chip ok"), inv.voided ? "Voided" : (inv.outstandingMinor > 0 ? "To pay" : "Paid in full"))));
      var dl = el("dl", "");
      [["Bill date", longDate(inv.date)], ["Total", money(inv.totalMinor, cur)], ["On vouchers", money(inv.allocatedMinor, cur)], ["Not on any voucher", money(inv.unmappedMinor, cur)], ["Paid", money(inv.paidMinor, cur)], ["Still to pay", money(inv.outstandingMinor, cur)]]
        .forEach(function (p) { append(dl, append(el("div", ""), el("dt", "", p[0]), el("dd", "", p[1]))); });
      c.appendChild(dl);
      var ul = el("ul", "");
      inv.lines.forEach(function (l) {
        var v = voucherByNumber(l.number), bad = v && v.flags.some(function (f) { return f.level === "bad" && /billed|over/.test(f.code); });
        ul.appendChild(el("li", bad ? "bad" : "", l.number + ": " + money(l.amountMinor, cur) + (v ? " · voucher " + v.status.toLowerCase() + (v.latest.agreedMinor ? ", agreed " + money(v.latest.agreedMinor, cur) : ", no agreed amount") : "")));
      });
      inv.flags.forEach(function (f) { ul.appendChild(el("li", f.level === "bad" ? "bad" : "", f.text)); });
      inv.payments.forEach(function (p) {
        var li = el("li", p.reversed ? "rev" : "", p.id + " · paid " + money(p.amountMinor, cur) + " on " + longDate(p.on) + (p.ref ? " · " + p.ref : "") + (p.reversed ? " · reversed: " + p.reversed.reason : ""));
        if (!p.reversed) {
          li.appendChild(document.createTextNode(" "));
          li.appendChild(button("Reverse", "small", function () {
            var why = window.prompt("Why is payment " + p.id + " being reversed?");
            if (why === null) return;
            api("POST", "api/payment/reverse", { id: p.id, reason: why }).then(load).catch(fail);
          }));
        }
        ul.appendChild(li);
      });
      if (inv.note) ul.appendChild(el("li", "", "Note: " + inv.note));
      c.appendChild(ul);
      if (!inv.voided) {
        var f = el("div", "inline-form"), amt = textInput(20), on = textInput(0, "date"), ref = textInput(60);
        amt.inputMode = "decimal"; on.max = state.today;
        append(f, append(el("div", "row3"), labelled("Pay amount", amt), labelled("Paid on", on), labelled("Payment reference", ref)),
          append(el("div", "btnrow"), inv.outstandingMinor > 0 ? button("Record the payment", "small", function () {
            api("POST", "api/payment", { invoiceId: inv.id, amount: amt.value, on: on.value, ref: ref.value }).then(load).then(function () { flash("Payment recorded.", "ok"); }).catch(fail);
          }) : null, button("Void this bill", "small danger", function () {
            var why = window.prompt("Why is bill " + inv.id + " being voided? It stays in the register, struck through.");
            if (why === null) return;
            api("POST", "api/bill/void", { id: inv.id, reason: why }).then(load).catch(fail);
          })));
        c.appendChild(f);
      }
      list.appendChild(c);
    });
  }

  /* ---------- suppliers ---------- */
  function supplierInput() {
    return { id: byId("s-id").value, name: byId("s-name").value, kind: byId("s-kind").value, phone: byId("s-phone").value, city: byId("s-city").value, email: byId("s-email").value, notes: byId("s-notes").value };
  }
  function resetSupplier() { byId("supplier-form").reset(); byId("s-id").value = ""; byId("s-submit").textContent = "Add the supplier"; }
  byId("s-reset").addEventListener("click", resetSupplier);
  byId("supplier-form").addEventListener("submit", function (ev) {
    ev.preventDefault();
    var input = supplierInput();
    var send = function (allow) {
      return api("PUT", "api/supplier", { supplier: input, allowLookalike: allow }).then(function (res) {
        resetSupplier();
        return load().then(function () { flash("Saved " + res.result.name + " as " + res.result.id + "." + (res.warnings && res.warnings.length ? " Look-alikes on the list: " + res.warnings.join(", ") : ""), res.warnings && res.warnings.length ? "warn" : "ok"); });
      });
    };
    send(false).catch(function (err) {
      if (/looks the same as/.test(err.message) && window.confirm(err.message + "\n\nAdd it as a different supplier anyway?")) return send(true).catch(fail);
      fail(err);
    });
  });
  function renderSuppliers() {
    var list = byId("supplier-list");
    clear(list);
    if (!state.suppliers.length) { list.appendChild(el("p", "empty", "No suppliers yet.")); return; }
    state.suppliers.forEach(function (s) {
      var n = state.view.vouchers.filter(function (v) { return v.latest.supplier.id === s.id; }).length;
      var c = el("div", "vcard");
      append(c, append(el("div", "top"), el("span", "num", s.id), el("span", "", s.name)),
        el("p", "meta", SERVICE[s.kind] + (s.city ? " · " + s.city : "") + " · " + (s.phone ? "WhatsApp +" + s.phone : "no WhatsApp number") + " · " + n + " voucher(s)"),
        append(el("div", "acts"), button("Edit", "small", function () {
          byId("s-id").value = s.id; byId("s-name").value = s.name; byId("s-kind").value = s.kind; byId("s-phone").value = s.phone ? "+" + s.phone : "";
          byId("s-city").value = s.city; byId("s-email").value = s.email; byId("s-notes").value = s.notes;
          byId("s-submit").textContent = "Save " + s.id; byId("s-name").focus();
        })));
      list.appendChild(c);
    });
  }

  /* ---------- settings and data ---------- */
  function renderSettings() {
    var s = state.settings;
    if (!byId("panel-data").contains(document.activeElement)) {
      byId("o-name").value = s.operatorName; byId("o-phone").value = s.operatorPhone; byId("o-email").value = s.operatorEmail;
      byId("o-address").value = s.operatorAddress; byId("o-prefix").value = s.prefix; byId("o-currency").value = s.defaultCurrency;
      byId("o-ahead").value = s.confirmAheadDays;
    }
    byId("data-file-full").textContent = state.dataFile;
    var cs = byId("chain-status");
    clear(cs);
    cs.appendChild(el("p", state.chain.ok ? "chip ok" : "chip bad", state.chain.ok ? "Chain verifies: " + state.chain.entries + " entries, none changed since recorded." : "Breaks at entry " + state.chain.breakAt + ": " + state.chain.problem));
    var body = byId("log-body");
    clear(body);
    state.log.forEach(function (row) {
      var tr = el("tr", "");
      [["#", row.seq, ""], ["Recorded", row.recordedAt.replace("T", " ").replace("Z", " UTC"), ""], ["What", row.kind, ""], ["Of", row.ref, ""], ["Hash", row.hash.slice(0, 12), "mono"]].forEach(function (c) {
        var td = el("td", c[2], c[1]); td.setAttribute("data-label", c[0]); tr.appendChild(td);
      });
      body.appendChild(tr);
    });
  }
  byId("o-save").addEventListener("click", function () {
    var ahead = byId("o-ahead").value.trim();
    api("PUT", "api/settings", { operatorName: byId("o-name").value, operatorPhone: byId("o-phone").value, operatorEmail: byId("o-email").value,
      operatorAddress: byId("o-address").value, prefix: byId("o-prefix").value, defaultCurrency: byId("o-currency").value,
      confirmAheadDays: ahead === "" ? -1 : parseInt(ahead, 10) })
      .then(function () { document.activeElement.blur(); return load(); }).then(function () { flash("Settings saved. Vouchers already issued keep the details they were issued with.", "ok"); }).catch(fail);
  });

  applyService(false);
  applyAction();
  load().then(function () { if (state) byId("v-currency").value = state.settings.defaultCurrency; });
})();
