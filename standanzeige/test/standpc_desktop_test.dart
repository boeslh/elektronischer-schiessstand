// Eingebauter Stand-PC unter Linux: startet das echte standpc-Programm
// (build/linux/x64/release/bundle/standpc, siehe build-linux.sh) auf einem
// freien Port, prueft Neustart nach Absturz und Beenden.
@TestOn('linux')
library;

import 'dart:convert';
import 'dart:io';

import 'package:flutter_test/flutter_test.dart';
import 'package:standanzeige/standpc_desktop.dart';

const port = 19077;

Future<bool> erreichbar() async {
  try {
    final c = HttpClient()..connectionTimeout = const Duration(milliseconds: 500);
    final rq = await c.getUrl(Uri.parse('http://127.0.0.1:$port/status'));
    final rs = await rq.close();
    await rs.drain<void>();
    c.close(force: true);
    return rs.statusCode == 200;
  } catch (_) {
    return false;
  }
}

Future<bool> warte(bool soll, {int sekunden = 10}) async {
  for (var i = 0; i < sekunden * 4; i++) {
    if (await erreichbar() == soll) return true;
    await Future.delayed(const Duration(milliseconds: 250));
  }
  return false;
}

void main() {
  final exe = File('build/linux/x64/release/bundle/standpc');

  test('Stand-PC starten, nach Absturz neu starten, beenden', () async {
    if (!exe.existsSync()) {
      markTestSkipped('zuerst ./build-linux.sh ausfuehren');
      return;
    }
    StandPcDesktop.executableOverride = exe.absolute.path;
    final cfg = const JsonEncoder().convert({
      'lane_no': 77,
      'standalone': true,
      'transport': 'tcp',
      'tcp_listen': ':19277',
      'http_listen': ':$port',
      'shot_log_dir': 'shotlog',
      'sensors': [
        {'x_mm': 0, 'y_mm': 0}, {'x_mm': 250, 'y_mm': 0},
        {'x_mm': 250, 'y_mm': 250}, {'x_mm': 0, 'y_mm': 250},
      ],
    });
    await StandPcDesktop.start(cfg);
    expect(await warte(true), isTrue, reason: 'Stand-PC antwortet nicht: ${StandPcDesktop.status()}');
    expect(StandPcDesktop.status()['running'], isTrue);

    // Absturz simulieren: Prozess von aussen beenden -> Neustart nach ~2 s
    final pid = int.parse(File('${StandPcDesktop.workDir().path}/standpc.pid').readAsStringSync());
    Process.killPid(pid, ProcessSignal.sigkill);
    expect(await warte(false, sekunden: 3), isTrue);
    expect(await warte(true), isTrue, reason: 'kein Neustart: ${StandPcDesktop.status()}');
    final pid2 = int.parse(File('${StandPcDesktop.workDir().path}/standpc.pid').readAsStringSync());
    expect(pid2, isNot(pid));

    await StandPcDesktop.stop();
    expect(await warte(false), isTrue, reason: 'Stand-PC laeuft nach stop() weiter');
    expect(StandPcDesktop.status()['running'], isFalse);
    expect((await StandPcDesktop.addresses()).isNotEmpty, isTrue);
  }, timeout: const Timeout(Duration(seconds: 60)));
}
