// Einstellungen – in localStorage gespeichert, von allen Seiten lesbar.
const SETTINGS_KEY = 'schiessstand_settings';
const SETTINGS_DEFAULTS = { pageSize: 50, laneFrom: 1, laneTo: 99, hideNoFrame: false };

function getSettings() {
  try {
    const raw = localStorage.getItem(SETTINGS_KEY);
    return raw ? Object.assign({}, SETTINGS_DEFAULTS, JSON.parse(raw)) : { ...SETTINGS_DEFAULTS };
  } catch { return { ...SETTINGS_DEFAULTS }; }
}

function saveSettings(patch) {
  const cur = getSettings();
  localStorage.setItem(SETTINGS_KEY, JSON.stringify(Object.assign(cur, patch)));
}

// ── Messrahmen je Stand ────────────────────────────────────────────────────
// Der Stand-PC meldet mit dem Live-Status, ob ein Messrahmen (Platine mit
// Messsystem) erreichbar ist; /api/lanes liefert das als l.frame
// ("ok" | "none", leer = unbekannt). Ergebnis:
//   ok       Messrahmen verbunden
//   none     Stand-PC meldet, aber kein Messrahmen verbunden
//   offline  Stand-PC meldet sich nicht (> 10 s) - damit auch kein Messrahmen
//   unknown  Stand-PC meldet, teilt es aber nicht mit (Version vor 1.2.2)
//   virtual  virtueller Stand (manuelle Erfassung)
function laneFrameState(l) {
  if (!l) return 'unknown';
  if (l.virtual) return 'virtual';
  const seen = l.live_last_seen || 0;
  if (!seen || Date.now() / 1000 - seen > 10) return 'offline';
  if (l.frame === 'ok') return 'ok';
  if (l.frame === 'none') return 'none';
  return 'unknown';
}

// Kennzeichnung fuer Stand-Kacheln (leer, wenn nichts Sinnvolles zu sagen ist)
function laneFrameBadge(l) {
  const st = laneFrameState(l);
  const b = (color, text, title) =>
    `<span class="frame-badge frame-${st}" style="font-size:.68rem;font-weight:600;color:${color};white-space:nowrap" title="${title}">${text}</span>`;
  if (st === 'ok')      return b('#3dcc6e', '◉ Messrahmen', 'Messrahmen verbunden');
  if (st === 'none')    return b('#e05c5c', '○ kein Messrahmen', 'Am Stand-PC ist kein Messrahmen verbunden');
  if (st === 'offline') return b('#75879a', '○ Stand-PC offline', 'Der Stand-PC meldet sich nicht');
  return '';
}

// Reservierung fuer Selbstbedienung (Preisschiessen bzw. Wettkampf), fuer
// Auswahllisten: " (Preisschießen)" / " (Selbstbedienung)" / ""
function laneReservedNote(l) {
  if (!l.ps_selfservice_name) return '';
  return l.selfservice_kind === 'wk' ? ' (Selbstbedienung)' : ' (Preisschießen)';
}

// Hinweis fuer Auswahllisten (option-Text)
function laneFrameNote(l) {
  const st = laneFrameState(l);
  return st === 'none' ? ' (kein Messrahmen)' : st === 'offline' ? ' (Stand-PC offline)' : '';
}

// Einstellung "Stände ohne Messrahmen ausblenden": blendet Stände ohne
// verbundenen Messrahmen (auch Stand-PC offline) aus. Belegte Stände bleiben
// immer sichtbar, ebenso virtuelle Stände und Stände, deren Stand-PC den
// Messrahmen (noch) nicht meldet.
function laneOccupied(l) {
  return !!(l.session_id || l.ps_selfservice_name || l.shooter_name || l.teilnehmer_id || l.pending || l.needs_teilnehmer || l.belegt_sonst);
}
function laneHiddenNoFrame(l) {
  if (!getSettings().hideNoFrame || laneOccupied(l)) return false;
  const st = laneFrameState(l);
  return st === 'none' || st === 'offline';
}
