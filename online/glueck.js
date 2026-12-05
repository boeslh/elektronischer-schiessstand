// ============================================================================
// glueck.js – Zeichnung einer Glücksscheibe (Katalog: glueck.go, kommt als
// "glueck" in /api/sessions/{id}/target-geometry). Gleiche Funktion wie in
// standpc/web/index.html – Änderungen in beiden Dateien nachziehen.
//
// Koordinaten in mm, y nach oben -> SVG-y gespiegelt. Reihenfolge:
// Hintergrund, Orientierungskreuz, Ziele, Deko, Werte, Uhr-Marken,
// Frontblende (alles außerhalb des Kreises Ø 170 mm abgedeckt).
// ============================================================================
const GLUECK_NS = 'http://www.w3.org/2000/svg';
function drawGlueck(svg, t, opts) {
  opts = opts || {};
  const add = (tag, attrs) => {
    const e = document.createElementNS(GLUECK_NS, tag);
    for (const k in attrs) e.setAttribute(k, attrs[k]);
    svg.appendChild(e);
    return e;
  };
  const el = (s) => {
    let e;
    if (s.k === 'c') {
      e = document.createElementNS(GLUECK_NS, 'circle');
      e.setAttribute('cx', s.x || 0); e.setAttribute('cy', -(s.y || 0)); e.setAttribute('r', s.r);
    } else if (s.k === 'p' || s.k === 'l') {
      e = document.createElementNS(GLUECK_NS, s.k === 'p' ? 'polygon' : 'polyline');
      e.setAttribute('points', s.pts.map(p => p[0].toFixed(2) + ',' + (-p[1]).toFixed(2)).join(' '));
    } else if (s.k === 't') {
      e = document.createElementNS(GLUECK_NS, 'text');
      e.setAttribute('x', s.x || 0); e.setAttribute('y', -(s.y || 0));
      e.setAttribute('font-size', s.fs); e.setAttribute('text-anchor', 'middle');
      e.setAttribute('dominant-baseline', 'central'); e.setAttribute('font-family', 'sans-serif');
      e.setAttribute('font-weight', '700'); e.setAttribute('pointer-events', 'none');
      e.textContent = s.text;
    } else return null;
    e.setAttribute('fill', s.fill || 'none');
    if (s.stroke) { e.setAttribute('stroke', s.stroke); e.setAttribute('stroke-width', s.sw || 0.3); }
    svg.appendChild(e);
    return e;
  };
  const W = t.window_r || 85;
  for (const s of t.bg || []) el(s);
  if (t.orient) {
    for (const [x1, y1, x2, y2] of [[-W, 0, W, 0], [0, -W, 0, W]])
      add('line', {x1, y1, x2, y2, stroke: 'rgba(0,0,0,.25)', 'stroke-width': 0.3, 'stroke-dasharray': '2 2'});
  }
  for (const z of t.zones) el(z.shape);
  for (const s of t.fg || []) el(s);
  if (!opts.hideValues) for (const z of t.zones) if (z.label) el(z.label);
  if (t.orient) {
    for (let i = 0; i < 12; i++) {
      const a = i * Math.PI / 6, L = i % 3 === 0 ? 9 : 4.5;
      add('line', {x1: W * Math.sin(a), y1: -W * Math.cos(a), x2: (W - L) * Math.sin(a), y2: -(W - L) * Math.cos(a),
        stroke: '#555', 'stroke-width': i % 3 === 0 ? 0.9 : 0.6});
    }
  }
  const B = W + 400;
  add('path', {d: `M${-B},${-B}H${B}V${B}H${-B}Z M${W},0A${W},${W} 0 1,0 ${-W},0A${W},${W} 0 1,0 ${W},0Z`,
    fill: '#3b3b3b', 'fill-rule': 'evenodd'});
  add('circle', {r: W, fill: 'none', stroke: '#1a1a1a', 'stroke-width': 0.8});
}
