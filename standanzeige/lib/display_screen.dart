// Hauptanzeige: Kopfzeile, Scheibe, Ergebnisspalte. Querformat: Scheibe
// links, Ergebnisse rechts (wie im Browser). Hochformat (Handy): Scheibe oben,
// Ergebnisse darunter.

import 'dart:async';

import 'package:flutter/material.dart';

import 'display_state.dart';
import 'menus.dart';
import 'models.dart';
import 'settings.dart';
import 'target_painter.dart';
import 'theme.dart';

class DisplayScreen extends StatefulWidget {
  final DisplayState state;
  final AppSettings settings;
  final VoidCallback onOpenSettings;
  const DisplayScreen({super.key, required this.state, required this.settings, required this.onOpenSettings});

  @override
  State<DisplayScreen> createState() => _DisplayScreenState();
}

class _DisplayScreenState extends State<DisplayScreen> with WidgetsBindingObserver {
  StreamSubscription<void>? _psSub, _wkSub;
  DisplayState get st => widget.state;

  @override
  void initState() {
    super.initState();
    WidgetsBinding.instance.addObserver(this);
    _psSub = st.psOpenRequests.stream.listen((_) {
      if (mounted) openPsMenu(context, st, widget.settings.scale);
    });
    _wkSub = st.wkOpenRequests.stream.listen((_) {
      if (mounted) openWkMenu(context, st, widget.settings.scale);
    });
  }

  @override
  void dispose() {
    WidgetsBinding.instance.removeObserver(this);
    _psSub?.cancel();
    _wkSub?.cancel();
    super.dispose();
  }

  @override
  void didChangeAppLifecycleState(AppLifecycleState s) {
    // Nach Standby/Bildschirm aus: Verbindung sofort neu aufbauen statt auf
    // den Waechter zu warten.
    if (s == AppLifecycleState.resumed) {
      st.reconnect();
      enterFullscreen();
    }
  }

  @override
  Widget build(BuildContext context) {
    return Scaffold(
      backgroundColor: C.bg,
      body: ListenableBuilder(
        listenable: st,
        builder: (context, _) {
          final ui = Ui(st.fontSizes, widget.settings.scale);
          return Stack(children: [
            LayoutBuilder(builder: (context, box) {
              final landscape = box.maxWidth >= box.maxHeight;
              final gap = 8.0 * ui.k;
              final header0 = _Header(st: st, ui: ui, onOpenSettings: widget.onOpenSettings);
              final header = st.spiel == null
                  ? header0
                  : Column(mainAxisSize: MainAxisSize.min, children: [
                      header0,
                      SizedBox(height: gap),
                      _SpielBanner(sp: st.spiel!, ui: ui),
                    ]);
              final target = _Panel(child: _TargetView(st: st));
              if (landscape) {
                final sideW = (box.maxWidth * 0.30).clamp(260.0 * ui.k, 520.0 * ui.k);
                return Padding(
                  padding: EdgeInsets.all(gap),
                  child: Column(children: [
                    header,
                    SizedBox(height: gap),
                    Expanded(
                      child: Row(crossAxisAlignment: CrossAxisAlignment.stretch, children: [
                        Expanded(child: target),
                        SizedBox(width: gap),
                        SizedBox(width: sideW, child: _Panel(child: _Sidebar(st: st, ui: ui))),
                      ]),
                    ),
                  ]),
                );
              }
              return Padding(
                padding: EdgeInsets.all(gap),
                child: Column(children: [
                  header,
                  SizedBox(height: gap),
                  SizedBox(height: box.maxWidth - 2 * gap, child: target),
                  SizedBox(height: gap),
                  Expanded(child: _Panel(child: _Sidebar(st: st, ui: ui))),
                ]),
              );
            }),
            if (st.notification.isNotEmpty)
              Positioned(
                top: 0,
                left: 0,
                right: 0,
                child: Container(
                  color: const Color(0xFFE65C00),
                  padding: EdgeInsets.symmetric(vertical: 10 * ui.k, horizontal: 16 * ui.k),
                  child: Text(st.notification,
                      textAlign: TextAlign.center,
                      style: TextStyle(color: Colors.white, fontSize: 20 * ui.k, fontWeight: FontWeight.bold)),
                ),
              ),
          ]);
        },
      ),
    );
  }
}

class _Panel extends StatelessWidget {
  final Widget child;
  const _Panel({required this.child});
  @override
  Widget build(BuildContext context) => Container(
        decoration: BoxDecoration(
          color: C.panel,
          border: Border.all(color: C.line),
          borderRadius: BorderRadius.circular(8),
        ),
        clipBehavior: Clip.antiAlias,
        child: child,
      );
}

class _Header extends StatelessWidget {
  final DisplayState st;
  final Ui ui;
  final VoidCallback onOpenSettings;
  const _Header({required this.st, required this.ui, required this.onOpenSettings});

  @override
  Widget build(BuildContext context) {
    final wertung = st.mode == 'wertung';
    final d = st.discipline;
    final noProbePhase = d != null && d.trialShots == 0;
    // zentrales Umschalten bzw. Stechschuss: Zustand sichtbar, umschalten nur
    // ueber die Standsteuerung
    final uiLocked = st.status?.uiLocked ?? false;
    final locked = uiLocked || (st.status?.stechenNo ?? 0) > 0 || st.status?.timer.switchMode == 'zentral';
    final probeEnabled = !locked && wertung && !((st.status?.wertungCount ?? 0) > 0) && !noProbePhase;
    final wertungEnabled = !locked && !wertung;
    final event = st.eventHeader;

    final connText = switch (st.conn) {
      ConnState.live => '● live',
      ConnState.connecting => 'verbinde…',
      ConnState.offline => 'Verbindung unterbrochen – reconnect…',
    };

    final stechenNo = st.status?.stechenNo ?? 0;
    final buttons = <Widget>[
      // Umschalter: links immer Probe (orange), rechts immer Wertung (gruen),
      // der aktive Modus fett mit gefuelltem Hintergrund
      Row(mainAxisSize: MainAxisSize.min, children: [
        if (stechenNo == 0)
          _ModeSegment(
            text: 'PROBE',
            fg: C.probeFg,
            bg: C.probeBg,
            active: !wertung,
            left: true,
            right: false,
            size: ui.fs.status * ui.k,
            onTap: probeEnabled ? () => toggleMode(context, st) : null,
          ),
        _ModeSegment(
          text: stechenNo > 0 ? 'STECHSCHUSS $stechenNo' : 'WERTUNG',
          fg: C.wertungFg,
          bg: C.wertungBg,
          active: wertung,
          left: stechenNo > 0,
          right: true,
          size: ui.fs.status * ui.k,
          onTap: wertungEnabled ? () => toggleMode(context, st) : null,
        ),
      ]),
      // bei gesperrter Bedienung nur noch Zoom
      if (st.showPsButton && !uiLocked)
        _HeaderButton(label: '🏆', size: 18 * ui.k, onTap: () => openPsMenu(context, st, ui.scale)),
      if (st.showWkButton && !uiLocked)
        _HeaderButton(label: '📋', size: 18 * ui.k, onTap: () => openWkMenu(context, st, ui.scale)),
      if (st.showReleaseButton && !uiLocked)
        _HeaderButton(label: '🚪', size: 18 * ui.k, onTap: () => releaseLane(context, st)),
      if (!uiLocked) _HeaderButton(label: '📤', size: 18 * ui.k, onTap: () => openErgebnisMenu(context, st, ui.scale)),
      if (st.showDisciplineButton && !uiLocked)
        _HeaderButton(label: '🎯', size: 18 * ui.k, onTap: () => openDisciplineMenu(context, st, ui.scale)),
      _HeaderButton(label: '🔍', size: 18 * ui.k, onTap: () => openZoomMenu(context, st, ui.scale)),
      // Schloss: Bedienung moeglich (offen) oder gesperrt (zu)
      Tooltip(
        message: uiLocked ? 'Bedienung gesperrt (Standsteuerung)' : 'Bedienung möglich',
        child: Opacity(
          opacity: uiLocked ? 1 : 0.6,
          child: Padding(
            padding: EdgeInsets.symmetric(horizontal: 4 * ui.k),
            child: Text(uiLocked ? '🔒' : '🔓', style: TextStyle(fontSize: 18 * ui.k)),
          ),
        ),
      ),
    ];

    final lane = GestureDetector(
      // Einstellungen bewusst versteckt (langer Druck auf die Standnummer),
      // damit Schuetzen sie nicht versehentlich oeffnen.
      onLongPress: onOpenSettings,
      child: Padding(
        padding: EdgeInsets.symmetric(horizontal: 4 * ui.k, vertical: 4 * ui.k),
        child: Column(crossAxisAlignment: CrossAxisAlignment.end, mainAxisSize: MainAxisSize.min, children: [
          Text((st.status?.laneNo ?? 0) > 0 ? 'Stand ${st.status!.laneNo}' : 'Stand ?',
              style: TextStyle(fontSize: 14 * ui.k, fontWeight: FontWeight.w600, color: C.dim)),
          Text(connText,
              style: TextStyle(fontSize: 11 * ui.k, color: st.conn == ConnState.live ? C.acc : C.dim)),
        ]),
      ),
    );

    final titles = Column(crossAxisAlignment: CrossAxisAlignment.start, mainAxisSize: MainAxisSize.min, children: [
      Text(st.shooterHeader,
          maxLines: 1,
          overflow: TextOverflow.ellipsis,
          style: TextStyle(fontSize: ui.fs.name * ui.k, fontWeight: FontWeight.w600, color: C.text)),
      if (st.disciplineHeader.isNotEmpty)
        Text(st.disciplineHeader,
            maxLines: 1,
            overflow: TextOverflow.ellipsis,
            style: TextStyle(fontSize: ui.fs.scheibe * ui.k, color: C.dim)),
      if (event.isNotEmpty)
        Text(event, maxLines: 1, overflow: TextOverflow.ellipsis, style: TextStyle(fontSize: 11 * ui.k, color: C.acc)),
    ]);

    return LayoutBuilder(builder: (context, box) {
      final row = Wrap(spacing: 6 * ui.k, runSpacing: 6 * ui.k, crossAxisAlignment: WrapCrossAlignment.center, children: buttons);
      if (box.maxWidth < 700 * ui.k) {
        // schmal (Handy hochkant): Knoepfe in eigener Zeile
        return Column(crossAxisAlignment: CrossAxisAlignment.stretch, children: [
          Row(children: [Expanded(child: titles), lane]),
          SizedBox(height: 6 * ui.k),
          row,
        ]);
      }
      return Row(children: [
        Expanded(child: titles),
        SizedBox(width: 12 * ui.k),
        row,
        SizedBox(width: 12 * ui.k),
        lane,
      ]);
    });
  }
}

/// Eine Haelfte des Probe|Wertung-Umschalters (wie standpc/web/index.html
/// .seg): aktiv fett mit gefuelltem Hintergrund, sonst nur Rahmen.
class _ModeSegment extends StatelessWidget {
  final String text;
  final Color fg, bg;
  final bool active, left, right;
  final double size;
  final VoidCallback? onTap;
  const _ModeSegment({
    required this.text,
    required this.fg,
    required this.bg,
    required this.active,
    required this.left,
    required this.right,
    required this.size,
    this.onTap,
  });
  @override
  Widget build(BuildContext context) {
    final radius = BorderRadius.horizontal(
      left: left ? const Radius.circular(4) : Radius.zero,
      right: right ? const Radius.circular(4) : Radius.zero,
    );
    return Opacity(
      opacity: active ? 1 : (onTap == null ? 0.25 : 0.55),
      child: Material(
        color: active ? bg : Colors.transparent,
        shape: RoundedRectangleBorder(side: BorderSide(color: fg), borderRadius: radius),
        child: InkWell(
          onTap: active ? null : onTap,
          borderRadius: radius,
          child: Padding(
            padding: EdgeInsets.symmetric(horizontal: size * 0.9, vertical: size * 0.45),
            child: Text(text,
                style: TextStyle(
                    color: fg,
                    fontSize: size,
                    fontWeight: active ? FontWeight.w700 : FontWeight.w400,
                    letterSpacing: 1.5)),
          ),
        ),
      ),
    );
  }
}

class _HeaderButton extends StatelessWidget {
  final String label;
  final double size;
  final VoidCallback? onTap;
  const _HeaderButton({required this.label, required this.size, this.onTap});
  @override
  Widget build(BuildContext context) => Opacity(
        opacity: onTap == null ? 0.35 : 1,
        child: Material(
          color: C.panel,
          shape: RoundedRectangleBorder(side: const BorderSide(color: C.line), borderRadius: BorderRadius.circular(4)),
          child: InkWell(
            onTap: onTap,
            borderRadius: BorderRadius.circular(4),
            child: Padding(
              padding: EdgeInsets.symmetric(horizontal: size * 0.7, vertical: size * 0.4),
              child: Text(label, style: TextStyle(fontSize: size, color: C.text, height: 1.1)),
            ),
          ),
        ),
      );
}

class _TargetView extends StatelessWidget {
  final DisplayState st;
  const _TargetView({required this.st});
  @override
  Widget build(BuildContext context) {
    final t = st.target;
    final viewR = computeViewR(t, st.zoomMode, st.shots, st.shotsPerSeries);
    return CustomPaint(
      size: Size.infinite,
      painter: TargetPainter(
        target: t,
        shots: st.shots,
        perSeries: st.shotsPerSeries,
        viewR: viewR,
        display: st.shotDisplay,
        targetColor: st.targetColor,
        hideShots: st.fullyHidden,
      ),
    );
  }
}

class _Sidebar extends StatelessWidget {
  final DisplayState st;
  final Ui ui;
  const _Sidebar({required this.st, required this.ui});

  @override
  Widget build(BuildContext context) {
    final fe = ui.fs.ergebnisse * ui.k;
    final shots = st.shots;
    final last = shots.isNotEmpty ? shots.last : null;
    final masked = st.masked;
    final glueck = st.target?.glueck != null;

    String lastRing = '–';
    String lastInfo = 'Warte auf ersten Schuss';
    if (last != null) {
      lastRing = masked ? '–' : (st.decimal ? last.decimal.toStringAsFixed(1) : '${last.ring}');
      lastInfo = last.missed
          ? 'Schuss ${shots.length} · Fehlschuss (Feuerfenster verpasst)'
          : masked
          ? 'Schuss ${shots.length}'
          : glueck
              ? 'Schuss ${shots.length} · ${last.glueckZiel.isEmpty ? 'kein Ziel getroffen' : last.glueckZiel}'
              : 'Schuss ${shots.length} · x ${last.xMm.toStringAsFixed(1)} / y ${last.yMm.toStringAsFixed(1)} mm'
                  '${last.innerTen ? ' · Innenzehner' : ''}';
    }

    final n = st.shotsPerSeries;
    final cells = <Widget>[];
    for (var i = 0; i < shots.length; i += n) {
      final chunk = shots.sublist(i, (i + n).clamp(0, shots.length));
      final complete = chunk.length == n;
      cells.add(Container(
        color: C.panel,
        padding: EdgeInsets.symmetric(vertical: 4 * ui.k),
        child: Column(mainAxisSize: MainAxisSize.min, children: [
          Text('S ${i ~/ n + 1}', style: TextStyle(fontSize: 10 * ui.k, color: C.dim)),
          Text(st.fmtScore(st.scoreOf(chunk)),
              style: TextStyle(
                  fontSize: fe + 6 * ui.k,
                  fontWeight: FontWeight.w700,
                  height: 1.1,
                  color: complete ? C.text : C.hit)),
          if (!complete) Text('${chunk.length} / $n', style: TextStyle(fontSize: 10 * ui.k, color: C.dim)),
        ]),
      ));
    }

    TextStyle cell([bool first = false]) =>
        TextStyle(fontSize: fe, color: first ? C.hit : C.text, fontWeight: first ? FontWeight.w600 : FontWeight.w400);
    final rows = <TableRow>[
      TableRow(
        decoration: const BoxDecoration(border: Border(bottom: BorderSide(color: C.line))),
        children: ['#', glueck ? 'Punkte' : 'Ring', glueck ? 'Ziel' : 'Zehntel', 'Teiler']
            .map((h) => Padding(
                  padding: EdgeInsets.symmetric(vertical: 6 * ui.k, horizontal: 10 * ui.k),
                  child: Text(h,
                      textAlign: h == '#' ? TextAlign.left : TextAlign.right,
                      style: TextStyle(fontSize: 11 * ui.k, color: C.dim)),
                ))
            .toList(),
      ),
    ];
    for (var i = shots.length - 1; i >= 0; i--) {
      final s = shots[i];
      final first = i == shots.length - 1;
      final vals = masked
          ? ['${i + 1}', '–', '–', '–']
          : ['${i + 1}', '${s.ring}', glueck ? (s.glueckZiel.isEmpty ? '–' : s.glueckZiel) : s.decimal.toStringAsFixed(1),
              s.missed ? 'Fehler' : s.centerDistance.toStringAsFixed(1)];
      rows.add(TableRow(
        decoration: const BoxDecoration(border: Border(bottom: BorderSide(color: C.line))),
        children: [
          for (var c = 0; c < 4; c++)
            Padding(
              padding: EdgeInsets.symmetric(vertical: 6 * ui.k, horizontal: 10 * ui.k),
              child: Text(vals[c], textAlign: c == 0 ? TextAlign.left : TextAlign.right, style: cell(first)),
            ),
        ],
      ));
    }

    final total = shots.isEmpty ? '–' : st.fmtScore(st.scoreOf(shots));
    final stechenNo = st.status?.stechenNo ?? 0;

    return Column(crossAxisAlignment: CrossAxisAlignment.stretch, children: [
      // letzter Schuss
      Container(
        padding: EdgeInsets.fromLTRB(12 * ui.k, 12 * ui.k, 12 * ui.k, 8 * ui.k),
        decoration: const BoxDecoration(border: Border(bottom: BorderSide(color: C.line))),
        child: Column(children: [
          FittedBox(
            fit: BoxFit.scaleDown,
            child: Text(lastRing,
                style: TextStyle(fontSize: fe + 51 * ui.k, fontWeight: FontWeight.w700, color: C.acc, height: 1)),
          ),
          SizedBox(height: 6 * ui.k),
          Text(lastInfo, textAlign: TextAlign.center, style: TextStyle(fontSize: 12 * ui.k, color: C.dim)),
        ]),
      ),
      // Stechschuss: Gesamtergebnis der Wertung statt Gesamt/Serien des
      // Stechschusses (wie standpc/web/index.html #stechenLine)
      if (stechenNo > 0)
        Container(
          margin: EdgeInsets.all(6 * ui.k),
          padding: EdgeInsets.symmetric(vertical: 6 * ui.k, horizontal: 10 * ui.k),
          decoration: BoxDecoration(
            color: const Color(0xFF3A1F1F),
            border: Border.all(color: const Color(0xFFE05C5C)),
            borderRadius: BorderRadius.circular(6),
          ),
          child: Row(
            mainAxisAlignment: MainAxisAlignment.spaceBetween,
            crossAxisAlignment: CrossAxisAlignment.baseline,
            textBaseline: TextBaseline.alphabetic,
            children: [
              Text('STECHSCHUSS $stechenNo · ${stechenNo > 3 ? 'ZEHNTEL' : 'VOLLE RINGE'}',
                  style: TextStyle(fontSize: 13 * ui.k, fontWeight: FontWeight.w800, color: const Color(0xFFFF9A9A), letterSpacing: 1)),
              Text.rich(TextSpan(children: [
                TextSpan(text: 'Gesamtergebnis ', style: TextStyle(fontSize: 12 * ui.k, color: C.dim)),
                TextSpan(
                    text: st.status!.baseTotal.isEmpty ? '–' : st.status!.baseTotal,
                    style: TextStyle(fontSize: fe + 6 * ui.k, fontWeight: FontWeight.w700, color: C.acc)),
              ])),
            ],
          ),
        ),
      // Gesamt
      if (stechenNo == 0)
      Container(
        padding: EdgeInsets.symmetric(vertical: 6 * ui.k, horizontal: 12 * ui.k),
        decoration: const BoxDecoration(border: Border(bottom: BorderSide(color: C.line))),
        child: Row(
          mainAxisAlignment: MainAxisAlignment.center,
          crossAxisAlignment: CrossAxisAlignment.baseline,
          textBaseline: TextBaseline.alphabetic,
          children: [
            Text(total, style: TextStyle(fontSize: fe + 15 * ui.k, fontWeight: FontWeight.w700, color: C.acc)),
            SizedBox(width: 8 * ui.k),
            Text(st.target?.glueck != null ? 'PUNKTE GESAMT' : 'RINGE GESAMT', style: TextStyle(fontSize: 11 * ui.k, color: C.dim, letterSpacing: 1)),
          ],
        ),
      ),
      // Serien (4 Spalten, max. ~4,5 Reihen, danach scrollbar)
      if (cells.isNotEmpty && stechenNo == 0)
        ConstrainedBox(
          constraints: BoxConstraints(maxHeight: 4.5 * (fe + 34 * ui.k)),
          child: Container(
            color: C.line,
            child: SingleChildScrollView(
              child: Column(children: [
                for (var r = 0; r < cells.length; r += 4)
                  Padding(
                    padding: const EdgeInsets.only(bottom: 1),
                    child: IntrinsicHeight(
                      child: Row(crossAxisAlignment: CrossAxisAlignment.stretch, children: [
                        for (var c = 0; c < 4; c++) ...[
                          if (c > 0) const SizedBox(width: 1),
                          Expanded(child: r + c < cells.length ? cells[r + c] : Container(color: C.panel)),
                        ],
                      ]),
                    ),
                  ),
              ]),
            ),
          ),
        ),
      // Schussliste
      Expanded(
        child: SingleChildScrollView(
          child: Table(columnWidths: const {0: FlexColumnWidth(0.7)}, children: rows),
        ),
      ),
      // Serien-Takt (standpc/series.go, wie standpc/web/index.html #seriesBox)
      if (st.status?.timer.series != null && !st.status!.timer.series!.finished)
        _SeriesBox(st: st, ui: ui),
      // Schießzeit rechts unten (wie standpc/web/index.html #clockBox)
      if (st.status != null) _ShotClock(status: st.status!, ui: ui),
    ]);
  }
}

/// Schiesszeit: Uhrzeit (weiss), Soft-Countdown (gruen, wird negativ),
/// Hard-Countdown (rot, endet bei 00:00) - Logik wie standpc/web/index.html
/// tickClock().
class _ShotClock extends StatefulWidget {
  final LaneStatus status;
  final Ui ui;
  const _ShotClock({required this.status, required this.ui});

  @override
  State<_ShotClock> createState() => _ShotClockState();
}

class _ShotClockState extends State<_ShotClock> {
  Timer? _t;

  @override
  void initState() {
    super.initState();
    _t = Timer.periodic(const Duration(milliseconds: 250), (_) {
      if (mounted) setState(() {});
    });
  }

  @override
  void dispose() {
    _t?.cancel();
    super.dispose();
  }

  static String _fmt(int ms) {
    final neg = ms < 0;
    var s = (ms.abs() / 1000).ceil();
    final h = s ~/ 3600;
    s -= h * 3600;
    final m = s ~/ 60;
    s -= m * 60;
    final mm = m.toString().padLeft(2, '0'), ss = s.toString().padLeft(2, '0');
    return '${neg ? '−' : ''}${h > 0 ? '$h:$mm' : mm}:$ss';
  }

  @override
  Widget build(BuildContext context) {
    final st = widget.status, t = st.timer, k = widget.ui.k;
    final now = DateTime.now().millisecondsSinceEpoch + st.clockSkewMs;
    var color = Colors.white;
    var labelColor = C.dim;
    var opacity = 1.0;
    String label, text;
    if (t.mode == 'uhrzeit') {
      label = 'UHRZEIT';
      final d = DateTime.fromMillisecondsSinceEpoch(now);
      String two(int v) => v.toString().padLeft(2, '0');
      text = '${two(d.hour)}:${two(d.minute)}:${two(d.second)}';
    } else {
      color = t.mode == 'hard' ? const Color(0xFFE05C5C) : const Color(0xFF3DCC6E);
      final inProbe = t.separate && st.mode == 'probe';
      final zentral = t.switchMode == 'zentral';
      if (!t.started) {
        opacity = 0.45;
        label = '${t.separate ? (inProbe ? 'PROBEZEIT' : 'WERTUNGSZEIT') : 'SCHIESSZEIT'} · '
            '${zentral ? 'WARTEN AUF START' : 'NICHT GESTARTET'}';
        text = _fmt((inProbe ? t.probeS : t.totalS) * 1000);
      } else if (t.prepDeadlineMs > 0 && now < t.prepDeadlineMs) {
        // Stechschuss: Vorbereitungszeit, nur Trockenschüsse
        opacity = 0.75;
        label = 'VORBEREITUNG · NUR TROCKENSCHÜSSE';
        text = _fmt(t.prepDeadlineMs - now);
      } else if (zentral && (inProbe ? now >= t.probeDeadlineMs : t.deadlineMs == 0)) {
        // Probezeit vorbei, Wertung noch nicht freigegeben
        opacity = 0.45;
        labelColor = const Color(0xFFE05C5C);
        label = 'PROBEZEIT ABGELAUFEN · WARTEN AUF WERTUNG';
        text = _fmt(t.totalS * 1000);
      } else {
        int left;
        if (inProbe && now < t.probeDeadlineMs) {
          label = 'PROBEZEIT';
          left = t.probeDeadlineMs - now;
        } else {
          label = t.separate ? 'WERTUNGSZEIT' : 'SCHIESSZEIT';
          left = t.deadlineMs - now;
        }
        if (left < 0) {
          labelColor = const Color(0xFFE05C5C);
          label = t.mode == 'hard' ? 'ZEIT ABGELAUFEN' : '$label ÜBERSCHRITTEN';
          if (t.mode == 'hard') left = 0;
        }
        text = _fmt(left);
      }
    }
    return Container(
      padding: EdgeInsets.fromLTRB(12 * k, 6 * k, 12 * k, 8 * k),
      decoration: const BoxDecoration(border: Border(top: BorderSide(color: C.line))),
      child: Column(crossAxisAlignment: CrossAxisAlignment.end, mainAxisSize: MainAxisSize.min, children: [
        Text(label, style: TextStyle(fontSize: 11 * k, color: labelColor, letterSpacing: 1)),
        Opacity(
          opacity: opacity,
          child: Text(text,
              style: TextStyle(
                  fontSize: widget.ui.fs.ergebnisse * k + 22 * k,
                  fontWeight: FontWeight.w700,
                  color: color,
                  fontFeatures: const [FontFeature.tabularFigures()])),
        ),
      ]),
    );
  }
}


/// Serien-Takt einer mehrteiligen Disziplin (Mehrkampf): BEREIT / Serienzeit
/// (Praezision) bzw. ACHTUNG (rot, Pause) / FEUER (gruen) im Schnellfeuer -
/// Logik wie standpc/web/index.html tickSeries().
class _SeriesBox extends StatefulWidget {
  final DisplayState st;
  final Ui ui;
  const _SeriesBox({required this.st, required this.ui});

  @override
  State<_SeriesBox> createState() => _SeriesBoxState();
}

class _SeriesBoxState extends State<_SeriesBox> {
  Timer? _t;
  bool _busy = false;

  @override
  void initState() {
    super.initState();
    _t = Timer.periodic(const Duration(milliseconds: 100), (_) {
      if (mounted) setState(() {});
    });
  }

  @override
  void dispose() {
    _t?.cancel();
    super.dispose();
  }

  Future<void> _start() async {
    setState(() => _busy = true);
    try {
      final res = await widget.st.api.postJson('/series/start');
      widget.st.applyStatusFromAction(res);
    } catch (e) {
      if (mounted) await alert(context, 'Serie starten nicht möglich:\n$e');
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  @override
  Widget build(BuildContext context) {
    final status = widget.st.status!, s = status.timer.series!, k = widget.ui.k;
    final now = DateTime.now().millisecondsSinceEpoch + status.clockSkewMs;
    final sf = s.mode == 'schnellfeuer';
    final modeName = sf ? 'Schnellfeuer' : 'Präzision';
    final el = now - s.startMs;
    final dur = sf ? s.len * (s.pauseS + s.windowS) * 1000 : s.timeS * 1000;
    var running = s.startMs > 0 && s.shots < s.len && el <= dur;
    String big, sub = '';
    Color fg = const Color(0xFF9AA0B0), bg = Colors.transparent;
    if (!running) {
      big = s.startMs > 0 ? 'SERIE BEENDET' : 'BEREIT';
      if (s.startMs > 0) fg = const Color(0xFFE05C5C);
      if (!s.canStart) sub = 'warten auf Start (Standsteuerung)';
    } else if (!sf) {
      big = _ShotClockState._fmt(dur - el);
      fg = const Color(0xFF3DCC6E);
      sub = 'Schuss ${s.shots} / ${s.len}';
    } else {
      final cycle = (s.pauseS + s.windowS) * 1000, j = el ~/ cycle, inC = el - j * cycle;
      final pause = inC < s.pauseS * 1000;
      final left = ((pause ? s.pauseS * 1000 : cycle) - inC) / 1000;
      big = '${pause ? 'ACHTUNG' : 'FEUER'} ${left.ceil()}';
      fg = Colors.white;
      bg = pause ? const Color(0xFFA51D1D) : const Color(0xFF1F8A3C);
      sub = 'Schuss ${j + 1} / ${s.len}';
    }
    final locked = status.uiLocked;
    return Container(
      width: double.infinity,
      padding: EdgeInsets.fromLTRB(12 * k, 8 * k, 12 * k, 8 * k),
      decoration: const BoxDecoration(border: Border(top: BorderSide(color: C.line))),
      child: Column(mainAxisSize: MainAxisSize.min, children: [
        Text(
            [
              s.partLabel.isEmpty ? modeName : s.partLabel,
              s.probe ? 'Probeserie' : 'Serie ${s.no}',
              if (s.partLabel.toLowerCase() != modeName.toLowerCase()) modeName,
            ].join(' · '),
            style: TextStyle(fontSize: 12 * k, color: C.dim)),
        Container(
          width: double.infinity,
          margin: EdgeInsets.symmetric(vertical: 4 * k),
          padding: EdgeInsets.symmetric(vertical: 4 * k),
          decoration: BoxDecoration(color: bg, borderRadius: BorderRadius.circular(6 * k)),
          child: Text(big,
              textAlign: TextAlign.center,
              style: TextStyle(
                  fontSize: 34 * k,
                  fontWeight: FontWeight.w800,
                  letterSpacing: 2,
                  color: fg,
                  fontFeatures: const [FontFeature.tabularFigures()])),
        ),
        if (sub.isNotEmpty) Text(sub, style: TextStyle(fontSize: 12 * k, color: C.dim)),
        if (!running && s.canStart && !locked)
          Padding(
            padding: EdgeInsets.only(top: 4 * k),
            child: ElevatedButton(onPressed: _busy ? null : _start, child: const Text('Serie starten')),
          ),
      ]),
    );
  }
}

/// Banner "Du bist dran" fuer Spiele der Kachel Spiele (wie standpc/web/index.html renderSpiel).
class _SpielBanner extends StatelessWidget {
  final SpielInfo sp;
  final Ui ui;
  const _SpielBanner({required this.sp, required this.ui});

  static Color _farbe(String hex) {
    final h = hex.replaceFirst('#', '');
    final v = int.tryParse(h.length == 6 ? 'FF$h' : 'FF888888', radix: 16) ?? 0xFF888888;
    return Color(v);
  }

  @override
  Widget build(BuildContext context) {
    final k = ui.k;
    Color bg = const Color(0xFF1F2A3A), rand = const Color(0xFF2A3A52);
    String haupt = '', neben = '';
    if (sp.ende) {
      bg = const Color(0xFF4E3B00);
      rand = const Color(0xFFFFD54F);
      haupt = '🏆 Spiel beendet';
      const medaillen = ['🥇', '🥈', '🥉'];
      neben = [for (var i = 0; i < sp.rangliste.length && i < 3; i++) '${_medaille(sp.rangliste[i].platz > 0 ? sp.rangliste[i].platz : i + 1, medaillen)} ${sp.rangliste[i].name}'].join('   ');
    } else if (sp.dran && sp.amZug != null) {
      bg = const Color(0xFF1B5E20);
      rand = const Color(0xFF66BB6A);
      haupt = '🎯 ${sp.amZug!.name}, du bist dran!';
      neben = '${sp.name} · ${sp.feld(sp.amZug!.pos)} · ${sp.wertText}';
    } else if (sp.hier.isNotEmpty && sp.hier.every((f) => f.pausiert || f.platz > 0) && sp.hier.any((f) => f.pausiert)) {
      haupt = '⏸ ${sp.hier.where((f) => f.pausiert).map((f) => f.name).join(', ')} – pausiert';
      neben = '${sp.name} · die Spielleitung setzt das Spiel fort · ${sp.wertText}';
    } else if (sp.amZug != null) {
      haupt = '⏳ Bitte warten – ${sp.amZug!.name} (Stand ${sp.amZugLane}) ist dran';
      neben = '${sp.name} · ${sp.wertText}';
    } else {
      haupt = '⏸ Spielpause';
      neben = '${sp.name} · alle übrigen Spieler sind pausiert';
    }
    final klein = TextStyle(color: const Color(0xFFD0DCE8), fontSize: 14 * k);
    return Container(
      width: double.infinity,
      padding: EdgeInsets.symmetric(horizontal: 16 * k, vertical: 10 * k),
      decoration: BoxDecoration(color: bg, border: Border.all(color: rand, width: 2), borderRadius: BorderRadius.circular(10)),
      child: Wrap(spacing: 18 * k, runSpacing: 6 * k, crossAxisAlignment: WrapCrossAlignment.center, children: [
        Column(crossAxisAlignment: CrossAxisAlignment.start, mainAxisSize: MainAxisSize.min, children: [
          Text(haupt, style: TextStyle(color: Colors.white, fontSize: 26 * k, fontWeight: FontWeight.w800)),
          if (neben.isNotEmpty) Text(neben, style: klein),
          if (sp.hinweis.isNotEmpty)
            Container(
              margin: EdgeInsets.only(top: 6 * k),
              padding: EdgeInsets.symmetric(horizontal: 10 * k, vertical: 4 * k),
              decoration: BoxDecoration(color: const Color(0xFFB71C1C), borderRadius: BorderRadius.circular(6)),
              child: Text(sp.hinweis, style: TextStyle(color: Colors.white, fontSize: 15 * k, fontWeight: FontWeight.bold)),
            ),
        ]),
        Column(crossAxisAlignment: CrossAxisAlignment.start, mainAxisSize: MainAxisSize.min, children: [
          for (final f in sp.hier)
            Row(mainAxisSize: MainAxisSize.min, children: [
              Container(
                width: 13 * k,
                height: 13 * k,
                decoration: BoxDecoration(color: _farbe(f.farbe), shape: BoxShape.circle, border: Border.all(color: Colors.white, width: 2)),
              ),
              SizedBox(width: 6 * k),
              Text('${f.name}: ${f.pausiert ? '⏸ pausiert · ' : ''}${f.platz > 0 ? '${f.platz}. Platz' : sp.feld(f.pos)}', style: klein),
            ]),
          if (sp.letzter.isNotEmpty) Text('Zuletzt: ${sp.letzter}', style: klein),
        ]),
      ]),
    );
  }
}

/// Medaille zum Platz (Mannschaftsspiele: mehrere Spieler auf Platz 1).
String _medaille(int platz, List<String> medaillen) =>
    platz >= 1 && platz <= medaillen.length ? medaillen[platz - 1] : '$platz.';
