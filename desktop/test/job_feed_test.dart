import 'dart:io';

import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart' hide Fake;
import 'package:wingdrive/main.dart';
import 'package:wingdrive/preferences.dart';

import 'drive_test.dart' show Fake;

Map<String, dynamic> job(String key, String state, [int done = 0]) => {
  'Key': key,
  'State': state,
  'Error': state == 'failed' ? '测试传输失败' : '',
  'Done': done,
  'Size': 100,
  'Upload': false,
  'Family': '',
  'Path': key,
  'Local': key,
};

class DeltaFake extends Fake {
  final cursors = <String>[];
  final replies = <Map>[];
  @override
  Future<dynamic> call(
    String op, {
    String family = '',
    String path = '.',
    String? local,
    Map<String, dynamic> options = const {},
    void Function(String)? onCode,
  }) async {
    if (op != 'jobs')
      return super.call(
        op,
        family: family,
        path: path,
        local: local,
        options: options,
        onCode: onCode,
      );
    expect(options['Delta'], true);
    cursors.add(options['Cursor']);
    return replies.removeAt(0);
  }
}

class RetryUploadsFake extends Fake {
  @override
  Future<dynamic> call(
    String op, {
    String family = '',
    String path = '.',
    String? local,
    Map<String, dynamic> options = const {},
    void Function(String)? onCode,
  }) async {
    if (op == 'retryFailedUploads') {
      ops.add(op);
      expect(options, isEmpty);
      return [
        job('upload', 'queued')..['Upload'] = true,
        job('download', 'failed'),
        job('finished', 'done')..['Upload'] = true,
      ];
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
  testWidgets('failed uploads page retries only upload rows with one request', (
    t,
  ) async {
    final fake = RetryUploadsFake();
    await t.pumpWidget(MaterialApp(home: Drive(createCore: () => fake)));
    await t.pumpAndSettle();
    final dynamic state = t.state(find.byType(Drive));
    state.poll.cancel();
    Transfers(state).applyJobs([
      job('upload', 'failed')..['Upload'] = true,
      job('download', 'failed'),
      job('finished', 'done')..['Upload'] = true,
    ]);
    state.update(() {
      state.transferView = true;
      state.jobFilter = '失败';
    });
    await t.pump();
    final retry = find.widgetWithText(TextButton, '全部重试');
    expect(retry, findsOneWidget);
    await t.tap(retry);
    await t.pumpAndSettle();
    expect(fake.ops.where((op) => op == 'retryFailedUploads'), hasLength(1));
    expect(state.jobs.map((j) => j['State']), ['queued', 'failed', 'done']);
    expect(t.widget<TextButton>(retry).onPressed, isNull);
  });

  testWidgets('close with no transfers hides to tray without exiting', (
    t,
  ) async {
    final calls = <String>[];
    const tray = MethodChannel('wingdrive/tray');
    t.binding.defaultBinaryMessenger.setMockMethodCallHandler(tray, (
      call,
    ) async {
      calls.add(call.method);
      return null;
    });
    addTearDown(
      () =>
          t.binding.defaultBinaryMessenger.setMockMethodCallHandler(tray, null),
    );
    await t.pumpWidget(
      MaterialApp(home: Drive(createCore: Fake.new, native: true)),
    );
    await t.pumpAndSettle();
    final dynamic state = t.state(find.byType(Drive));
    state.poll.cancel();
    state.onWindowClose();
    await t.pump();
    expect(calls, ['hide']);
    expect(find.byType(Drive), findsOneWidget);
  });

  testWidgets('delta updates keep other rows and recover a mismatched key', (
    t,
  ) async {
    final fake = DeltaFake();
    fake.replies.addAll([
      {
        'Cursor': 'a',
        'Full': [job('x', 'running'), job('y', 'paused')],
      },
      {'Cursor': 'a', 'Count': 2},
      {
        'Cursor': 'b',
        'Count': 2,
        'Changes': [
          {'Index': 0, 'Item': job('x', 'running', 20)},
        ],
      },
      {
        'Cursor': 'c',
        'Count': 2,
        'Changes': [
          {'Index': 0, 'Item': job('wrong', 'done')},
        ],
      },
      {
        'Cursor': 'd',
        'Full': [job('x', 'done', 100)],
      },
    ]);
    await t.pumpWidget(MaterialApp(home: Drive(createCore: () => fake)));
    await t.pumpAndSettle();
    final dynamic state = t.state(find.byType(Drive));
    Future<void> tick() => t.pump(const Duration(milliseconds: 600));
    final old = state.jobs;
    await tick();
    expect(identical(state.jobs, old), true);
    await tick();
    expect(state.jobs.first['Done'], 20);
    expect(identical(state.jobs.last, old.last), true);
    await tick();
    expect(state.jobs.first['Key'], 'x');
    expect(state.jobError, isNotNull);
    await tick();
    expect(state.jobs.single['State'], 'done');
    expect(state.jobError, isNull);
    await tick();
    expect(fake.cursors, ['', 'a', 'a', 'b', '']);
  });

  testWidgets('background notifications group failures and respect mute', (
    t,
  ) async {
    final fake = Fake();
    final calls = <String>[];
    for (final name in [
      'window_manager',
      'wingdrive/tray',
      'wingdrive/integration',
    ]) {
      final channel = MethodChannel(name);
      t.binding.defaultBinaryMessenger.setMockMethodCallHandler(channel, (
        call,
      ) async {
        if (name == 'wingdrive/tray') calls.add(call.method);
        return null;
      });
      addTearDown(
        () => t.binding.defaultBinaryMessenger.setMockMethodCallHandler(
          channel,
          null,
        ),
      );
    }
    await t.pumpWidget(
      MaterialApp(home: Drive(createCore: () => fake, native: true)),
    );
    await t.pumpAndSettle();
    final dynamic state = t.state(find.byType(Drive));
    state.poll.cancel();
    final apply = Transfers(state).applyJobs;
    apply([job('old', 'failed')], initial: true);
    apply([job('old', 'failed'), job('x', 'running')]);
    apply([job('old', 'failed'), job('x', 'done')]);
    apply([job('a', 'failed'), job('b', 'running')]);
    apply([job('a', 'failed'), job('b', 'done')]);
    apply([job('a', 'failed'), job('b', 'done')]);
    state.notifications = false;
    apply([job('c', 'running')]);
    apply([job('c', 'done')]);
    await t.pump();
    expect(calls, ['complete', 'failed']);
  });

  testWidgets('Windows settings and view persist across restarts', (t) async {
    final temp = Directory.systemTemp.createTempSync('wing-prefs-');
    addTearDown(() => temp.deleteSync(recursive: true));
    final file = File('${temp.path}/window.json');
    final prefs = WindowPreferences(file);
    const system = MethodChannel('wingdrive/integration');
    t.binding.defaultBinaryMessenger.setMockMethodCallHandler(
      system,
      (_) async => 0,
    );
    addTearDown(
      () => t.binding.defaultBinaryMessenger.setMockMethodCallHandler(
        system,
        null,
      ),
    );
    t.view.devicePixelRatio = 1;
    t.view.physicalSize = const Size(1100, 980);
    addTearDown(t.view.reset);
    Future<void> boot() async {
      await t.pumpWidget(const SizedBox());
      await t.pumpWidget(
        MaterialApp(
          home: Drive(createCore: Fake.new, preferences: prefs),
        ),
      );
      await t.pumpAndSettle();
    }

    Future<void> press(Finder f) async {
      await t.tap(f);
      await t.pump();
      await t.pump(const Duration(milliseconds: 500));
      await t.pump();
    }

    await boot();
    await press(find.byTooltip('网格视图'));
    await press(find.text('大小'));
    await press(find.text('Windows 设置'));
    await press(find.text('后台传输通知'));
    await press(find.text('关闭'));
    await boot();
    expect(find.byTooltip('列表视图'), findsOneWidget);
    expect(prefs.load()!.sort, 'Size');
    expect(prefs.load()!.notifications, false);
    await press(find.text('Windows 设置'));
    await press(find.text('记住文件视图'));
    await press(find.text('关闭'));
    await boot();
    expect(find.byTooltip('网格视图'), findsOneWidget);
    expect(prefs.load()!.sort, 'Name');
    expect(prefs.load()!.notifications, false);
    file.writeAsStringSync('{');
    expect(prefs.load(), isNull);
  });
}
