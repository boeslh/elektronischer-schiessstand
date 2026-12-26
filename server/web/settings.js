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

// laneSeenAgeS: Alter der letzten Meldung des Stand-PC in Sekunden (null =
// nie gemeldet). Bevorzugt live_age_ms, das der Server selbst rechnet - so
// spielt die Uhr des Browsers keine Rolle. l._fetched (Date.now() beim Abruf,
// optional) rechnet die seitdem vergangene Zeit dazu.
function laneSeenAgeS(l) {
  if (!l || !l.live_last_seen) return null;
  if (l.live_age_ms != null) {
    return l.live_age_ms / 1000 + (l._fetched ? (Date.now() - l._fetched) / 1000 : 0);
  }
  return Date.now() / 1000 - l.live_last_seen;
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
  const age = laneSeenAgeS(l);
  if (age === null || age > 10) return 'offline';
  if (l.frame === 'ok') return 'ok';
  if (l.frame === 'none') return 'none';
  return 'unknown';
}

// laneConnDot: Statuspunkt fuer Stand-PC und Messrahmen zusammen
// (Standsteuerung, Stand-Leisten bei Wettkampf und Preisschiessen)
//   gray   Stand-PC hat sich nie gemeldet (bzw. virtueller Stand)
//   red    keine Verbindung zum Stand-PC
//   yellow Stand-PC OK, kein Messrahmen
//   green  Stand-PC und Messrahmen OK (bzw. Stand-PC vor 1.2.2 ohne Angabe)
function laneConnDot(l) {
  if (l.virtual) return {cls: 'gray', title: 'Virtueller Stand (manuelle Erfassung)'};
  const age = laneSeenAgeS(l);
  if (age === null) return {cls: 'gray', title: 'Stand-PC hat sich noch nie gemeldet'};
  if (age > 10) return {cls: 'red', title: `Keine Verbindung zum Stand-PC (letzte Meldung vor ${Math.round(age)} s)`};
  if (l.frame === 'none') return {cls: 'yellow', title: 'Stand-PC verbunden, kein Messrahmen'};
  if (l.frame === 'ok') return {cls: 'green', title: 'Stand-PC und Messrahmen verbunden'};
  return {cls: 'green', title: 'Stand-PC verbunden (Messrahmen unbekannt – ältere Stand-PC-Version)'};
}
const LANE_DOT_COLOR = {gray: '#555', red: '#e04040', yellow: '#e0b23a', green: '#3dcc6e'};
// laneConnDotHtml: Punkt als Inline-Element (z.B. neben "Stand N")
function laneConnDotHtml(l) {
  const d = laneConnDot(l), c = LANE_DOT_COLOR[d.cls];
  const t = String(d.title).replace(/"/g, '&quot;');
  return `<span class="lane-dot lane-dot-${d.cls}" title="${t}" style="display:inline-block;width:9px;height:9px;border-radius:50%;` +
    `background:${c};${d.cls === 'gray' ? '' : `box-shadow:0 0 4px ${c}88;`}vertical-align:middle;margin-left:6px;cursor:help;flex:none"></span>`;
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
