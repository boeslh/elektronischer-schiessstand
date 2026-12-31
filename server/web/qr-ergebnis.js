// qr-ergebnis.js – QR-Code eines Ergebnisses fuer die App „My Shootings“
// (GET /api/sessions/{id}/qr.svg) als Overlay. Gleiches Format wie die
// Ergebnis-Ausgabe am Stand (ergebnis_ausgabe.go buildResultQR).
async function showResultQR(sessionId, title) {
  let ov = document.getElementById('qr-erg-ov');
  if (!ov) {
    ov = document.createElement('div');
    ov.id = 'qr-erg-ov';
    ov.style.cssText = 'position:fixed;inset:0;background:rgba(0,0,0,.7);z-index:1000;display:flex;align-items:center;justify-content:center';
    ov.innerHTML = `<div style="background:#1a1f27;color:#e6e6e6;border:1px solid #2c333d;border-radius:10px;padding:18px 20px;text-align:center;max-width:94vw">
      <div id="qr-erg-title" style="font-weight:600;margin-bottom:10px"></div>
      <div id="qr-erg-body"></div>
      <div style="font-size:12px;color:#8a94a3;margin:10px 0">Mit der App „My Shootings“ → QR-Code scannen</div>
      <button type="button" id="qr-erg-close" style="background:none;border:1px solid #2c333d;color:#e6e6e6;border-radius:6px;padding:6px 16px;cursor:pointer">Schließen</button></div>`;
    document.body.appendChild(ov);
    const zu = () => { ov.style.display = 'none'; };
    ov.addEventListener('click', e => { if (e.target === ov) zu(); });
    ov.querySelector('#qr-erg-close').onclick = zu;
    document.addEventListener('keydown', e => { if (e.key === 'Escape' && ov.style.display !== 'none') zu(); });
  }
  ov.querySelector('#qr-erg-title').textContent = title || 'QR-Code für die App';
  const body = ov.querySelector('#qr-erg-body');
  body.textContent = 'Lade …';
  ov.style.display = 'flex';
  try {
    const r = await fetch('/api/sessions/' + encodeURIComponent(sessionId) + '/qr.svg', { cache: 'no-store' });
    const t = await r.text();
    if (!r.ok) { body.innerHTML = ''; const d = document.createElement('div'); d.style.color = '#ff6b6b'; d.textContent = t.trim() || ('Fehler ' + r.status); body.appendChild(d); return; }
    const img = new Image();
    img.alt = 'QR-Code';
    img.style.cssText = 'width:min(440px,80vh,86vw);aspect-ratio:1;background:#fff;display:block;border-radius:4px';
    img.src = URL.createObjectURL(new Blob([t], { type: 'image/svg+xml' }));
    body.innerHTML = ''; body.appendChild(img);
  } catch (e) { body.textContent = e.message; }
}
