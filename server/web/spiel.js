// ============================================================================
// spiel.js – Anzeige der Spiele (Kachel "Spiele"): Spielbrett, Figuren mit
// Animation, Seitenleiste mit Spielern und letzten Zügen, Siegerehrung;
// außerdem die Wiedergabe eines gespeicherten Spiels.
//
// Wird vom Server (/spiele/anzeige/{id}) und von der preisanzeige
// (Anzeige-Slot Typ "spiel", Kopie preisanzeige/spiel.js) gleich benutzt:
//
//   SpielAnzeige.starte(document.body, {url: '…/anzeige.json', wiedergabe: false})
//
// Die Daten (SpielAnzeige in server/spiele.go) enthalten Spielbrett,
// Spieler, Zustand und alle Züge samt Weg (ergebnis.pfad) - gerechnet wird
// hier nichts, nur gezeichnet und animiert.
// ============================================================================
(function () {
  'use strict';
  const NS = 'http://www.w3.org/2000/svg';
  const el = (tag, attrs, parent) => {
    const e = document.createElementNS(NS, tag);
    for (const k in attrs || {}) e.setAttribute(k, attrs[k]);
    if (parent) parent.appendChild(e);
    return e;
  };
  const esc = s => String(s == null ? '' : s).replace(/[&<>"]/g, c => ({'&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;'}[c]));
  const sleep = ms => new Promise(r => setTimeout(r, ms));
  const kuerzel = name => name.split(/\s+/).filter(Boolean).map(w => w[0]).slice(0, 2).join('').toUpperCase();
  // Vorwärts-/Rückwärtszug laut Optionen bzw. eines gewerteten Schusses
  // Spielscheibe (Ringe 1–6): statt Zehnteln zählen Sechstel
  const artName = (a, o) => a === 'zehntel' ? (o.scheibe === 'spiel' ? 'Sechstel' : 'Zehntelstelle') : 'Ganzring';
  const wertText = o => ((o.rueck === 'ring' || o.rueck === 'zehntel')
    ? `${artName(o.wert, o)} vor, ${artName(o.rueck, o)} zurück`
    : `${artName(o.wert, o)} zählt`) + (o.scheibe === 'spiel' ? ' · Spielscheibe 1–6' : '');
  const zugText = z => z.wert_rueck ? `+${z.wert} −${z.wert_rueck}` : String(z.wert);
  const fmtSchuss = z => z.decimal != null ? z.decimal.toFixed(1).replace('.', ',') : (z.ring != null ? String(z.ring) : '–');

  const CSS = `
  .sp-root{position:fixed;inset:0;display:flex;background:#1d2b1a;color:#fff8e7;
    font-family:"Comic Sans MS","Comic Neue","Chalkboard SE","Segoe Print",system-ui,sans-serif;overflow:hidden}
  .sp-brett{flex:0 0 auto;height:100vh;display:flex;align-items:center;justify-content:center;padding:1vh}
  .sp-brett svg{height:98vh;max-width:64vw}
  .sp-seite{flex:1;min-width:0;display:flex;flex-direction:column;padding:2.2vh 2vw 2vh 1vw;gap:1.6vh}
  .sp-titel{font-size:4.6vh;font-weight:700;color:#ffd54f;text-shadow:3px 3px 0 #5d4037;line-height:1.1}
  .sp-unter{font-size:1.9vh;color:#c5e1a5}
  .sp-dran{background:#fff8e7;color:#3e2723;border-radius:2vh;padding:1.4vh 1.6vw;border:.5vh solid #5d4037;
    box-shadow:.6vh .6vh 0 #3e2723;font-size:2.4vh}
  .sp-dran b{font-size:3.8vh;display:block;line-height:1.15}
  .sp-liste{display:flex;flex-direction:column;gap:.8vh}
  .sp-sp{display:flex;align-items:center;gap:1vw;background:rgba(255,255,255,.08);border-radius:1.4vh;padding:.8vh 1vw;font-size:2.4vh}
  .sp-sp.dran{background:rgba(255,213,79,.25);outline:.35vh solid #ffd54f}
  .sp-sp .pt{width:3.6vh;height:3.6vh;border-radius:50%;border:.35vh solid #fff;flex:0 0 auto;
    display:flex;align-items:center;justify-content:center;font-size:1.5vh;font-weight:700;color:#fff;text-shadow:0 0 3px #000}
  .sp-sp .nm{flex:1;min-width:0;white-space:nowrap;overflow:hidden;text-overflow:ellipsis}
  .sp-sp .st{font-size:1.7vh;color:#c5e1a5}
  .sp-sp .fd{font-weight:700;min-width:6vw;text-align:right}
  .sp-log{flex:1;min-height:0;overflow:hidden;display:flex;flex-direction:column;gap:.5vh;font-size:1.9vh}
  .sp-log h3{font-size:1.7vh;color:#c5e1a5;text-transform:uppercase;letter-spacing:.2vh;margin:0}
  .sp-log .z{display:flex;gap:.6vw;align-items:baseline}
  .sp-log .z .d{width:1.4vh;height:1.4vh;border-radius:50%;flex:0 0 auto}
  .sp-log .z.nein{color:#a1887f;font-style:italic}
  .sp-log .z.ev{color:#ffcc80;font-style:italic}
  .sp-sp.pause{opacity:.55}
  .sp-runde{font-size:2vh;margin-top:.6vh;color:#6d4c41}
  .sp-steuer{display:flex;gap:.8vw;align-items:center;font-size:2vh}
  .sp-steuer button{font:inherit;font-size:2.2vh;background:#ffd54f;color:#3e2723;border:.3vh solid #5d4037;border-radius:1vh;padding:.5vh 1.2vw;cursor:pointer}
  .sp-steuer select{font:inherit;font-size:1.9vh}
  .sp-root.nur-brett .sp-seite{display:none}
  .sp-root.nur-brett .sp-brett{flex:1;padding:0}
  .sp-root.nur-brett .sp-brett svg{height:100vh;width:100vw;max-width:none}
  .sp-ende{position:fixed;inset:0;display:flex;align-items:center;justify-content:center;background:rgba(0,0,0,.55);z-index:5}
  .sp-ende .k{background:#fff8e7;color:#3e2723;border:.8vh solid #5d4037;border-radius:3vh;padding:4vh 5vw;text-align:center;
    box-shadow:1.2vh 1.2vh 0 #3e2723;transform:rotate(-2deg)}
  .sp-ende h2{font-size:6vh;margin:0 0 2vh;color:#e65100}
  .sp-ende .p{font-size:3.6vh;margin:1vh 0;display:flex;align-items:center;gap:1vw;justify-content:center}
  .sp-leer{margin:auto;font-size:3vh;color:#c5e1a5}
  @keyframes sp-puls{0%{r:34}50%{r:46}100%{r:34}}
  .sp-puls{animation:sp-puls 1.2s ease-in-out infinite}
  `;

  // --------------------------------------------------------------------------
  // Schlammrennen
  // --------------------------------------------------------------------------
  const SR = {X0: 40, Y0: 40, C: 92};
  function srFeld(f, brett) {
    const sp = brett.spalten || 10;
    const r = Math.floor((f - 1) / sp);
    let c = (f - 1) % sp;
    if (r % 2 === 1) c = sp - 1 - c;
    return {x: SR.X0 + c * SR.C + SR.C / 2, y: SR.Y0 + (sp - 1 - r) * SR.C + SR.C / 2};
  }
  function srKurve(r, i, brett) {
    const a = srFeld(r.a, brett), b = srFeld(r.b, brett);
    const mx = (a.x + b.x) / 2, my = (a.y + b.y) / 2;
    const dx = b.x - a.x, dy = b.y - a.y, len = Math.hypot(dx, dy) || 1;
    const k = (i % 2 ? -1 : 1) * 0.28 * len;
    return {a, b, c: {x: mx - dy / len * k, y: my + dx / len * k}};
  }
  const qPunkt = (k, t) => ({
    x: (1 - t) * (1 - t) * k.a.x + 2 * (1 - t) * t * k.c.x + t * t * k.b.x,
    y: (1 - t) * (1 - t) * k.a.y + 2 * (1 - t) * t * k.c.y + t * t * k.b.y,
  });

  const schlammrennen = {
    viewBox: '0 0 1000 1090',
    zeichne(svg, brett) {
      const defs = el('defs', {}, svg);
      const gr = el('linearGradient', {id: 'sp-gras', x1: 0, y1: 0, x2: 0, y2: 1}, defs);
      el('stop', {offset: 0, 'stop-color': '#7cb342'}, gr);
      el('stop', {offset: 1, 'stop-color': '#558b2f'}, gr);
      const ziel = el('pattern', {id: 'sp-zielmuster', width: 23, height: 23, patternUnits: 'userSpaceOnUse'}, defs);
      el('rect', {width: 23, height: 23, fill: '#fff'}, ziel);
      el('rect', {width: 11.5, height: 11.5, fill: '#212121'}, ziel);
      el('rect', {x: 11.5, y: 11.5, width: 11.5, height: 11.5, fill: '#212121'}, ziel);

      el('rect', {x: 0, y: 0, width: 1000, height: 1090, rx: 30, fill: 'url(#sp-gras)'}, svg);
      // Grasbüschel
      for (let i = 0; i < 26; i++) {
        const x = (i * 397) % 980 + 10, y = (i * 211) % 1060 + 15;
        el('path', {d: `M${x} ${y}l4 -12l3 12l4 -9l2 9`, stroke: '#33691e', 'stroke-width': 2.5, fill: 'none', opacity: .5}, svg);
      }
      const n = brett.felder || 100;
      // Weg in Schlangenlinie
      let d = '';
      for (let f = 1; f <= n; f++) {
        const p = srFeld(f, brett);
        d += (f === 1 ? 'M' : 'L') + p.x + ' ' + p.y;
      }
      el('path', {d, stroke: '#5d4037', 'stroke-width': 10, fill: 'none', opacity: .35, 'stroke-linejoin': 'round'}, svg);
      for (let f = 1; f <= n; f++) {
        const p = srFeld(f, brett), s = SR.C - 8;
        const farbe = f === n ? 'url(#sp-zielmuster)' : (f % 2 ? '#f3e2b3' : '#e2c98f');
        el('rect', {x: p.x - s / 2, y: p.y - s / 2, width: s, height: s, rx: 14, fill: farbe,
          stroke: '#5d4037', 'stroke-width': 3}, svg);
        if (f === n) {
          const t = el('text', {x: p.x, y: p.y + 9, 'text-anchor': 'middle', 'font-size': 26, 'font-weight': 700,
            fill: '#d32f2f', stroke: '#fff', 'stroke-width': 5, 'paint-order': 'stroke'}, svg);
          t.textContent = 'ZIEL';
        } else {
          const t = el('text', {x: p.x - s / 2 + 8, y: p.y - s / 2 + 22, 'font-size': 20, 'font-weight': 700, fill: '#6d4c41'}, svg);
          t.textContent = f;
        }
      }
      // Pfeile an den Reihenenden
      const sp = brett.spalten || 10;
      for (let r = 0; r < n / sp - 1; r++) {
        const p = srFeld((r + 1) * sp, brett);
        const rechts = r % 2 === 0;
        const x = rechts ? p.x + SR.C / 2 - 2 : p.x - SR.C / 2 + 2;
        el('path', {d: `M${x} ${p.y - 4} q${rechts ? 22 : -22} -${SR.C / 2} 0 -${SR.C - 8}`, stroke: '#3e2723',
          'stroke-width': 4, fill: 'none', 'marker-end': ''}, svg);
      }
      // Schlammrutschen
      (brett.rutschen || []).forEach((r, i) => {
        const k = srKurve(r, i, brett);
        const dd = `M${k.a.x} ${k.a.y} Q${k.c.x} ${k.c.y} ${k.b.x} ${k.b.y}`;
        el('path', {d: dd, stroke: '#3e2723', 'stroke-width': 38, fill: 'none', 'stroke-linecap': 'round', opacity: .9}, svg);
        el('path', {d: dd, stroke: '#6d4c41', 'stroke-width': 28, fill: 'none', 'stroke-linecap': 'round'}, svg);
        el('path', {d: dd, stroke: '#8d6e63', 'stroke-width': 9, fill: 'none', 'stroke-linecap': 'round',
          'stroke-dasharray': '2 26', opacity: .9}, svg);
        for (let t = 0.12; t < 0.95; t += 0.16) {
          const p = qPunkt(k, t);
          el('circle', {cx: p.x + ((t * 100) % 7) - 3, cy: p.y - 4, r: 4 + (t * 10) % 3, fill: '#a1887f'}, svg);
        }
        for (const p of [k.a, k.b]) {
          el('ellipse', {cx: p.x, cy: p.y + 4, rx: 36, ry: 22, fill: '#5d4037', stroke: '#3e2723', 'stroke-width': 3}, svg);
          el('ellipse', {cx: p.x - 9, cy: p.y - 2, rx: 9, ry: 5, fill: '#8d6e63'}, svg);
        }
        // Feldnummern auf den Pfützen wieder sichtbar machen
        for (const f of [r.a, r.b]) {
          const p = srFeld(f, brett);
          const t = el('text', {x: p.x, y: p.y + 12, 'text-anchor': 'middle', 'font-size': 30, 'font-weight': 700,
            fill: '#fff8e7', stroke: '#3e2723', 'stroke-width': 4, 'paint-order': 'stroke'}, svg);
          t.textContent = f;
        }
      });
      // Start
      el('rect', {x: 40, y: 975, width: 920, height: 95, rx: 20, fill: '#fff8e7', stroke: '#5d4037', 'stroke-width': 4}, svg);
      const t = el('text', {x: 60, y: 1032, 'font-size': 30, 'font-weight': 700, fill: '#2e7d32'}, svg);
      t.textContent = 'START';
    },
    // Position einer Figur (Feld f, Spieler i von n; mehrere auf Start/Ziel)
    figurXY(f, i, n, brett) {
      const ziel = brett.felder || 100;
      if (f <= 0) return {x: 210 + i * 94, y: 1022, r: 30};
      const p = srFeld(Math.min(f, ziel), brett);
      if (f >= ziel) {
        const ox = [-22, 22, -22, 22, 0, -22, 22, 0][i % 8], oy = [-22, -22, 22, 22, 0, 0, 0, -22][i % 8];
        return {x: p.x + ox, y: p.y + oy, r: 20};
      }
      return {x: p.x, y: p.y, r: 32};
    },
    // Zwischenpunkte für einen Schritt (Rutsche als Kurve)
    weg(von, nach, art, brett) {
      if (art === 'rutsche') {
        const rs = brett.rutschen || [];
        for (let i = 0; i < rs.length; i++) {
          const r = rs[i];
          if ((r.a === von && r.b === nach) || (r.b === von && r.a === nach)) {
            const k = srKurve(r, i, brett), vor = r.a === von;
            const pts = [];
            for (let s = 1; s <= 24; s++) pts.push(qPunkt(k, vor ? s / 24 : 1 - s / 24));
            return {pts, ms: 45};
          }
        }
      }
      return null;
    },
    feldText(f, brett) {
      const ziel = brett.felder || 100;
      return f <= 0 ? 'Start' : f >= ziel ? 'Ziel' : 'Feld ' + f;
    },
  };

  // --------------------------------------------------------------------------
  // Pferderennen: Ovalbahn, je Pferd eine Spur (Spieler 0 innen). Start und
  // Ziel auf der Zielgeraden (unten), dazwischen eine Runde gegen den
  // Uhrzeigersinn. Hürde H steht zwischen Feld H-1 und H, Wassergraben auf
  // dem Feld.
  // --------------------------------------------------------------------------
  const PR = {cx: 700, cy: 490, a: 225, Ro: 430, T: 300, span: 0.92};
  const prSpur = n => Math.min(62, PR.T / Math.max(1, n));       // Spurbreite
  const prRi = n => PR.Ro - prSpur(n) * Math.max(1, n);           // Innenradius
  // Punkt auf der Bahn: Radius r, Fortschritt u (0..1 = eine Runde)
  function prPunkt(r, u, rm) {
    const a = PR.a, P = 4 * a + 2 * Math.PI * rm;
    let s = ((u % 1) + 1) % 1 * P;
    if (s < a) return {x: PR.cx + s, y: PR.cy + r};
    s -= a;
    if (s < Math.PI * rm) { const t = Math.PI / 2 - s / rm; return {x: PR.cx + a + r * Math.cos(t), y: PR.cy + r * Math.sin(t)}; }
    s -= Math.PI * rm;
    if (s < 2 * a) return {x: PR.cx + a - s, y: PR.cy - r};
    s -= 2 * a;
    if (s < Math.PI * rm) { const t = -Math.PI / 2 - s / rm; return {x: PR.cx - a + r * Math.cos(t), y: PR.cy + r * Math.sin(t)}; }
    s -= Math.PI * rm;
    return {x: PR.cx - a + s, y: PR.cy + r};
  }
  const prRm = n => (prRi(n) + PR.Ro) / 2;
  const prU = (f, brett) => f * PR.span / (brett.felder || 80);    // Mitte von Feld f
  function prStadion(r) {
    const a = PR.a, cx = PR.cx, cy = PR.cy;
    return `M${cx - a} ${cy + r}H${cx + a}A${r} ${r} 0 0 0 ${cx + a} ${cy - r}H${cx - a}A${r} ${r} 0 0 0 ${cx - a} ${cy + r}Z`;
  }
  const pferderennen = {
    viewBox: '0 0 1400 1000',
    eigeneSpuren: true,
    zeichne(svg, brett, n) {
      n = Math.max(1, n || 8);
      const ri = prRi(n), lw = prSpur(n), rm = prRm(n), N = brett.felder || 80, du = PR.span / N;
      const defs = el('defs', {}, svg);
      const zm = el('pattern', {id: 'pr-ziel', width: 12, height: 12, patternUnits: 'userSpaceOnUse'}, defs);
      el('rect', {width: 12, height: 12, fill: '#fff'}, zm);
      el('rect', {width: 6, height: 6, fill: '#212121'}, zm);
      el('rect', {x: 6, y: 6, width: 6, height: 6, fill: '#212121'}, zm);
      el('rect', {x: 0, y: 0, width: 1400, height: 1000, rx: 30, fill: '#4e8a2e'}, svg);
      for (let i = 0; i < 30; i++) {
        const x = (i * 397) % 1380 + 10, y = (i * 211) % 980 + 10;
        el('path', {d: `M${x} ${y}l4 -12l3 12l4 -9l2 9`, stroke: '#2f5e1a', 'stroke-width': 2.5, fill: 'none', opacity: .5}, svg);
      }
      // Sandbahn mit Rails
      el('path', {d: prStadion(PR.Ro + 6) + prStadion(ri - 6), fill: '#fff', 'fill-rule': 'evenodd'}, svg);
      el('path', {d: prStadion(PR.Ro) + prStadion(ri), fill: '#c9a36b', 'fill-rule': 'evenodd'}, svg);
      el('path', {d: prStadion(ri - 6), fill: '#6aa84f'}, svg);
      // Mähstreifen im Innenraum
      for (let k = 1; k < 6; k++)
        el('path', {d: prStadion((ri - 6) * k / 6), fill: 'none', stroke: '#79b65c', 'stroke-width': (ri - 6) / 12, opacity: .5}, svg);
      for (let k = 1; k < n; k++)
        el('path', {d: prStadion(ri + k * lw), fill: 'none', stroke: '#fff8e7', 'stroke-width': 2, 'stroke-dasharray': '10 8', opacity: .8}, svg);
      // Feldmarken (alle 5 Felder kräftiger) und Nummern alle 10 Felder
      for (let f = 1; f < N; f++) {
        const u = (f + 0.5) * du;
        const a = prPunkt(ri, u, rm), b = prPunkt(PR.Ro, u, rm);
        el('line', {x1: a.x, y1: a.y, x2: b.x, y2: b.y, stroke: '#8d6e4a', 'stroke-width': f % 5 === 4 ? 2.5 : 1, opacity: .7}, svg);
      }
      for (let f = 10; f < N; f += 10) {
        const p = prPunkt(ri - 30, f * du, rm);
        const t = el('text', {x: p.x, y: p.y + 9, 'text-anchor': 'middle', 'font-size': 26, 'font-weight': 700,
          fill: '#fff8e7', stroke: '#2f5e1a', 'stroke-width': 4, 'paint-order': 'stroke'}, svg);
        t.textContent = f;
      }
      // Wassergräben
      for (const w of brett.wasser || []) {
        const pts = [];
        for (let k = 0; k <= 6; k++) pts.push(prPunkt(ri + 3, (w - 0.5 + k / 6) * du, rm));
        for (let k = 6; k >= 0; k--) pts.push(prPunkt(PR.Ro - 3, (w - 0.5 + k / 6) * du, rm));
        el('polygon', {points: pts.map(p => p.x + ',' + p.y).join(' '), fill: '#29b6f6', stroke: '#01579b', 'stroke-width': 3}, svg);
        for (let k = 1; k < 4; k++) {
          const a = prPunkt(ri + k * (PR.Ro - ri) / 4, (w - 0.25) * du, rm), b = prPunkt(ri + k * (PR.Ro - ri) / 4, (w + 0.25) * du, rm);
          el('path', {d: `M${a.x} ${a.y}Q${(a.x + b.x) / 2 + 4} ${(a.y + b.y) / 2 - 4} ${b.x} ${b.y}`, stroke: '#e1f5fe', 'stroke-width': 2.5, fill: 'none'}, svg);
        }
      }
      // Hürden
      for (const h of brett.huerden || []) {
        const u = (h - 0.5) * du, a = prPunkt(ri - 4, u, rm), b = prPunkt(PR.Ro + 4, u, rm);
        el('line', {x1: a.x, y1: a.y, x2: b.x, y2: b.y, stroke: '#3e2723', 'stroke-width': 13, 'stroke-linecap': 'round'}, svg);
        el('line', {x1: a.x, y1: a.y, x2: b.x, y2: b.y, stroke: '#fff', 'stroke-width': 8}, svg);
        el('line', {x1: a.x, y1: a.y, x2: b.x, y2: b.y, stroke: '#d32f2f', 'stroke-width': 8, 'stroke-dasharray': '14 14'}, svg);
        // Hecke
        const c = prPunkt(PR.Ro + 22, u, rm);
        el('circle', {cx: c.x, cy: c.y, r: 13, fill: '#2e7d32', stroke: '#1b5e20', 'stroke-width': 3}, svg);
      }
      // Start- und Ziellinie
      const linie = (u, attrs) => {
        const a = prPunkt(ri, u, rm), b = prPunkt(PR.Ro, u, rm);
        el('line', Object.assign({x1: a.x, y1: a.y, x2: b.x, y2: b.y}, attrs), svg);
        return b;
      };
      const s0 = linie(0.5 * du, {stroke: '#fff', 'stroke-width': 7});
      const z0 = linie((N - 0.5) * du, {stroke: 'url(#pr-ziel)', 'stroke-width': 16});
      for (const [p, txt, farbe] of [[s0, 'START', '#2e7d32'], [z0, 'ZIEL', '#d32f2f']]) {
        const t = el('text', {x: p.x, y: p.y + 36, 'text-anchor': 'middle', 'font-size': 30, 'font-weight': 700,
          fill: farbe, stroke: '#fff', 'stroke-width': 6, 'paint-order': 'stroke'}, svg);
        t.textContent = txt;
      }
      // Tribüne und Schriftzug im Innenraum
      el('rect', {x: PR.cx - 190, y: PR.cy - 40, width: 380, height: 80, rx: 18, fill: '#fff8e7', stroke: '#5d4037', 'stroke-width': 4, opacity: .92}, svg);
      const tt = el('text', {x: PR.cx, y: PR.cy + 14, 'text-anchor': 'middle', 'font-size': 40, 'font-weight': 700, fill: '#5d4037'}, svg);
      tt.textContent = '🏇 Pferderennen';
    },
    figurXY(f, i, n, brett) {
      const N = brett.felder || 80, lw = prSpur(n);
      // im Ziel: ein Stück hinter der Ziellinie auslaufen
      const u = f >= N ? prU(N + 0.9, brett) : prU(Math.max(0, f), brett);
      const p = prPunkt(prRi(n) + (i + 0.5) * lw, u, prRm(n));
      return {x: p.x, y: p.y, r: Math.min(30, lw * 0.46)};
    },
    weg() { return null; },
    feldText(f, brett) {
      const ziel = brett.felder || 80;
      return f <= 0 ? 'Start' : f >= ziel ? 'Ziel' : 'Feld ' + f;
    },
  };

  // --------------------------------------------------------------------------
  // Fuchsjagd: Pfad mit 100 Feldern durch den Wald, in Schleifen von unten
  // (Start-Lichtung links unten) nach oben zum Fuchsbau (Ziel, rechts oben).
  // Spieler 0 ist der Fuchs.
  // --------------------------------------------------------------------------
  const FJ = {x0: 150, x1: 850, rows: [990, 790, 590, 390, 190], R: 100};
  let fjCache = null;
  function fjPfad(N) {
    if (fjCache && fjCache.N === N) return fjCache;
    // dichter Polygonzug: Reihen mit leichtem Schlängeln, Wenden als Halbkreis
    const dicht = [];
    FJ.rows.forEach((y, r) => {
      const rechts = r % 2 === 0;
      for (let k = 0; k <= 140; k++) {
        const t = k / 140, x = rechts ? FJ.x0 + t * (FJ.x1 - FJ.x0) : FJ.x1 - t * (FJ.x1 - FJ.x0);
        dicht.push({x, y: y + 26 * Math.sin(Math.PI * 3 * t) * (rechts ? 1 : -1)});
      }
      if (r < FJ.rows.length - 1) {
        const cx = rechts ? FJ.x1 : FJ.x0, cy = y - FJ.R;
        for (let k = 1; k < 40; k++) {
          const a = Math.PI / 2 - (rechts ? 1 : -1) * Math.PI * k / 40;
          dicht.push({x: cx + FJ.R * Math.cos(a), y: cy + FJ.R * Math.sin(a)});
        }
      }
    });
    // gleich lange Abschnitte -> Felder 0..N
    const len = [0];
    for (let i = 1; i < dicht.length; i++) len.push(len[i - 1] + Math.hypot(dicht[i].x - dicht[i - 1].x, dicht[i].y - dicht[i - 1].y));
    const L = len[len.length - 1], felder = [];
    let j = 0;
    for (let f = 0; f <= N; f++) {
      const s = L * f / N;
      while (j < len.length - 2 && len[j + 1] < s) j++;
      const t = (s - len[j]) / ((len[j + 1] - len[j]) || 1);
      felder.push({x: dicht[j].x + t * (dicht[j + 1].x - dicht[j].x), y: dicht[j].y + t * (dicht[j + 1].y - dicht[j].y)});
    }
    fjCache = {N, dicht, felder};
    return fjCache;
  }
  // Fuchsbau hinter dem letzten Feld (verdeckt Feld N-1 nicht)
  const fjBau = felder => ({x: felder[felder.length - 1].x + 50, y: felder[felder.length - 1].y});
  const fuchsjagd = {
    viewBox: '0 0 1000 1090',
    zeichne(svg, brett) {
      const N = brett.felder || 100, {dicht, felder} = fjPfad(N);
      const defs = el('defs', {}, svg);
      const gr = el('radialGradient', {id: 'fj-boden', cx: .5, cy: .5, r: .75}, defs);
      el('stop', {offset: 0, 'stop-color': '#4f7a32'}, gr);
      el('stop', {offset: 1, 'stop-color': '#2e4d1f'}, gr);
      el('rect', {x: 0, y: 0, width: 1000, height: 1090, rx: 30, fill: 'url(#fj-boden)'}, svg);
      // Laub und Moos
      for (let i = 0; i < 90; i++) {
        const x = (i * 397) % 990 + 5, y = (i * 211 + i * i) % 1080 + 5;
        el('ellipse', {cx: x, cy: y, rx: 6 + i % 5, ry: 3 + i % 3, fill: ['#6d8b3a', '#8a6d3b', '#3f6b2a', '#a1762c'][i % 4],
          opacity: .45, transform: `rotate(${(i * 47) % 180} ${x} ${y})`}, svg);
      }
      // Pfad
      const d = dicht.map((p, i) => (i ? 'L' : 'M') + p.x.toFixed(1) + ' ' + p.y.toFixed(1)).join('');
      el('path', {d: 'M60 1000L' + felder[0].x + ' ' + felder[0].y + d.slice(1), stroke: '#5a3d22', 'stroke-width': 76, fill: 'none',
        'stroke-linecap': 'round', 'stroke-linejoin': 'round', opacity: .9}, svg);
      el('path', {d, stroke: '#9c7a4f', 'stroke-width': 58, fill: 'none', 'stroke-linecap': 'round', 'stroke-linejoin': 'round'}, svg);
      el('path', {d, stroke: '#b8946a', 'stroke-width': 22, fill: 'none', 'stroke-linecap': 'round', 'stroke-dasharray': '3 17', opacity: .7}, svg);
      // Bäume abseits des Pfads (fest verteilt, nicht zufällig je Aufruf)
      const bau = fjBau(felder);
      const frei = (x, y, r) => dicht.every(p => Math.hypot(p.x - x, p.y - y) > r + 38)
        && Math.hypot(x - 70, y - 1010) > 110 && Math.hypot(x - bau.x, y - bau.y + 20) > 110;
      let n = 0;
      for (let i = 0; i < 900 && n < 70; i++) {
        const x = 20 + (i * 613) % 960, y = 20 + (i * 389 + (i >> 3) * 97) % 1050, r = 20 + (i * 7) % 16;
        if (!frei(x, y, r)) continue;
        n++;
        el('ellipse', {cx: x + 6, cy: y + r * .8, rx: r * .9, ry: r * .35, fill: '#1b2e12', opacity: .45}, svg);
        if (i % 3 === 0) { // Tanne
          el('rect', {x: x - 4, y: y + r * .3, width: 8, height: r * .6, fill: '#5d4037'}, svg);
          for (let k = 0; k < 3; k++) {
            const w = r * (1 - k * .25), yy = y + r * .4 - k * r * .45;
            el('path', {d: `M${x - w} ${yy}L${x} ${yy - r * .9}L${x + w} ${yy}Z`, fill: ['#1e5631', '#256d3d', '#2e7d47'][k],
              stroke: '#143d22', 'stroke-width': 1.5}, svg);
          }
        } else { // Laubbaum
          el('rect', {x: x - 4, y, width: 8, height: r * .9, fill: '#6d4c41'}, svg);
          el('circle', {cx: x, cy: y - r * .2, r, fill: i % 2 ? '#3d7a2a' : '#4c8c2f', stroke: '#24501a', 'stroke-width': 2}, svg);
          el('circle', {cx: x - r * .35, cy: y - r * .45, r: r * .45, fill: '#66a33d', opacity: .7}, svg);
        }
      }
      // Trittsteine mit Feldnummern
      for (let f = 1; f < N; f++) {
        const p = felder[f];
        el('circle', {cx: p.x, cy: p.y, r: 20, fill: f % 10 === 0 ? '#f3e2b3' : '#d9c39a', stroke: '#6d4c41', 'stroke-width': 2.5}, svg);
        const t = el('text', {x: p.x, y: p.y + 6, 'text-anchor': 'middle', 'font-size': f % 10 === 0 ? 18 : 15,
          'font-weight': 700, fill: '#5d4037'}, svg);
        t.textContent = f;
      }
      // Start-Lichtung und Fuchsbau
      el('ellipse', {cx: 75, cy: 1005, rx: 70, ry: 60, fill: '#7fa650', stroke: '#4e6e2c', 'stroke-width': 3}, svg);
      const st = el('text', {x: 75, y: 1078, 'text-anchor': 'middle', 'font-size': 24, 'font-weight': 700,
        fill: '#fff8e7', stroke: '#2e4d1f', 'stroke-width': 5, 'paint-order': 'stroke'}, svg);
      st.textContent = 'START';
      const z = fjBau(felder);
      el('path', {d: `M${z.x - 70} ${z.y + 28}Q${z.x} ${z.y - 80} ${z.x + 70} ${z.y + 28}Z`, fill: '#795548', stroke: '#4e342e', 'stroke-width': 4}, svg);
      el('ellipse', {cx: z.x, cy: z.y + 14, rx: 30, ry: 22, fill: '#1a120d'}, svg);
      const zt = el('text', {x: z.x + 80, y: z.y - 52, 'text-anchor': 'end', 'font-size': 26, 'font-weight': 700,
        fill: '#ffcc80', stroke: '#3e2723', 'stroke-width': 5, 'paint-order': 'stroke'}, svg);
      zt.textContent = 'ZIEL · Fuchsbau';
    },
    figurXY(f, i, n, brett) {
      const N = brett.felder || 100;
      if (f <= 0) {
        const o = [[0, 0], [-34, -28], [34, -28], [-34, 28], [34, 28], [0, -48], [0, 48], [-50, 0]][i % 8];
        return {x: 75 + o[0], y: 1005 + o[1], r: 22};
      }
      const fe = fjPfad(N).felder;
      if (f >= N) { const b = fjBau(fe); return {x: b.x, y: b.y - 4, r: 30}; }
      const p = fe[f];
      return {x: p.x, y: p.y, r: 27};
    },
    weg() { return null; },
    feldText(f, brett) {
      const ziel = brett.felder || 100;
      return f <= 0 ? 'Start' : f >= ziel ? 'Fuchsbau' : 'Feld ' + f;
    },
    rolle: i => i === 0 ? '🦊 ' : '',
    // Startfeld (Fuchs mit Vorsprung) – für die Wiedergabe von vorn
    start: (i, brett) => i === 0 ? (brett.vorsprung || 10) : 0,
    figurZusatz(g, i) {
      if (i !== 0) return;
      const t = el('text', {x: 26, y: -22, 'font-size': 40, 'text-anchor': 'middle'}, g);
      t.textContent = '🦊';
    },
    endeTitel(daten) {
      const pl = (daten.zustand || {}).platz || [];
      return pl[0] === 1 ? '🦊 Der Fuchs ist entkommen!' : '🎯 Fuchs gefangen!';
    },
  };

  // --------------------------------------------------------------------------
  // Ringkampf: oben der gemeinsame Vorrat je Wert (Röhre + Anzahl), unten je
  // Spieler eine Säule mit den Punkten; die Figur sitzt oben auf der Säule.
  // Der Vorrat wird aus den gezeigten Zügen (ergebnis.genommen) gerechnet,
  // so stimmt er auch in der Wiedergabe.
  // --------------------------------------------------------------------------
  const RK = {x0: 40, x1: 960, tubeY0: 190, tubeY1: 470, basis: 1000, saeule: 330};
  const rk = {skala: 30, spalten: [], saeulen: null, punkte: null, balken: [], n: 1};
  const rkFarbe = (v, max) => {
    const t = max > 1 ? (v - 1) / (max - 1) : 1; // 0 = schlechtester, 1 = bester Wert
    return `hsl(${Math.round(200 - 155 * t)},75%,${Math.round(48 + 6 * t)}%)`;
  };
  const rkSpalteX = (v, brett) => {
    const k = brett.max || 10, w = (RK.x1 - RK.x0) / k;
    return RK.x0 + (k - v + 0.5) * w; // höchster Wert links
  };
  // Vorrat je Wert; alte Spiele: Faktor × Spieleranzahl
  const rkVorrat = (b, n) => b.anzahl || (b.faktor || 3) * (b.faktor ? n : 1);
  const rkSpielerX = (i, n) => RK.x0 + (i + 0.5) * (RK.x1 - RK.x0) / n;
  const rkHoehe = f => Math.max(0, f) / rk.skala * RK.saeule;

  const ringkampf = {
    viewBox: '0 0 1000 1090',
    eigeneSpuren: true,
    rundenGesamt: true,
    zeichne(svg, brett, n) {
      rk.n = n || 1;
      const defs = el('defs', {}, svg);
      const bg = el('radialGradient', {id: 'rk-bg', cx: .5, cy: .35, r: .8}, defs);
      el('stop', {offset: 0, 'stop-color': '#3b2c5e'}, bg);
      el('stop', {offset: 1, 'stop-color': '#160f2b'}, bg);
      el('rect', {width: 1000, height: 1090, rx: 30, fill: 'url(#rk-bg)'}, svg);
      // Zielscheiben-Ringe als Muster im Hintergrund
      for (let r = 520; r > 0; r -= 65) el('circle', {cx: 500, cy: 520, r, fill: 'none', stroke: 'rgba(255,255,255,.04)', 'stroke-width': 18}, svg);
      const t = el('text', {x: 500, y: 62, 'text-anchor': 'middle', 'font-size': 46, 'font-weight': 700, fill: '#ffd54f',
        stroke: '#3e2723', 'stroke-width': 6, 'paint-order': 'stroke'}, svg);
      t.textContent = '🥊 Ringvorrat';
      const max = brett.max || 10, min = brett.min || 1, w = (RK.x1 - RK.x0) / max;
      const voll = rkVorrat(brett, rk.n);
      rk.spalten = [];
      for (let v = max; v >= 1; v--) {
        const x = rkSpalteX(v, brett), aus = v < min;
        const g = el('g', {opacity: aus ? .35 : 1}, svg);
        const rr = Math.min(w * 0.42, 42);
        el('circle', {cx: x, cy: 128, r: rr, fill: aus ? '#555' : rkFarbe(v, max), stroke: '#fff8e7', 'stroke-width': 5}, g);
        el('circle', {cx: x, cy: 128, r: rr * .62, fill: 'none', stroke: 'rgba(255,255,255,.55)', 'stroke-width': 3}, g);
        const z = el('text', {x, y: 128 + rr * .36, 'text-anchor': 'middle', 'font-size': rr * 1.05, 'font-weight': 700, fill: '#fff',
          stroke: '#000', 'stroke-width': 4, 'paint-order': 'stroke'}, g);
        z.textContent = v;
        const tw = Math.min(w * 0.5, 46);
        el('rect', {x: x - tw / 2, y: RK.tubeY0, width: tw, height: RK.tubeY1 - RK.tubeY0, rx: tw / 2,
          fill: 'rgba(0,0,0,.35)', stroke: '#fff8e7', 'stroke-width': 3}, g);
        const fuell = el('rect', {x: x - tw / 2 + 5, width: tw - 10, rx: (tw - 10) / 2, fill: aus ? '#555' : rkFarbe(v, max)}, g);
        const anz = el('text', {x, y: RK.tubeY1 + 58, 'text-anchor': 'middle', 'font-size': 44, 'font-weight': 700, fill: '#fff8e7',
          stroke: '#000', 'stroke-width': 4, 'paint-order': 'stroke'}, g);
        const kreuz = el('text', {x, y: (RK.tubeY0 + RK.tubeY1) / 2 + 22, 'text-anchor': 'middle', 'font-size': 64, fill: '#ef5350',
          stroke: '#000', 'stroke-width': 3, 'paint-order': 'stroke'}, g);
        rk.spalten[v] = {x, tw, fuell, anz, kreuz, aus, voll};
      }
      el('line', {x1: 30, y1: 590, x2: 970, y2: 590, stroke: 'rgba(255,248,231,.25)', 'stroke-width': 3, 'stroke-dasharray': '12 10'}, svg);
      rk.saeulen = el('g', {}, svg);
      el('line', {x1: 30, y1: RK.basis, x2: 970, y2: RK.basis, stroke: '#fff8e7', 'stroke-width': 4}, svg);
      rk.punkte = el('g', {}, svg);
    },
    // Vorrat und Säulen auf den Stand der gezeigten Züge bringen
    aktualisiere(svg, daten, zuege, pos) {
      const b = daten.brett, n = daten.spieler.length;
      const vorrat = {};
      for (let v = b.min || 1; v <= (b.max || 10); v++) vorrat[v] = rkVorrat(b, n);
      zuege.forEach(z => { const g = (z.ergebnis || {}).genommen; if (g && vorrat[g] > 0) vorrat[g]--; });
      rk.spalten.forEach((s, v) => {
        if (!s) return;
        const rest = s.aus ? 0 : vorrat[v] || 0, h = (RK.tubeY1 - RK.tubeY0 - 10) * (s.voll ? rest / s.voll : 0);
        s.fuell.setAttribute('y', RK.tubeY1 - 5 - h);
        s.fuell.setAttribute('height', Math.max(0, h));
        s.anz.textContent = s.aus ? '–' : rest;
        s.anz.setAttribute('fill', s.aus ? '#9e9e9e' : (rest ? '#fff8e7' : '#ef5350'));
        s.kreuz.textContent = !s.aus && !rest ? '✗' : '';
      });
      rk.skala = Math.max(20, ...pos.map(f => f || 0)) * 1.08;
      rk.saeulen.innerHTML = '';
      rk.punkte.innerHTML = '';
      const w = (RK.x1 - RK.x0) / n;
      daten.spieler.forEach((p, i) => {
        const x = rkSpielerX(i, n), h = rkHoehe(pos[i] || 0), bw = Math.min(w * 0.6, 90);
        rk.balken[i] = el('rect', {x: x - bw / 2, y: RK.basis - h, width: bw, height: h, rx: 10, fill: p.farbe, stroke: '#fff8e7', 'stroke-width': 3, opacity: .9}, rk.saeulen);
        const t = el('text', {x, y: RK.basis + 62, 'text-anchor': 'middle', 'font-size': 50, 'font-weight': 700, fill: '#ffd54f',
          stroke: '#000', 'stroke-width': 5, 'paint-order': 'stroke'}, rk.punkte);
        t.textContent = pos[i] || 0;
      });
    },
    figurXY(f, i, n) {
      return {x: rkSpielerX(i, n), y: RK.basis - rkHoehe(f) - 36, r: 30};
    },
    weg() { return null; },
    feldText(f) { return `${f || 0} Punkte`; },
    // Ring fliegt aus dem Vorrat zur Figur; vergriffen/zählt nicht: rotes Kreuz
    async animiere({svg, z, i, tempo, daten, pos, setzeFigur}) {
      const e = z.ergebnis || {}, b = daten.brett, n = daten.spieler.length;
      const v = e.genommen || e.wert, s = rk.spalten[v];
      const ziel = this.figurXY(pos[i] || 0, i, n);
      if (!e.genommen) {
        if (s) {
          const k = el('text', {x: s.x, y: 150, 'text-anchor': 'middle', 'font-size': 120, fill: '#ef5350',
            stroke: '#000', 'stroke-width': 4, 'paint-order': 'stroke'}, svg);
          k.textContent = '✗';
          await sleep(900 / tempo);
          k.remove();
        } else await sleep(500 / tempo);
        return;
      }
      if (s) s.anz.textContent = Math.max(0, (parseInt(s.anz.textContent, 10) || 1) - 1);
      const g = el('g', {}, svg);
      el('circle', {r: 36, fill: rkFarbe(v, b.max || 10), stroke: '#fff8e7', 'stroke-width': 5}, g);
      const t = el('text', {'text-anchor': 'middle', y: 14, 'font-size': 40, 'font-weight': 700, fill: '#fff', stroke: '#000', 'stroke-width': 4, 'paint-order': 'stroke'}, g);
      t.textContent = v;
      const a = {x: s ? s.x : 500, y: 128};
      const schritte = 28;
      for (let k = 0; k <= schritte; k++) {
        const u = k / schritte, bog = Math.sin(Math.PI * u) * 160;
        g.setAttribute('transform', `translate(${a.x + (ziel.x - a.x) * u} ${a.y + (ziel.y - a.y) * u - bog})`);
        await sleep(26 / tempo);
      }
      g.remove();
      // Säule wächst
      const neu = e.nach, alt = e.von;
      for (let k = 1; k <= 10; k++) {
        const f = alt + (neu - alt) * k / 10, h = rkHoehe(f), bal = rk.balken[i];
        if (bal) { bal.setAttribute('y', RK.basis - h); bal.setAttribute('height', h); }
        setzeFigur(i, this.figurXY(f, i, n));
        await sleep(30 / tempo);
      }
    },
  };

  // --------------------------------------------------------------------------
  // Mannschafts-Tauziehen: Seil quer über die Wiese, Rot zieht nach links,
  // Blau nach rechts; Markierungen links/rechts. Die Seillage steht in jedem
  // Zug (ergebnis.seil), so stimmt sie auch in der Wiedergabe.
  // --------------------------------------------------------------------------
  const TZ = {mitte: 600, y: 600, weite: 420};
  const TZ_NAME = ['Rot', 'Blau'], TZ_FARBE = ['#e53935', '#1e88e5'];
  const tz = {seil: 0, teams: [], idx: [], groesse: [1, 1], mark: 15, seilG: null, anzeige: null, summen: null};
  const tzX = s => TZ.mitte + s * TZ.weite / tz.mark;
  function tzSeilSetzen(seil) {
    tz.seil = seil;
    // über die Markierung hinaus (Gegenmannschaft hat noch einen Schuss) nur ein Stück weiter zeichnen
    const sichtbar = Math.max(-tz.mark * 1.2, Math.min(tz.mark * 1.2, seil));
    if (tz.seilG) tz.seilG.setAttribute('transform', `translate(${tzX(sichtbar) - TZ.mitte} 0)`);
    if (tz.anzeige) {
      tz.anzeige.textContent = seil < 0 ? `◀ ${-seil} zu Rot` : seil > 0 ? `${seil} zu Blau ▶` : 'Mitte';
      tz.anzeige.setAttribute('fill', seil < 0 ? '#ffcdd2' : seil > 0 ? '#bbdefb' : '#fff8e7');
    }
  }

  const tauziehen = {
    viewBox: '0 0 1200 1000',
    eigeneSpuren: true,
    rundenGesamt: true,
    zeichne(svg, brett, n, daten) {
      const o = (daten && daten.optionen) || {};
      tz.mark = brett.markierung || 15;
      tz.teams = Array.from({length: n}, (_, i) => (o.teams || [])[i] != null ? o.teams[i] : i % 2);
      const zaehler = [0, 0];
      tz.idx = tz.teams.map(t => zaehler[t]++);
      tz.groesse = zaehler.map(z => Math.max(1, z));
      const defs = el('defs', {}, svg);
      const him = el('linearGradient', {id: 'tz-him', x1: 0, y1: 0, x2: 0, y2: 1}, defs);
      el('stop', {offset: 0, 'stop-color': '#4fc3f7'}, him);
      el('stop', {offset: 1, 'stop-color': '#b3e5fc'}, him);
      const wiese = el('linearGradient', {id: 'tz-wiese', x1: 0, y1: 0, x2: 0, y2: 1}, defs);
      el('stop', {offset: 0, 'stop-color': '#8bc34a'}, wiese);
      el('stop', {offset: 1, 'stop-color': '#558b2f'}, wiese);
      el('rect', {width: 1200, height: 1000, rx: 30, fill: 'url(#tz-him)'}, svg);
      el('circle', {cx: 1060, cy: 120, r: 60, fill: '#fff176', opacity: .9}, svg);
      [[180, 150], [470, 95], [820, 170]].forEach(([x, y]) => {
        const w = el('g', {fill: '#fff', opacity: .85}, svg);
        el('ellipse', {cx: x, cy: y, rx: 70, ry: 26}, w);
        el('ellipse', {cx: x + 40, cy: y - 16, rx: 46, ry: 24}, w);
        el('ellipse', {cx: x - 36, cy: y - 10, rx: 36, ry: 20}, w);
      });
      el('path', {d: 'M0 420 Q300 380 600 410 T1200 400 V1000 H0 Z', fill: 'url(#tz-wiese)'}, svg);
      // Schlammloch in der Mitte
      el('ellipse', {cx: TZ.mitte, cy: TZ.y + 70, rx: 110, ry: 34, fill: '#6d4c41'}, svg);
      el('ellipse', {cx: TZ.mitte - 20, cy: TZ.y + 64, rx: 60, ry: 12, fill: '#8d6e63', opacity: .7}, svg);
      // Skala und Markierungen
      const schritt = tz.mark <= 20 ? 1 : tz.mark <= 50 ? 5 : 10;
      for (let v = -tz.mark; v <= tz.mark; v += schritt) {
        const x = tzX(v), gross = v % (schritt * 5) === 0;
        el('line', {x1: x, y1: TZ.y + 130, x2: x, y2: TZ.y + (gross ? 160 : 148), stroke: '#fff8e7', 'stroke-width': gross ? 4 : 2, opacity: .8}, svg);
        if (gross && v) {
          const t = el('text', {x, y: TZ.y + 190, 'text-anchor': 'middle', 'font-size': 26, fill: '#fff8e7', opacity: .9}, svg);
          t.textContent = Math.abs(v);
        }
      }
      el('line', {x1: tzX(-tz.mark), y1: TZ.y + 130, x2: tzX(tz.mark), y2: TZ.y + 130, stroke: '#fff8e7', 'stroke-width': 3, opacity: .8}, svg);
      el('line', {x1: TZ.mitte, y1: TZ.y - 130, x2: TZ.mitte, y2: TZ.y + 165, stroke: '#fff', 'stroke-width': 5, 'stroke-dasharray': '14 10'}, svg);
      [0, 1].forEach(t => {
        const x = tzX(t ? tz.mark : -tz.mark);
        el('line', {x1: x, y1: TZ.y - 150, x2: x, y2: TZ.y + 165, stroke: TZ_FARBE[t], 'stroke-width': 8}, svg);
        el('path', {d: `M${x} ${TZ.y - 150} l${t ? 60 : -60} 22 l${t ? -60 : 60} 22 Z`, fill: TZ_FARBE[t], stroke: '#fff', 'stroke-width': 3}, svg);
        const l = el('text', {x, y: TZ.y + 240, 'text-anchor': 'middle', 'font-size': 32, 'font-weight': 700, fill: '#fff',
          stroke: TZ_FARBE[t], 'stroke-width': 7, 'paint-order': 'stroke'}, svg);
        l.textContent = `${TZ_NAME[t]} gewinnt`;
      });
      // Seil (verschiebt sich als Ganzes)
      tz.seilG = el('g', {}, svg);
      el('line', {x1: TZ.mitte - 1400, y1: TZ.y, x2: TZ.mitte + 1400, y2: TZ.y, stroke: '#795548', 'stroke-width': 16, 'stroke-linecap': 'round'}, tz.seilG);
      el('line', {x1: TZ.mitte - 1400, y1: TZ.y, x2: TZ.mitte + 1400, y2: TZ.y, stroke: '#d7ccc8', 'stroke-width': 6, 'stroke-dasharray': '10 12'}, tz.seilG);
      el('path', {d: `M${TZ.mitte - 14} ${TZ.y} l28 0 l-14 70 Z`, fill: '#fdd835', stroke: '#3e2723', 'stroke-width': 3}, tz.seilG);
      el('circle', {cx: TZ.mitte, cy: TZ.y, r: 14, fill: '#fdd835', stroke: '#3e2723', 'stroke-width': 3}, tz.seilG);
      // Kopf: Seillage und gezogene Summen je Mannschaft
      tz.anzeige = el('text', {x: TZ.mitte, y: 300, 'text-anchor': 'middle', 'font-size': 64, 'font-weight': 700,
        stroke: '#3e2723', 'stroke-width': 8, 'paint-order': 'stroke'}, svg);
      tz.summen = [0, 1].map(t => el('text', {x: t ? 1150 : 50, y: 300, 'text-anchor': t ? 'end' : 'start', 'font-size': 40,
        'font-weight': 700, fill: '#fff', stroke: TZ_FARBE[t], 'stroke-width': 7, 'paint-order': 'stroke'}, svg));
      tzSeilSetzen(0);
    },
    aktualisiere(svg, daten, zuege, pos) {
      let seil = 0;
      zuege.forEach(z => { const s = (z.ergebnis || {}).seil; if (s != null) seil = s; });
      tzSeilSetzen(seil);
      const sum = [0, 0];
      pos.forEach((f, i) => { sum[tz.teams[i] || 0] += f || 0; });
      tz.summen.forEach((t, k) => { t.textContent = `${TZ_NAME[k]} ${sum[k]}`; });
    },
    figurXY(f, i) {
      const t = tz.teams[i] || 0, k = tz.idx[i] || 0;
      const gap = Math.min(85, 400 / tz.groesse[t]);
      const x = tzX(Math.max(-tz.mark * 1.2, Math.min(tz.mark * 1.2, tz.seil))) + (t ? 1 : -1) * (110 + k * gap);
      return {x, y: TZ.y - 8, r: 30};
    },
    weg() { return null; },
    feldText(f) { return `${f || 0} gezogen`; },
    rolle(i) { return (tz.teams[i] || 0) ? '🔵 ' : '🔴 '; },
    figurZusatz(g, i) {
      el('circle', {r: 38, fill: 'none', stroke: TZ_FARBE[tz.teams[i] || 0], 'stroke-width': 6}, g);
    },
    endeTitel(daten) {
      const pl = (daten.zustand || {}).platz || [];
      if (pl.length && pl.every(p => p === 1)) return '🤝 Unentschieden!';
      const s = pl.findIndex(p => p === 1);
      return `🏆 Mannschaft ${TZ_NAME[tz.teams[s] || 0]} gewinnt!`;
    },
    // Seil gleitet zur neuen Lage, alle Figuren ziehen mit
    async animiere({svg, z, i, tempo, daten, setzeFigur}) {
      const e = z.ergebnis || {}, n = daten.spieler.length;
      const alt = tz.seil, neu = e.seil != null ? e.seil : alt;
      const f = figuren => { for (let k = 0; k < n; k++) setzeFigur(k, this.figurXY(0, k)); };
      const w = e.nach - e.von;
      const xy = this.figurXY(0, i);
      const plus = el('text', {x: xy.x, y: xy.y - 50, 'text-anchor': 'middle', 'font-size': 48, 'font-weight': 700,
        fill: w ? '#fff' : '#ffcdd2', stroke: TZ_FARBE[tz.teams[i] || 0], 'stroke-width': 7, 'paint-order': 'stroke'}, svg);
      plus.textContent = w ? `+${w}` : '0';
      const schritte = 24;
      for (let k = 1; k <= schritte; k++) {
        const u = k / schritte, s = alt + (neu - alt) * (1 - Math.pow(1 - u, 3));
        tzSeilSetzen(s);
        f();
        plus.setAttribute('y', xy.y - 50 - 40 * u);
        plus.setAttribute('opacity', 1 - u * .6);
        await sleep(35 / tempo);
      }
      await sleep(250 / tempo);
      plus.remove();
      tzSeilSetzen(neu);
    },
  };

  // --------------------------------------------------------------------------
  // Turmbau: zwei Burgtürme (Rot links, Blau rechts) aus Reihen zu je 5
  // Steinen. Gesetzte Steine kommen aus den Zügen (ergebnis.stein =
  // [Mannschaft, Reihe, Platz]), so stimmt es auch in der Wiedergabe.
  // --------------------------------------------------------------------------
  const TB = {cx: [300, 900], basis: 760, sockel: 846, sw: 74, breite: 5};
  const tb = {teams: [], idx: [], anz: [1, 1], h: 56, steine: [[], []], kopf: [], fahne: [], zinnen: [], hoehe: 10};
  const tbX = (t, k) => TB.cx[t] - (TB.breite * TB.sw) / 2 + k * TB.sw;
  const tbY = r => TB.basis - (r + 1) * tb.h;
  function tbStein(t, r, k, art) {
    const st = tb.steine[t][r] && tb.steine[t][r][k];
    if (!st) return;
    const f = {fest: ['#9e9e9e', '#424242', 1, '#212121'], aktuell: ['rgba(255,248,231,.18)', '#fff8e7', 1, '#fff8e7'],
      offen: ['rgba(255,255,255,.05)', 'rgba(255,255,255,.35)', .55, 'rgba(255,255,255,.55)']}[art];
    st.r.setAttribute('fill', f[0]);
    st.r.setAttribute('stroke', f[1]);
    st.r.setAttribute('stroke-dasharray', art === 'fest' ? '' : '8 6');
    st.r.setAttribute('stroke-width', art === 'aktuell' ? 4 : 3);
    st.g.setAttribute('opacity', f[2]);
    st.t.setAttribute('fill', f[3]);
    st.band.setAttribute('opacity', art === 'fest' ? .9 : 0);
  }

  const turmbau = {
    viewBox: '0 0 1200 1000',
    eigeneSpuren: true,
    rundenGesamt: true,
    zeichne(svg, brett, n, daten) {
      const o = (daten && daten.optionen) || {};
      tb.teams = Array.from({length: n}, (_, i) => (o.teams || [])[i] != null ? o.teams[i] : i % 2);
      const z = [0, 0];
      tb.idx = tb.teams.map(t => z[t]++);
      tb.anz = z.map(x => Math.max(1, x));
      const reihen = brett.reihen || [];
      tb.hoehe = brett.hoehe || reihen.length || 10;
      tb.h = Math.min(68, 540 / tb.hoehe);
      const defs = el('defs', {}, svg);
      const him = el('linearGradient', {id: 'tb-him', x1: 0, y1: 0, x2: 0, y2: 1}, defs);
      el('stop', {offset: 0, 'stop-color': '#283593'}, him);
      el('stop', {offset: .55, 'stop-color': '#7986cb'}, him);
      el('stop', {offset: 1, 'stop-color': '#ffcc80'}, him);
      el('rect', {width: 1200, height: 1000, rx: 30, fill: 'url(#tb-him)'}, svg);
      el('circle', {cx: 600, cy: 120, r: 46, fill: '#fff9c4', opacity: .85}, svg);
      // Berge, Wiese, Burgweg
      el('path', {d: 'M0 700 L160 560 L300 660 L470 520 L640 650 L820 540 L1000 640 L1200 560 V1000 H0 Z', fill: '#5c6bc0', opacity: .55}, svg);
      el('path', {d: 'M0 800 Q300 760 600 790 T1200 780 V1000 H0 Z', fill: '#689f38'}, svg);
      el('path', {d: `M0 ${TB.sockel} H1200 V1000 H0 Z`, fill: '#558b2f'}, svg);
      el('path', {d: 'M560 1000 L590 850 H610 L640 1000 Z', fill: '#a1887f', opacity: .8}, svg);
      const breit = TB.breite * TB.sw;
      [0, 1].forEach(t => {
        const cx = TB.cx[t], oben = tbY(tb.hoehe - 1);
        // Mauer-Silhouette des fertigen Turms (geplant)
        el('rect', {x: cx - breit / 2 - 14, y: oben - 8, width: breit + 28, height: TB.basis - oben + 8, rx: 6,
          fill: 'rgba(30,30,50,.35)', stroke: 'rgba(255,255,255,.25)', 'stroke-width': 3, 'stroke-dasharray': '10 8'}, svg);
        // Zinnen (erscheinen, wenn der Turm fertig ist)
        const zin = el('g', {opacity: .18}, svg);
        for (let k = 0; k < 7; k++) {
          const zw = (breit + 28) / 7;
          if (k % 2 === 0) el('rect', {x: cx - breit / 2 - 14 + k * zw, y: oben - 52, width: zw, height: 46, fill: '#9e9e9e', stroke: '#424242', 'stroke-width': 3}, zin);
        }
        el('rect', {x: cx - breit / 2 - 14, y: oben - 12, width: breit + 28, height: 12, fill: '#757575'}, zin);
        tb.zinnen[t] = zin;
        // Fahne
        const fa = el('g', {opacity: 0}, svg);
        el('line', {x1: cx, y1: oben - 52, x2: cx, y2: oben - 118, stroke: '#3e2723', 'stroke-width': 6}, fa);
        el('path', {d: `M${cx} ${oben - 118} l80 20 l-80 20 Z`, fill: TZ_FARBE[t], stroke: '#fff', 'stroke-width': 3}, fa);
        tb.fahne[t] = fa;
        // Steine
        tb.steine[t] = reihen.slice(0, tb.hoehe).map((reihe, r) => reihe.map((v, k) => {
          const g = el('g', {}, svg);
          const x = tbX(t, k) + 3, y = tbY(r) + 3, w = TB.sw - 6, h = tb.h - 6;
          const rr = el('rect', {x, y, width: w, height: h, rx: 7}, g);
          const band = el('rect', {x: x + 4, y: y + 4, width: w - 8, height: 6, rx: 3, fill: TZ_FARBE[t]}, g);
          const tx = el('text', {x: x + w / 2, y: y + h / 2 + Math.min(14, h * .28), 'text-anchor': 'middle',
            'font-size': Math.min(36, h * .7), 'font-weight': 700}, g);
          tx.textContent = v;
          return {g, r: rr, t: tx, band};
        }));
        // Sockel mit Tor und Kopfzeile
        el('rect', {x: cx - breit / 2 - 22, y: TB.basis, width: breit + 44, height: TB.sockel - TB.basis, fill: '#6d6d6d', stroke: '#424242', 'stroke-width': 4}, svg);
        for (let k = 1; k < 6; k++) el('line', {x1: cx - breit / 2 - 22 + k * (breit + 44) / 6, y1: TB.basis, x2: cx - breit / 2 - 22 + k * (breit + 44) / 6, y2: TB.sockel, stroke: '#4a4a4a', 'stroke-width': 3}, svg);
        el('line', {x1: cx - breit / 2 - 22, y1: (TB.basis + TB.sockel) / 2, x2: cx + breit / 2 + 22, y2: (TB.basis + TB.sockel) / 2, stroke: '#4a4a4a', 'stroke-width': 3}, svg);
        el('path', {d: `M${cx - 32} ${TB.sockel} v-44 a32 32 0 0 1 64 0 v44 Z`, fill: '#4e342e', stroke: '#212121', 'stroke-width': 4}, svg);
        tb.kopf[t] = el('text', {x: cx, y: 64, 'text-anchor': 'middle', 'font-size': 36, 'font-weight': 700, fill: '#fff',
          stroke: TZ_FARBE[t], 'stroke-width': 7, 'paint-order': 'stroke'}, svg);
      });
    },
    aktualisiere(svg, daten, zuege) {
      const gesetzt = [new Set(), new Set()];
      zuege.forEach(z => { const s = (z.ergebnis || {}).stein; if (s) gesetzt[s[0]].add(s[1] + ':' + s[2]); });
      [0, 1].forEach(t => {
        const rows = tb.steine[t] || [];
        let aktuell = rows.findIndex((row, r) => row.some((_, k) => !gesetzt[t].has(r + ':' + k)));
        if (aktuell < 0) aktuell = rows.length;
        rows.forEach((row, r) => row.forEach((_, k) => tbStein(t, r, k, gesetzt[t].has(r + ':' + k) ? 'fest' : r === aktuell ? 'aktuell' : 'offen')));
        const fertig = aktuell >= rows.length;
        tb.zinnen[t].setAttribute('opacity', fertig ? 1 : .18);
        tb.fahne[t].setAttribute('opacity', fertig ? 1 : 0);
        tb.kopf[t].textContent = `${TZ_NAME[t]}: ${gesetzt[t].size} Steine · ${fertig ? 'fertig!' : `Reihe ${aktuell + 1}/${tb.hoehe}`}`;
      });
    },
    figurXY(f, i) {
      const t = tb.teams[i] || 0, k = tb.idx[i] || 0, c = tb.anz[t];
      const gap = Math.min(80, 420 / c);
      return {x: TB.cx[t] + (k - (c - 1) / 2) * gap, y: TB.sockel + 64, r: 28};
    },
    weg() { return null; },
    feldText(f) { return `${f || 0} ${f === 1 ? 'Stein' : 'Steine'}`; },
    rolle(i) { return (tb.teams[i] || 0) ? '🔵 ' : '🔴 '; },
    figurZusatz(g, i) {
      el('circle', {r: 38, fill: 'none', stroke: TZ_FARBE[tb.teams[i] || 0], 'stroke-width': 6}, g);
    },
    endeTitel(daten) {
      const pl = (daten.zustand || {}).platz || [];
      if (pl.length && pl.every(p => p === 1)) return '🤝 Unentschieden!';
      const s = pl.findIndex(p => p === 1);
      return `🏰 Mannschaft ${TZ_NAME[tb.teams[s] || 0]} gewinnt!`;
    },
    // Stein fliegt vom Schützen in den Turm; passt nicht: rotes ✗ mit Wert
    async animiere({svg, z, i, tempo}) {
      const e = z.ergebnis || {}, von = this.figurXY(0, i);
      if (!e.stein) {
        const k = el('text', {x: von.x, y: von.y - 50, 'text-anchor': 'middle', 'font-size': 46, 'font-weight': 700, fill: '#ffcdd2',
          stroke: '#b71c1c', 'stroke-width': 6, 'paint-order': 'stroke'}, svg);
        k.textContent = `✗ ${z.wert || 0}`;
        for (let n = 0; n < 20; n++) { k.setAttribute('y', von.y - 50 - n * 2); await sleep(40 / tempo); }
        k.remove();
        return;
      }
      const [t, r, k] = e.stein;
      const ziel = {x: tbX(t, k) + TB.sw / 2, y: tbY(r) + tb.h / 2};
      const g = el('g', {}, svg);
      el('rect', {x: -(TB.sw - 6) / 2, y: -(tb.h - 6) / 2, width: TB.sw - 6, height: tb.h - 6, rx: 7, fill: '#9e9e9e', stroke: '#424242', 'stroke-width': 3}, g);
      const tx = el('text', {'text-anchor': 'middle', y: Math.min(14, tb.h * .28), 'font-size': Math.min(36, tb.h * .7), 'font-weight': 700, fill: '#212121'}, g);
      tx.textContent = z.wert;
      const schritte = 26;
      for (let n = 0; n <= schritte; n++) {
        const u = n / schritte, bog = Math.sin(Math.PI * u) * 140;
        g.setAttribute('transform', `translate(${von.x + (ziel.x - von.x) * u} ${von.y + (ziel.y - von.y) * u - bog})`);
        await sleep(28 / tempo);
      }
      g.remove();
      tbStein(t, r, k, 'fest');
      await sleep(250 / tempo);
    },
  };

  const SPIELE = {schlammrennen, pferderennen, fuchsjagd, ringkampf, tauziehen, turmbau};

  // --------------------------------------------------------------------------
  // Anzeige
  // --------------------------------------------------------------------------
  function starte(root, opts) {
    const st = document.createElement('style');
    st.textContent = CSS;
    document.head.appendChild(st);
    root.innerHTML = `<div class="sp-root${opts.nurBrett ? ' nur-brett' : ''}"><div class="sp-brett"></div><div class="sp-seite">
      <div><div class="sp-titel"></div><div class="sp-unter"></div></div>
      <div class="sp-dran"></div><div class="sp-liste"></div>
      <div class="sp-log"></div><div class="sp-steuer"></div></div></div>`;
    const $ = s => root.querySelector(s);
    let daten = null, spiel = null, svg = null, figuren = [], pos = [], gezeigt = 0, laeuft = false;
    let pausiert = []; // Wiedergabe: aus den Ereignissen mitgeführt
    let wiedergabe = !!opts.wiedergabe, wgPause = false, wgTempo = 1, tempo = 1, endeGezeigt = false;

    function aufbauen() {
      spiel = SPIELE[daten.typ];
      $('.sp-brett').innerHTML = '';
      if (!spiel) { $('.sp-brett').innerHTML = `<div class="sp-leer">Unbekanntes Spiel „${esc(daten.typ)}“</div>`; return; }
      svg = el('svg', {viewBox: spiel.viewBox}, $('.sp-brett'));
      spiel.zeichne(svg, daten.brett, daten.spieler.length, daten);
      const lage = el('g', {}, svg);
      figuren = daten.spieler.map((p, i) => {
        const g = el('g', {}, lage);
        const puls = el('circle', {r: 0, fill: 'none', stroke: '#ffd54f', 'stroke-width': 7}, g);
        el('circle', {r: 30, fill: 'rgba(0,0,0,.35)', cx: 4, cy: 6}, g);
        const k = el('circle', {r: 30, fill: p.farbe, stroke: '#fff', 'stroke-width': 5}, g);
        const t = el('text', {'text-anchor': 'middle', y: 9, 'font-size': 26, 'font-weight': 700, fill: '#fff',
          stroke: '#000', 'stroke-width': 3, 'paint-order': 'stroke'}, g);
        t.textContent = kuerzel(p.name);
        if (spiel.figurZusatz) spiel.figurZusatz(g, i, daten);
        return {g, k, t, puls};
      });
    }

    function setzeFigur(i, xy) {
      const f = figuren[i];
      if (!f) return;
      f.g.setAttribute('transform', `translate(${xy.x} ${xy.y}) scale(${xy.r / 30})`);
    }
    const istPausiert = i => wiedergabe ? !!pausiert[i]
      : !!(daten.zustand && !daten.zustand.ende && (daten.zustand.pausiert || [])[i]);
    function stelleAlle() {
      const n = daten.spieler.length;
      if (spiel.aktualisiere) spiel.aktualisiere(svg, daten, gueltig().slice(0, gezeigt), pos);
      // Figuren im Ziel nebeneinander statt übereinander
      let imZiel = 0;
      pos.forEach((f, i) => {
        const ziel = (daten.brett.felder || 100);
        setzeFigur(i, spiel.figurXY(f, f >= ziel && !spiel.eigeneSpuren ? imZiel++ : i, n, daten.brett));
      });
      // wer dran ist, nach oben
      const d = aktuellDran();
      figuren.forEach((f, i) => {
        f.g.setAttribute('opacity', istPausiert(i) ? .45 : 1);
        f.puls.setAttribute('class', i === d ? 'sp-puls' : '');
        f.puls.setAttribute('r', i === d ? 34 : 0);
      });
      if (d >= 0 && figuren[d]) figuren[d].g.parentNode.appendChild(figuren[d].g);
    }

    // Folge der Anzeige: gewertete Schüsse und Ereignisse der Spielleitung
    // (Pause, Fortsetzen, Standwechsel, Wertung); alte Daten ohne "art" = Schuss
    const istSchuss = z => !z.art || z.art === 'schuss';
    const EREIGNIS = {pause: '⏸', weiter: '▶', stand: '⇄', freigabe: '🔓', ende: '🏁', unterbrechen: '⏹', fortsetzen: '▶'};
    const gueltig = () => daten.zuege.filter(z => !z.zurueckgenommen && (istSchuss(z) ? z.gewertet : !!EREIGNIS[z.art]));
    function aktuellDran() {
      if (!daten) return -1;
      if (wiedergabe) {
        const g = gueltig();
        for (let k = gezeigt; k < g.length; k++) if (istSchuss(g[k])) return g[k].spieler_nr;
        return -1;
      }
      if (daten.status === 'unterbrochen') return -1;
      return daten.zustand && daten.zustand.dran != null && !daten.zustand.ende ? daten.zustand.dran : -1;
    }

    async function animiere(z) {
      const e = z.ergebnis || {};
      const i = e.spieler != null ? e.spieler : z.spieler_nr;
      const n = daten.spieler.length;
      let von = e.von;
      figuren[i] && figuren[i].g.parentNode.appendChild(figuren[i].g);
      if (spiel.animiere) {
        await spiel.animiere({svg, z, i, tempo, daten, pos, setzeFigur});
        pos[i] = e.nach;
        return;
      }
      let vorher = '';
      for (const s of e.pfad || []) {
        if (s.a === 'zurueck' && vorher !== 'zurueck') await sleep(450 / tempo); // Rückwärtszug absetzen
        vorher = s.a;
        const w = spiel.weg(von, s.f, s.a, daten.brett);
        if (w) {
          for (const p of w.pts) { setzeFigur(i, {x: p.x, y: p.y, r: p.r || 32}); await sleep(w.ms / tempo); }
        } else {
          setzeFigur(i, spiel.figurXY(s.f, i, n, daten.brett));
          await sleep((s.a === 'sprung' ? 320 : 230) / tempo);
        }
        von = s.f;
      }
      pos[i] = e.nach;
    }

    async function abspielen() {
      if (laeuft) return;
      laeuft = true;
      try {
        while (true) {
          const g = gueltig();
          if (gezeigt >= g.length || (wiedergabe && wgPause)) break;
          const z = g[gezeigt];
          if (!istSchuss(z)) {
            // Ereignis: nur Seitenleiste aktualisieren
            if (z.art === 'pause' || z.art === 'weiter') pausiert[z.spieler_nr] = z.art === 'pause';
            gezeigt++;
            stelleAlle();
            seiteZeichnen();
            if (wiedergabe) await sleep(700 / wgTempo);
            continue;
          }
          // live: bei Rückstand (mehrere neue Züge) schneller aufholen
          const rueck = g.length - gezeigt;
          tempo = wiedergabe ? wgTempo : (rueck > 1 ? Math.min(rueck * 1.5, 8) : 1);
          seiteZeichnen(z);
          await animiere(z);
          gezeigt++;
          stelleAlle();
          seiteZeichnen();
          await sleep((wiedergabe ? 900 : 1200) / tempo);
        }
      } finally { laeuft = false; }
      endeZeigen();
    }

    function endeZeigen() {
      const alt = root.querySelector('.sp-ende');
      const fertig = daten.zustand && daten.zustand.ende && gezeigt >= gueltig().length;
      if (!fertig) { if (alt) alt.remove(); endeGezeigt = false; return; }
      if (endeGezeigt) return;
      endeGezeigt = true;
      const pl = daten.zustand.platz || [];
      const reihe = daten.spieler.map((p, i) => ({p, pl: pl[i] || 99})).sort((a, b) => a.pl - b.pl);
      const d = document.createElement('div');
      d.className = 'sp-ende';
      d.innerHTML = `<div class="k"><h2>${spiel && spiel.endeTitel ? spiel.endeTitel(daten) : '🏆 Gewonnen!'}</h2>${reihe.slice(0, 3).map(r =>
        `<div class="p"><span>${['🥇', '🥈', '🥉'][r.pl - 1] || r.pl + '.'}</span>
         <span class="pt" style="display:inline-block;width:3vh;height:3vh;border-radius:50%;background:${r.p.farbe};border:.3vh solid #3e2723"></span>
         ${esc(r.p.name)}</div>`).join('')}</div>`;
      d.onclick = () => d.remove();
      root.appendChild(d);
      setTimeout(() => d.remove(), wiedergabe ? 60000 : 25000);
    }

    const startPos = () => daten.spieler.map((_, i) => spiel && spiel.start ? spiel.start(i, daten.brett) : 0);
    const rolle = i => spiel && spiel.rolle ? spiel.rolle(i) : '';
    function seiteZeichnen(aktiv) {
      const o = daten.optionen || {};
      $('.sp-titel').textContent = daten.name;
      const zusatz = [wertText(o)];
      if (o.vorsprung) zusatz.push(`Fuchs ${o.vorsprung} Felder Vorsprung`);
      if (o.laenge) zusatz.push(`${o.laenge} Felder`);
      if (o.hindernisse) zusatz.push(o.hindernisse === 'flach' ? 'Flachrennen' : `Hindernisrennen (Hürde ab ${o.huerde || 3})`);
      if (o.ziel) zusatz.push(o.ziel === 'genau' ? 'Ziel genau treffen' : 'Ziel erreichen genügt');
      if (o.vorrat) zusatz.push(`Vorrat ${o.vorrat} je Wert`);
      else if (o.faktor) zusatz.push(`Vorrat ${o.faktor}× Spielerzahl`);
      if (o.hoehe) zusatz.push(`Turm ${o.hoehe} Reihen, Steine ab ${o.minwert || 1}`);
      else if (o.minwert > 1) zusatz.push(`zählt ab ${o.minwert}`);
      if (o.markierung) zusatz.push(`Markierung bei ${o.markierung}`);
      if (o.runden) zusatz.push(spiel && spiel.rundenGesamt ? `${o.runden} ${o.runden === 1 ? 'Runde' : 'Runden'}`
        : `nach Zieleinlauf noch ${o.runden} ${o.runden === 1 ? 'Runde' : 'Runden'}`);
      if (daten.status === 'abgebrochen') zusatz.push('abgebrochen');
      if (wiedergabe) zusatz.unshift('Wiedergabe');
      $('.sp-unter').textContent = (daten.typ_name !== daten.name ? daten.typ_name + ' · ' : '') + zusatz.join(' · ');
      const d = aktiv ? (aktiv.ergebnis || {}).spieler : aktuellDran();
      const dr = $('.sp-dran');
      const zs = daten.zustand || {};
      const runde = !wiedergabe && zs.runde && o.runden && !zs.ende
        ? `<div class="sp-runde">${spiel && spiel.rundenGesamt ? `🎯 Runde ${zs.runde} von ${o.runden}`
          : `🏁 Runde ${zs.runde} von ${o.runden} nach dem ersten Zieleinlauf`}</div>` : '';
      if (aktiv) {
        const p = daten.spieler[d];
        dr.innerHTML = `${esc(p.name)} schießt <b>${fmtSchuss(aktiv)} → ${zugText(aktiv)}</b>${esc((aktiv.ergebnis || {}).text || '')}`;
      } else if (daten.status === 'unterbrochen' && !wiedergabe && !zs.ende) {
        dr.innerHTML = '<b>⏸ Spiel unterbrochen</b>es geht später weiter';
      } else if (d >= 0) {
        const p = daten.spieler[d];
        dr.innerHTML = `Am Zug:<b><span style="color:${p.farbe};text-shadow:0 0 2px #3e2723">●</span> ${rolle(d)}${esc(p.name)}</b>Stand ${p.lane_no}${runde}`;
      } else if (daten.status === 'vorbereitet') {
        dr.innerHTML = '<b>Gleich geht’s los!</b>';
      } else if (daten.status === 'laeuft' && !zs.ende && !wiedergabe) {
        dr.innerHTML = '<b>⏸ Pause</b>alle übrigen Spieler sind pausiert' + runde;
      } else {
        dr.innerHTML = '<b>Spiel beendet</b>';
      }
      const pl = (daten.zustand && daten.zustand.platz) || [];
      $('.sp-liste').innerHTML = daten.spieler.map((p, i) => {
        const f = pos[i] || 0, platz = pl[i] && gezeigt >= gueltig().length ? pl[i] : 0;
        const ziel = f >= (daten.brett.felder || 100);
        const ps = istPausiert(i) && !platz;
        return `<div class="sp-sp${i === d ? ' dran' : ''}${ps ? ' pause' : ''}"><span class="pt" style="background:${p.farbe}">${esc(kuerzel(p.name))}</span>
          <span class="nm">${rolle(i)}${esc(p.name)}<div class="st">Stand ${p.lane_no} · ${p.scheibe}</div></span>
          <span class="fd">${ps ? '⏸ ' : ''}${platz && (ziel || daten.zustand.ende) ? platz + '. Platz' : spiel ? spiel.feldText(f, daten.brett) : f}</span></div>`;
      }).join('');
      // letzte Züge
      let liste = daten.zuege.filter(z => !z.zurueckgenommen);
      if (wiedergabe) {
        const g = gueltig().slice(0, gezeigt + (aktiv ? 1 : 0));
        liste = g;
      }
      const letzte = liste.slice(-8).reverse();
      $('.sp-log').innerHTML = '<h3>Letzte Schüsse</h3>' + letzte.map(z => {
        if (!istSchuss(z)) {
          const p = daten.spieler[z.spieler_nr];
          return `<div class="z ev"><span class="d" style="background:${p ? p.farbe : 'transparent'}"></span>${EREIGNIS[z.art] || ''} ${esc((z.ergebnis || {}).text || '')}</div>`;
        }
        if (!z.gewertet) return `<div class="z nein"><span class="d"></span>Stand ${z.lane_no}: ${fmtSchuss(z)} – ${esc((z.ergebnis || {}).text || 'nicht gewertet')}</div>`;
        const p = daten.spieler[z.spieler_nr] || {name: '?', farbe: '#999'};
        return `<div class="z"><span class="d" style="background:${p.farbe}"></span><span><b>${esc(p.name)}</b> ${fmtSchuss(z)}: ${esc((z.ergebnis || {}).text || '')}</span></div>`;
      }).join('');
    }

    function steuerung() {
      const s = $('.sp-steuer');
      if (!wiedergabe) { s.style.display = 'none'; return; }
      s.innerHTML = `<button data-a="neu" title="Von vorne">⏮</button><button data-a="pause">⏸</button>
        <select><option value="0.5">0,5×</option><option value="1" selected>1×</option><option value="2">2×</option><option value="4">4×</option></select>
        <span class="info"></span>`;
      s.querySelector('[data-a=neu]').onclick = () => {
        gezeigt = 0; pos = startPos(); pausiert = []; endeGezeigt = false;
        const e = root.querySelector('.sp-ende'); if (e) e.remove();
        stelleAlle(); seiteZeichnen(); wgPause = false; s.querySelector('[data-a=pause]').textContent = '⏸'; abspielen();
      };
      s.querySelector('[data-a=pause]').onclick = ev => {
        wgPause = !wgPause; ev.target.textContent = wgPause ? '▶' : '⏸';
        if (!wgPause) abspielen();
      };
      s.querySelector('select').onchange = ev => { wgTempo = parseFloat(ev.target.value) || 1; };
    }

    async function laden() {
      let neu;
      try {
        const r = await fetch(opts.url, {cache: 'no-store'});
        if (!r.ok) throw new Error(r.status);
        neu = await r.json();
      } catch (e) { return; }
      if (neu && neu.neu_laden) { location.reload(); return; }
      if (!neu || !neu.id) {
        $('.sp-brett').innerHTML = '<div class="sp-leer">Kein Spiel gewählt.</div>';
        return;
      }
      const erst = !daten || daten.id !== neu.id;
      daten = neu;
      if (erst) {
        aufbauen();
        pos = startPos();
        if (!wiedergabe) {
          // live: aktuellen Stand sofort zeigen, nur neue Züge animieren
          pos = (daten.zustand && daten.zustand.pos) ? daten.zustand.pos.slice() : pos;
          gezeigt = gueltig().length;
        }
        steuerung();
      } else if (!wiedergabe && gueltig().length < gezeigt) {
        // Zug zurückgenommen: ohne Animation auf den neuen Stand springen
        gezeigt = gueltig().length;
        pos = daten.zustand.pos.slice();
        endeGezeigt = false;
      }
      if (!spiel) return;
      if (!laeuft) { stelleAlle(); seiteZeichnen(); }
      abspielen();
    }

    laden();
    if (!wiedergabe) setInterval(laden, opts.intervall || 1500);
  }

  window.SpielAnzeige = {starte, SPIELE};
})();
