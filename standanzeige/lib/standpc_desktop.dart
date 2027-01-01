// Eingebauter Stand-PC unter Linux und Windows: Gegenstueck zum
// Android-Dienst StandPcService. Das Stand-PC-Programm liegt neben der
// ausfuehrbaren Datei der App (standpc bzw. standpc.exe, siehe
// build-linux.sh / build-windows.ps1) und wird als Kindprozess mit
// "-config config.json" gestartet. Arbeitsverzeichnis (Konfiguration,
// Schussprotokoll, Disziplinen, standpc.log):
//   Linux    $XDG_DATA_HOME/standanzeige/standpc  (sonst ~/.local/share/…)
//   Windows  %APPDATA%\Standanzeige\standpc
// Beendet sich der Prozess unerwartet, wird er nach 2 s neu gestartet.
// Beim Beenden der App wird er mit beendet; ein von einem Absturz
// uebrig gebliebener Prozess wird ueber die PID-Datei beim naechsten Start
// beendet, damit Port 9001 frei ist.

import 'dart:async';
import 'dart:io';

class StandPcDesktop {
  static Process? _proc;
  static bool _stopping = false;
  static bool _running = false;
  static String _lastExit = '';
  static int _gen = 0;

  static const _maxLogBytes = 2000000;

  static Directory workDir() {
    final env = Platform.environment;
    String base;
    if (Platform.isWindows) {
      base = '${env['APPDATA'] ?? env['USERPROFILE'] ?? '.'}\\Standanzeige';
    } else {
      final xdg = env['XDG_DATA_HOME'];
      base = (xdg != null && xdg.isNotEmpty) ? '$xdg/standanzeige' : '${env['HOME'] ?? '.'}/.local/share/standanzeige';
    }
    final d = Directory('$base${Platform.pathSeparator}standpc');
    d.createSync(recursive: true);
    return d;
  }

  static File _file(String name) => File('${workDir().path}${Platform.pathSeparator}$name');

  /// Nur fuer Tests: anderes Stand-PC-Programm verwenden.
  static String? executableOverride;

  /// Stand-PC-Programm neben der App; null, wenn nicht mitgeliefert.
  static File? executable() {
    if (executableOverride != null) return File(executableOverride!);
    final dir = File(Platform.resolvedExecutable).parent.path;
    final f = File('$dir${Platform.pathSeparator}${Platform.isWindows ? 'standpc.exe' : 'standpc'}');
    return f.existsSync() ? f : null;
  }

  static Future<void> start(String config) async {
    await stop();
    _file('config.json').writeAsStringSync(config);
    await _killStale();
    _stopping = false;
    final gen = ++_gen;
    unawaited(_supervise(gen));
  }

  static Future<void> stop() async {
    _stopping = true;
    _gen++;
    final p = _proc;
    if (p != null) {
      p.kill();
      try {
        await p.exitCode.timeout(const Duration(seconds: 3));
      } on TimeoutException {
        p.kill(ProcessSignal.sigkill);
      }
    }
    _proc = null;
    _running = false;
    final pid = _file('standpc.pid');
    if (pid.existsSync()) pid.deleteSync();
  }

  /// Beim Beenden der App (AppLifecycleListener.onExitRequested).
  static void killNow() {
    _stopping = true;
    _gen++;
    _proc?.kill();
  }

  static Future<void> _killStale() async {
    final f = _file('standpc.pid');
    if (!f.existsSync()) return;
    final pid = int.tryParse(f.readAsStringSync().trim());
    f.deleteSync();
    if (pid == null || pid <= 0) return;
    // nur beenden, wenn es wirklich ein Stand-PC-Prozess ist
    if (Platform.isLinux) {
      try {
        final cmd = File('/proc/$pid/cmdline').readAsStringSync();
        if (!cmd.contains('standpc')) return;
      } catch (_) {
        return;
      }
      Process.killPid(pid);
    } else if (Platform.isWindows) {
      final r = await Process.run('tasklist', ['/FI', 'PID eq $pid', '/NH']);
      if (r.stdout.toString().toLowerCase().contains('standpc.exe')) {
        await Process.run('taskkill', ['/PID', '$pid', '/F']);
      }
    }
    await Future.delayed(const Duration(milliseconds: 500));
  }

  static Future<void> _supervise(int gen) async {
    final dir = workDir();
    final log = _file('standpc.log');
    while (!_stopping && gen == _gen) {
      final exe = executable();
      if (exe == null) {
        _lastExit = 'Stand-PC-Programm fehlt neben der App';
        return;
      }
      if (log.existsSync() && log.lengthSync() > _maxLogBytes) {
        log.renameSync('${log.path}.1');
      }
      try {
        final p = await Process.start(exe.path, ['-config', _file('config.json').path],
            workingDirectory: dir.path);
        _proc = p;
        _running = true;
        _file('standpc.pid').writeAsStringSync('${p.pid}');
        final sink = log.openWrite(mode: FileMode.append);
        final out = p.stdout.listen(sink.add).asFuture<void>();
        final err = p.stderr.listen(sink.add).asFuture<void>();
        final code = await p.exitCode;
        await Future.wait([out, err]).timeout(const Duration(seconds: 2), onTimeout: () => <void>[]).catchError((_) => <void>[]);
        await sink.close();
        _lastExit = 'beendet mit Code $code';
      } catch (e) {
        _lastExit = 'Start fehlgeschlagen: $e';
        log.writeAsStringSync('Start fehlgeschlagen: $e\n', mode: FileMode.append);
      } finally {
        _running = false;
        _proc = null;
      }
      if (_stopping || gen != _gen) break;
      await Future.delayed(const Duration(seconds: 2));
    }
  }

  static Map<String, dynamic> status() {
    final log = _file('standpc.log');
    var tail = '';
    if (log.existsSync()) {
      final lines = log.readAsLinesSync();
      tail = lines.sublist(lines.length > 30 ? lines.length - 30 : 0).join('\n');
    }
    return {
      'running': _running,
      'last_exit': executable() == null ? 'Stand-PC-Programm fehlt neben der App' : _lastExit,
      'log': tail,
    };
  }

  static Future<List<String>> addresses() async {
    final out = <String>[];
    for (final ni in await NetworkInterface.list(type: InternetAddressType.IPv4)) {
      for (final a in ni.addresses) {
        if (!a.isLoopback) out.add('${a.address} (${ni.name})');
      }
    }
    return out;
  }
}
