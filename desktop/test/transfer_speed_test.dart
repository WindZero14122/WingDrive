import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart' hide Fake;
import 'package:wingdrive/main.dart';
import 'package:wingdrive/transfer_speed.dart';

import 'drive_test.dart' show Fake;

class SpeedFake extends Fake {
  final jobsReplies = <dynamic>[];
  final jobsCursors = <String>[];
  List<Map<String, dynamic>> bulkRows = [];
  Map<String, dynamic>? idleReply;

  @override
  Future<dynamic> call(
    String op, {
    String family = '',
    String path = '.',
    String? local,
    Map<String, dynamic> options = const {},
    void Function(String)? onCode,
  }) async {
    if (op == 'jobs') {
      ops.add(op);
      if (options['Delta'] == true) {
        jobsCursors.add(options['Cursor'] as String? ?? '');
      }
      if (jobsReplies.isNotEmpty) return jobsReplies.removeAt(0);
      return idleReply ?? {'Cursor': 'idle', 'Full': []};
    }
    if (op == 'bulkList') {
      ops.add(op);
      return bulkRows;
    }
    return super.call(
      op,
      family: family,
      path: path,
      local: local,
      options: options,
      onCode: onCode,
    );
  }
}

void main() {
  test(
    'TransferSpeedMeter handles first sample, decimal MB/s, idle and reset',
    () {
      final meter = TransferSpeedMeter();
      expect(meter.mbPerSec, isNull);
      expect(formatTransferSpeed(meter.mbPerSec), '—');

      expect(meter.record(5000000, 1000), true);
      expect(meter.mbPerSec, 0.0);
      expect(formatTransferSpeed(meter.mbPerSec), '0.00 MB/s');

      expect(meter.record(7000000, 1400), false);
      expect(meter.mbPerSec, 0.0);

      expect(meter.record(7500000, 2000), true);
      expect(meter.mbPerSec, closeTo(2.5, 1e-9));
      expect(formatTransferSpeed(meter.mbPerSec), '2.50 MB/s');

      expect(meter.record(7500000, 2600), true);
      expect(meter.mbPerSec, 0.0);
      expect(formatTransferSpeed(meter.mbPerSec), '0.00 MB/s');

      expect(meter.record(9500000, 3600), true);
      expect(meter.mbPerSec, closeTo(2.0, 1e-9));

      expect(formatTransferSpeed(0.001), '<0.01 MB/s');
      expect(meter.record(11000000, 10000), true);
      expect(meter.mbPerSec, 0.0);
      expect(meter.record(11001000, 11000), true);
      expect(formatTransferSpeed(meter.mbPerSec), '<0.01 MB/s');

      expect(meter.record(100, 11400), true);
      expect(meter.mbPerSec, 0.0);

      meter.reset();
      expect(meter.mbPerSec, isNull);
      expect(formatTransferSpeed(meter.mbPerSec), '—');
    },
  );

  test(
    'parseCumulativeBytes handles missing, null, string and negative safely',
    () {
      expect(parseCumulativeBytes({}, 'UploadBytes'), isNull);
      expect(
        parseCumulativeBytes({'UploadBytes': null}, 'UploadBytes'),
        isNull,
      );
      expect(
        parseCumulativeBytes({'UploadBytes': '123'}, 'UploadBytes'),
        isNull,
      );
      expect(parseCumulativeBytes({'UploadBytes': -5}, 'UploadBytes'), isNull);
      expect(
        parseCumulativeBytes({'UploadBytes': double.infinity}, 'UploadBytes'),
        isNull,
      );
      expect(parseCumulativeBytes({'UploadBytes': 1.2}, 'UploadBytes'), isNull);
      expect(parseCumulativeBytes({'UploadBytes': 0}, 'UploadBytes'), 0);
      expect(
        parseCumulativeBytes({'UploadBytes': 123456}, 'UploadBytes'),
        123456,
      );
    },
  );

  testWidgets(
    'older backend without speed fields renders dash without crashing',
    (t) async {
      final fake = SpeedFake()
        ..jobsReplies.addAll([
          {'Cursor': 'c0', 'Full': []},
        ])
        ..bulkRows = [
          {
            'ID': 'b1',
            'Name': '旧版批量',
            'Path': '.',
            'Family': '',
            'State': 'running',
            'Total': 10,
            'Done': 2,
            'Scanned': 10,
          },
        ];
      await t.pumpWidget(MaterialApp(home: Drive(createCore: () => fake)));
      await t.pumpAndSettle();

      await t.tap(find.text('传输中心'));
      await t.pumpAndSettle();

      expect(find.text('上传 —'), findsOneWidget);
      expect(find.text('下载 —'), findsOneWidget);
      expect(find.text('旧版批量'), findsOneWidget);
    },
  );

  testWidgets(
    'transfer center polls jobs Delta with bulk only, displays MB/s and resets on account switch',
    (t) async {
      var nowMs = 0;
      final fake = SpeedFake()..multiple = true;
      fake.jobsReplies.addAll([
        {
          'Cursor': 'c0',
          'Full': [],
          'UploadBytes': 1000000,
          'DownloadBytes': 2000000,
        },
        {
          'Cursor': 'c0',
          'Count': 0,
          'UploadBytes': 6000000,
          'DownloadBytes': 4000000,
        },
        {
          'Cursor': 'c0',
          'Count': 0,
          'UploadBytes': 6000000,
          'DownloadBytes': 4000000,
        },
      ]);
      fake.bulkRows = [
        {
          'ID': 'g1',
          'Name': '相册备份',
          'Path': '.',
          'Family': '',
          'State': 'running',
          'Total': 100,
          'Done': 10,
          'Scanned': 100,
          'UploadBytes': 1000000,
        },
      ];

      await t.pumpWidget(
        MaterialApp(
          home: Drive(createCore: () => fake, elapsedMs: () => nowMs),
        ),
      );
      await t.pumpAndSettle();

      await t.tap(find.text('传输中心'));
      await t.pumpAndSettle();
      expect(find.text('上传 0.00 MB/s'), findsOneWidget);
      expect(find.text('下载 0.00 MB/s'), findsOneWidget);

      nowMs = 2000;
      fake.bulkRows = [
        {
          'ID': 'g1',
          'Name': '相册备份',
          'Path': '.',
          'Family': '',
          'State': 'running',
          'Total': 100,
          'Done': 14,
          'Scanned': 100,
          'UploadBytes': 4000000,
        },
      ];
      await t.pump(const Duration(milliseconds: 600));

      expect(find.text('上传 2.50 MB/s'), findsOneWidget);
      expect(find.text('下载 1.00 MB/s'), findsOneWidget);
      expect(find.text('2.0 项/秒'), findsOneWidget);
      expect(find.text('1.50 MB/s'), findsOneWidget);

      nowMs = 3000;
      fake.idleReply = {
        'Cursor': 'c0',
        'Count': 0,
        'UploadBytes': 6000000,
        'DownloadBytes': 4000000,
      };
      await t.pump(const Duration(milliseconds: 600));
      await t.pumpAndSettle();
      expect(find.text('上传 0.00 MB/s'), findsOneWidget);
      expect(find.text('下载 0.00 MB/s'), findsOneWidget);

      // A real account switch is blocked until the active bulk group pauses.
      fake.bulkRows = [
        {...fake.bulkRows.single, 'State': 'paused'},
      ];
      nowMs = 5000;
      await t.pump(const Duration(milliseconds: 600));
      await t.pumpAndSettle();
      expect(find.text('已暂停'), findsWidgets);

      await t.tap(find.text('切换账号'));
      await t.pumpAndSettle();
      fake.bulkRows = [];
      fake.idleReply = null;
      await t.tap(find.text('130****0002'));
      await t.pumpAndSettle();

      await t.tap(find.text('传输中心'));
      await t.pumpAndSettle();
      expect(find.text('上传 —'), findsOneWidget);
      expect(find.text('下载 —'), findsOneWidget);
    },
  );
}
