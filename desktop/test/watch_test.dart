import 'package:flutter/services.dart';
import 'dart:io';
import 'package:flutter_test/flutter_test.dart' hide Fake;
import 'package:flutter/material.dart';
import 'package:wingdrive/main.dart';
import 'drive_test.dart' show Fake;

void main() {
  testWidgets(
    'Windows recursive watcher schedules a scan before the periodic fallback',
    (t) async {
      final root = Directory.systemTemp.createTempSync('wingdrive-watch-');
      final nested = Directory('${root.path}\\sub')..createSync();
      final fake = Fake()
        ..rules = [
          {
            'Local': root.path,
            'Paused': false,
            'ID': 'watch',
            'Family': '',
            'Path': '.',
          },
        ];
      const channel = MethodChannel('wingdrive/integration');
      t.binding.defaultBinaryMessenger.setMockMethodCallHandler(
        channel,
        (_) async => null,
      );
      try {
        await t.pumpWidget(
          MaterialApp(home: Drive(createCore: () => fake, native: true)),
        );
        await t.pumpAndSettle();
        await t.pump(const Duration(milliseconds: 650));
        await t.pumpAndSettle();
        expect(fake.ops.where((op) => op == 'scanBackup'), hasLength(1));
        final dynamic state = t.state(find.byType(Drive));
        for (var i = 0; i < 30; i++) {
          await t.runAsync(() async {
            await Future<void>.delayed(const Duration(milliseconds: 100));
            await File('${nested.path}\\事件-$i.txt').writeAsString('sample');
          });
          await t.pump();
          if ((state.scanDue['watch'] as DateTime)
                  .difference(DateTime.now())
                  .inSeconds <
              5)
            break;
        }
        expect(
          (state.scanDue['watch'] as DateTime)
              .difference(DateTime.now())
              .inSeconds,
          lessThan(5),
        );
        await t.runAsync(
          () => Future<void>.delayed(const Duration(milliseconds: 3200)),
        );
        await t.pump(const Duration(milliseconds: 650));
        expect(fake.ops.where((op) => op == 'scanBackup'), hasLength(2));
        await t.pumpWidget(const SizedBox());
        expect(state.watchers, isEmpty);
      } finally {
        root.deleteSync(recursive: true);
      }
    },
    skip: !Platform.isWindows,
  );
}
