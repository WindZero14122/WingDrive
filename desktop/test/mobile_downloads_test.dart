import 'dart:async';

import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:wingdrive/mobile.dart';
import 'package:wingdrive/core.dart';

const _owned =
    '/fixture/transfers/12345678-1234-1234-1234-123456789abc/demo.txt';

class _DownloadFake extends Core {
  final calls = <String>[];
  final jobs = <Map<String, dynamic>>[];
  String filename = 'demo.txt';
  bool lose = false;
  bool malformed = false;
  bool unknownJobs = false;
  bool sendCounters = false;
  final deltaRequests = <Map<String, dynamic>>[];
  Completer<void>? enqueueGate;
  @override
  Future<void> start() async {}
  @override
  Future<dynamic> call(
    String op, {
    String family = '',
    String path = '.',
    String? local,
    Map<String, dynamic> options = const {},
    void Function(String)? onCode,
  }) async {
    calls.add(op);
    switch (op) {
      case 'restore':
        return true;
      case 'list':
        return [
          {
            'Name': filename,
            'Dir': false,
            'ID': 'cloud-fixture',
            'Size': 3,
            'Modified': '2026-12-19',
          },
        ];
      case 'jobs':
        if (options['Delta'] == true) {
          deltaRequests.add(options);
          if (sendCounters) {
            return {'Full': jobs, 'UploadBytes': 123, 'DownloadBytes': 456};
          }
        }
        return unknownJobs ? null : jobs;
      case 'enqueue':
        final task = Map<String, dynamic>.from(
          (options['Tasks'] as List).single as Map,
        );
        expect(task, {
          'Local': _owned,
          'Family': '',
          'Upload': false,
          'Path': 'demo.txt',
          'ID': 'cloud-fixture',
          'Size': 3,
        });
        jobs.add({'Key': 'job-1', 'State': 'done', 'Done': 3, ...task});
        if (enqueueGate != null) await enqueueGate!.future;
        if (lose) throw 'private upstream detail';
        return malformed ? [] : jobs;
      default:
        throw StateError(op);
    }
  }
}

void main() {
  late _DownloadFake client;
  late List<MethodCall> calls;
  String path = _owned;
  Object? saveResult;
  bool nativeError = false;
  setUp(() {
    client = _DownloadFake();
    calls = [];
    path = _owned;
    saveResult = null;
    nativeError = false;
    TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger
        .setMockMethodCallHandler(mobileDownloadDocuments, (call) async {
          calls.add(call);
          switch (call.method) {
            case 'reserve':
              return path;
            case 'save':
              expect(call.arguments, {'path': _owned, 'expectedSize': 3});
              if (nativeError)
                throw PlatformException(code: 'error', message: 'private path');
              return saveResult;
            default:
              throw StateError(call.method);
          }
        });
  });
  tearDown(() {
    TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger
        .setMockMethodCallHandler(mobileDownloadDocuments, null);
  });
  Future<void> start(WidgetTester t) async {
    await t.pumpWidget(MobileDrive(create: () => client));
    await t.pumpAndSettle();
  }

  Future<void> download(WidgetTester t) async {
    await t.tap(find.byTooltip('下载到应用'));
    await t.pumpAndSettle();
  }

  testWidgets(
    'transfer center requests real counters and tolerates legacy jobs',
    (t) async {
      client.sendCounters = true;
      await start(t);
      await t.tap(find.byTooltip('传输中心'));
      await t.pumpAndSettle();
      expect(client.deltaRequests.single, {'Delta': true, 'Cursor': ''});
      expect(find.text('上传 0.00 MB/s'), findsOneWidget);
      expect(find.text('下载 0.00 MB/s'), findsOneWidget);
      client.sendCounters = false;
      await t.tap(find.byTooltip('刷新下载'));
      await t.pumpAndSettle();
      expect(find.text('上传 —'), findsOneWidget);
      expect(find.text('下载 —'), findsOneWidget);
    },
  );

  testWidgets(
    'reserves and queues exactly one matching file; export cancel, error and success keep copy',
    (t) async {
      await start(t);
      await download(t);
      expect(calls.single.method, 'reserve');
      expect(calls.single.arguments, 'demo.txt');
      expect(find.text('传输中心'), findsOneWidget);
      expect(find.textContaining('已完成'), findsOneWidget);
      await t.tap(find.byTooltip('另存到设备'));
      await t.pumpAndSettle();
      expect(find.text('已保存到所选位置'), findsNothing);
      nativeError = true;
      await t.tap(find.byTooltip('另存到设备'));
      await t.pumpAndSettle();
      expect(find.text('保存失败，应用内的下载副本仍保留'), findsOneWidget);
      expect(find.textContaining('private'), findsNothing);
      nativeError = false;
      saveResult = true;
      await t.tap(find.byTooltip('另存到设备'));
      await t.pumpAndSettle();
      expect(find.text('已保存到所选位置'), findsOneWidget);
      expect(calls.map((c) => c.method), ['reserve', 'save', 'save', 'save']);
      expect(client.calls.where((op) => op == 'enqueue'), hasLength(1));
    },
  );
  testWidgets('lost receipt stays on browser and cannot repeat the same file', (
    t,
  ) async {
    client.lose = true;
    await start(t);
    await download(t);
    expect(find.textContaining('未收到下载确认'), findsOneWidget);
    expect(find.textContaining('private'), findsNothing);
    await download(t);
    expect(calls.map((c) => c.method), ['reserve']);
    expect(client.calls.where((op) => op == 'enqueue'), hasLength(1));
    await t.tap(find.byTooltip('传输中心'));
    await t.pumpAndSettle();
    expect(find.textContaining('已完成'), findsOneWidget);
  });
  testWidgets('wrong reserve path or unsafe cloud name cannot touch queue', (
    t,
  ) async {
    path = '/fixture/else/demo.txt';
    await start(t);
    await download(t);
    expect(client.calls, isNot(contains('enqueue')));
    expect(calls.map((c) => c.method), ['reserve']);
    client.filename = '../private';
    await t.tap(find.byTooltip('刷新'));
    await t.pumpAndSettle();
    await download(t);
    expect(calls, hasLength(1));
    expect(client.calls, isNot(contains('enqueue')));
  });
  testWidgets(
    'malformed enqueue reply does not claim acceptance or release the copy',
    (t) async {
      client.malformed = true;
      await start(t);
      await download(t);
      expect(find.textContaining('未收到下载确认'), findsOneWidget);
      expect(calls.map((c) => c.method), ['reserve']);
    },
  );
  test('mobile bootstrap owns the mutable copy before the wipe', () {
    final original = Uint8List.fromList(List.filled(32, 7))
        .asUnmodifiableView();
    final m = <String, dynamic>{'key': original};
    final key = takeMobileBootstrapKey(m);
    expect(m.containsKey('key'), isFalse);
    key.fillRange(0, key.length, 0);
    expect(original.every((x) => x == 7), isTrue);
  });
  testWidgets(
    'timed-out queue response is uncertain, late reply does not cause a second enqueue',
    (t) async {
      client.enqueueGate = Completer<void>();
      await start(t);
      await t.tap(find.byTooltip('下载到应用'));
      await t.pump();
      await t.pump(const Duration(seconds: 26));
      await t.pumpAndSettle();
      expect(find.textContaining('未收到下载确认'), findsOneWidget);
      client.enqueueGate!.complete();
      await t.pumpAndSettle();
      await download(t);
      expect(client.calls.where((op) => op == 'enqueue'), hasLength(1));
      expect(calls.map((c) => c.method), ['reserve']);
    },
  );
  testWidgets(
    'save does not export if same queued identity reports a changed size',
    (t) async {
      await start(t);
      await download(t);
      client.jobs.single['Size'] = 4;
      client.jobs.single['Done'] = 4;
      await t.tap(find.byTooltip('另存到设备'));
      await t.pumpAndSettle();
      expect(find.text('下载记录已变化，请刷新后再保存'), findsOneWidget);
      expect(calls.map((c) => c.method), ['reserve']);
    },
  );
}
