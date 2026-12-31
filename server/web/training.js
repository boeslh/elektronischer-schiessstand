// training.js – Anzeige eines Trainingswettkampfs mit virtuellen Gegnern
// (server/training.go, GET /api/trainings/{id}/live): Rangliste und je
// Teilnehmer eine Scheibe mit den Treffern. Genutzt von der Live-Ansicht
// (training-live.html) und verkleinert von der Anzeige am Stand
// (standpc/web/training-brett.html, Option kompakt: nur die Gegner).
const TrainingAnzeige = (() => {
  const CSS = `
  .tr-wrap{font-family:system-ui,sans-serif;color:#e8e8e8;padding:10px 12px;box-sizing:border-box;height:100%;display:flex;flex-direction:column;gap:8px;overflow:hidden}
  .tr-kopf{display:flex;align-items:baseline;gap:10px;flex-wrap:wrap}
  .tr-kopf b{font-size:1.15em}.tr-kopf span{color:#9aa4b1;font-size:.85em}
  .tr-mann{display:flex;gap:8px;align-items:stretch}
  .tr-mann div{flex:1;background:#17202b;border:1px solid #2c3846;border-radius:8px;padding:6px 10px;text-align:center}
  .tr-mann .w{font-size:1.6em;font-weight:700}.tr-mann .n{font-size:.85em;color:#9aa4b1}
  .tr-mann .vorn{border-color:#4caf50}
  .tr-tab{width:100%;border-collapse:collapse;font-size:.95em}
  .tr-tab td,.tr-tab th{padding:3px 6px;border-bottom:1px solid #26313d;text-align:left;white-space:nowrap}
  .tr-tab th{color:#9aa4b1;font-weight:500;font-size:.8em}
  .tr-tab .z{text-align:right;font-variant-numeric:tabular-nums}
  .tr-tab tr.hier td{background:#1f3a24;font-weight:600}
  .tr-tab tr.virt td.nm::before{content:"🤖 ";font-size:.85em}
  .tr-tab .dim{color:#7d8794}
  .tr-grid{display:grid;gap:8px;flex:1;min-height:0;grid-template-columns:repeat(auto-fill,minmax(var(--tr-min,170px),1fr));align-content:start;overflow:hidden}
  .tr-sch{background:#17202b;border:1px solid #2c3846;border-radius:8px;padding:6px;display:flex;flex-direction:column;align-items:center;min-height:0}
  .tr-sch.hier{border-color:#4caf50}
  .tr-sch svg{width:100%;height:auto;max-height:calc(100% - 2.6em);aspect-ratio:1}
  .tr-sch .cap{font-size:.85em;margin-top:3px;text-align:center;line-height:1.25}
  .tr-sch .cap b{font-size:1.1em}
  .tr-leer{color:#9aa4b1;padding:20px;text-align:center}`;
  let cssDa = false;
  const esc = t => String(t == null ? '' : t).replace(/[&<>"]/g, c => ({'&':'&amp;','<':'&lt;','>':'&gt;','"':'&quot;'}[c]));
  const zahl = (v, zehntel) => v == null ? '–' : (zehntel ? Number(v).toFixed(1).replace('.', ',') : String(Math.round(v)));
  const wert = (t, d) => d.zehntel ? t.zehntel : t.ringe;

  function scheibe(geo, treffer) {
    const KAL = 4.5;
    if (!geo || !geo.rings || !geo.rings.length) {
      return '<svg viewBox="-1 -1 2 2"><text x="0" y="0.1" fill="#9aa4b1" font-size="0.25" text-anchor="middle">keine Scheibe</text></svg>';
    }
    const ringe = geo.rings.slice().sort((a, b) => b.d - a.d);
    const aussen = ringe[0].d / 2;
    const spiegel = ringe.filter(r => r.filled).reduce((m, r) => Math.max(m, r.d / 2), 0);
    let maxHit = 0;
    treffer.forEach(([x, y]) => { maxHit = Math.max(maxHit, Math.hypot(x, y) + KAL / 2); });
    const R = Math.min(aussen * 1.04, Math.max((spiegel || aussen) * 1.08, maxHit * 1.08));
    let s = `<svg viewBox="${-R} ${-R} ${2 * R} ${2 * R}"><rect x="${-R}" y="${-R}" width="${2 * R}" height="${2 * R}" fill="#efeadb"/>`;
    const lw = R / 160;
    ringe.forEach(r => {
      s += `<circle r="${r.d / 2}" fill="${r.filled ? '#1b1b1b' : '#efeadb'}" stroke="${r.filled ? '#cfcfcf' : '#333'}" stroke-width="${lw}"/>`;
    });
    if (geo.inner10_d) s += `<circle r="${geo.inner10_d / 2}" fill="none" stroke="#cfcfcf" stroke-width="${lw}" ${geo.inner10_dashed ? `stroke-dasharray="${lw * 4} ${lw * 3}"` : ''}/>`;
    treffer.forEach(([x, y], i) => {
      const letzt = i === treffer.length - 1;
      s += `<circle cx="${x}" cy="${-y}" r="${KAL / 2}" fill="${letzt ? '#e04040' : '#4ab8ff'}" fill-opacity="${letzt ? 1 : 0.85}" stroke="#fff" stroke-width="${KAL * 0.05}"/>`;
    });
    return s + '</svg>';
  }

  function render(el, d, opt) {
    const tn = d.teilnehmer || [];
    if (!tn.length) { el.innerHTML = '<div class="tr-wrap"><div class="tr-leer">Noch keine Teilnehmer.</div></div>'; return; }
    const rang = tn.slice().sort((a, b) => (a.platz || 999) - (b.platz || 999));
    let h = `<div class="tr-wrap">`;
    if (!opt.kompakt) h += `<div class="tr-kopf"><b>${esc(d.name)}</b><span>${esc(d.disziplin)} · Trainingswettkampf</span></div>`;
    const m = d.mannschaften || [];
    if (m.length === 2) {
      const pkt = d.modus === 'paarung';
      const a = pkt ? m[0].punkte : m[0].wert, b = pkt ? m[1].punkte : m[1].wert;
      h += '<div class="tr-mann">' + m.map((x, i) => `<div class="${(i ? b > a : a > b) ? 'vorn' : ''}">
        <div class="n">${x.virtuell ? '🤖 ' : ''}${esc(x.name)}</div>
        <div class="w">${pkt ? x.punkte + ' <span style="font-size:.5em;color:#9aa4b1">Pkt · ' + zahl(x.wert, d.zehntel) + '</span>' : zahl(x.wert, d.zehntel)}</div></div>`).join('') + '</div>';
    }
    const zeilen = opt.kompakt ? rang.slice(0, 8) : rang;
    h += `<table class="tr-tab"><tr><th>Pl.</th><th>Name</th>${m.length ? '<th>Paar</th>' : ''}<th class="z">Schuss</th><th class="z">Ergebnis</th><th class="z">Letzter</th></tr>`;
    zeilen.forEach(t => {
      h += `<tr class="${t.hier ? 'hier' : ''} ${t.virtuell ? 'virt' : ''}"><td>${t.platz || '–'}</td>
        <td class="nm">${esc(t.name)}${t.hier ? ' (du)' : ''}${!t.virtuell && t.lane_no && !opt.kompakt ? ` <span class="dim">Stand ${t.lane_no}</span>` : ''}</td>
        ${m.length ? `<td class="dim">${t.pair_no || ''}${t.team === 'gast' ? ' G' : t.team === 'heim' ? ' H' : ''}</td>` : ''}
        <td class="z dim">${t.schuesse}/${d.soll}</td><td class="z">${t.schuesse ? zahl(wert(t, d), d.zehntel) : '–'}</td>
        <td class="z dim">${t.letzter != null ? zahl(t.letzter, d.zehntel) : ''}</td></tr>`;
    });
    h += '</table>';
    let karten = opt.kompakt ? rang.filter(t => t.virtuell) : rang;
    if (opt.kompakt) {
      // Paarung: eigener Gegner zuerst
      const ich = tn.find(t => t.hier);
      if (ich && ich.pair_no) karten = karten.slice().sort((a, b) => (b.pair_no === ich.pair_no) - (a.pair_no === ich.pair_no));
      karten = karten.slice(0, opt.maxScheiben || 6);
    }
    if (karten.length && d.scheibe) {
      h += `<div class="tr-grid" style="--tr-min:${opt.kompakt ? 120 : 190}px">` + karten.map(t => `<div class="tr-sch ${t.hier ? 'hier' : ''}">
        ${scheibe(d.scheibe, t.treffer || [])}
        <div class="cap">${t.virtuell ? '🤖 ' : ''}${esc(t.name)}<br><b>${t.schuesse ? zahl(wert(t, d), d.zehntel) : '–'}</b>
          <span class="dim">· ${t.schuesse}/${d.soll}${t.status === 'fertig' ? ' ✓' : ''}</span></div></div>`).join('') + '</div>';
    }
    el.innerHTML = h + '</div>';
  }

  function starte(el, opt) {
    opt = opt || {};
    if (!cssDa) { const st = document.createElement('style'); st.textContent = CSS; document.head.appendChild(st); cssDa = true; }
    async function poll() {
      try {
        const r = await fetch(opt.url, { cache: 'no-store' });
        if (r.ok) render(el, await r.json(), opt);
        else if (!opt.kompakt) el.innerHTML = `<div class="tr-leer">${esc((await r.text()).trim() || 'Fehler ' + r.status)}</div>`;
      } catch (e) {}
      setTimeout(poll, opt.intervall || 2000);
    }
    poll();
  }
  return { starte, scheibe };
})();
