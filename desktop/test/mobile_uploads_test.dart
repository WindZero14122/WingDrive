import 'dart:async';

import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:wingdrive/mobile.dart';

import 'mobile_test.dart' show FakeMobile;

const _owner = 'aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa';
const _id = 'bbbbbbbb-bbbb-4bbb-bbbb-bbbbbbbbbbbb';
const _key = 'cccccccccccccccccccccccccccccccc';
const _proof = 'dddddddddddddddddddddddddddddddd';
const _identity =
    'eeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeee';
const _sha = 'ffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffff';
const _local =
    '/data/user/0/dev.wingdrive.mobile/no_backup/recoverable-uploads-v1/$_owner/$_id/data/fixture.txt';

class _UploadCore extends FakeMobile {
  String owner = _owner;
  int enqueues = 0, logouts = 0, proofReads = 0, proofAcks = 0;
  bool positiveProof = false,
      wrongDigest = false,
      changeOwnerAfterProof = false;
  List<Map<String, Object?>> families = [];
  bool lost = false;
  List<Map<String, Object?>> jobs = [];

  @override
  Future<dynamic> call(
    String op, {
    String family = '',
    String path = '.',
    String? local,
    Map<String, dynamic> options = const {},
    void Function(String)? onCode,
  }) async {
    switch (op) {
      case 'logout':
        logouts++;
        return null;
      case 'accounts':
        return [
          {'Current': true, 'ID': owner},
        ];
      case 'families':
        return families;
      case 'jobs':
        return jobs;
      case 'androidUploadCompletionProof':
        proofReads++;
        expect(options, {
          'Account': _owner,
          'Key': _key,
          'Size': 3,
          'StagedIdentity': _identity,
          'ContentSha256': _sha,
        });
        expect(family, '');
        expect(path, '.');
        expect(local, _local);
        if (changeOwnerAfterProof) owner = _key;
        return positiveProof
            ? {
                'verified': true,
                'proofId': _proof,
                'contentSha256': wrongDigest ? _identity : _sha,
              }
            : {'verified': false};
      case 'androidUploadCompletionAck':
        proofAcks++;
        expect(options['ProofId'], _proof);
        return {'acknowledged': true};
      case 'enqueue':
        enqueues++;
        expect(options['Tasks'], [
          {
            'Local': _local,
            'Family': '',
            'Path': '.',
            'Upload': true,
            'Dir': false,
            'Size': 3,
          },
        ]);
        if (lost) throw StateError('network details not shown');
        return jobs = [_job()];
      default:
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
}

Map<String, Object?> _job({int size = 3}) => {
  'Local': _local,
  'Family': '',
  'Path': '.',
  'Upload': true,
  'Dir': false,
  'Size': size,
  'Key': _key,
  'State': 'done',
  'Done': 3,
};

class _Bridge {
  String? state;
  int begins = 0, marks = 0, discards = 0, releases = 0, releaseAcks = 0;
  bool attestedStaging = false;
  String family = '';
  bool changeOwnerAfterPick = false;
  bool cancelPicker = false;
  bool rejectMark = false;
  bool unreadable = false;
  String? pickerFailure;
  Completer<List<Object?>>? delayedJournal;
  bool differentOwnerLocal = false;

  Map<String, Object?> row() => {
    'id': _id,
    'local': differentOwnerLocal ? _local.replaceFirst(_owner, _key) : _local,
    'name': 'fixture.txt',
    'size': 3,
    'directory': '.',
    'family': family,
    'state': state,
    'discardable': state == 'ready',
    if (state == 'queued' || state == 'released') 'key': _key,
    if (attestedStaging) ...{
      'stagedIdentity': _identity,
      'contentSha256': _sha,
    },
    if (state == 'released') 'proofId': _proof,
  };

  void install(WidgetTester t, _UploadCore core) {
    final messenger = t.binding.defaultBinaryMessenger;
    messenger.setMockMethodCallHandler(mobileDownloadDocuments, (call) async {
      expect(call.arguments['account'], _owner);
      switch (call.method) {
        case 'pickRecoverableUpload':
          expect(call.arguments['family'], '');
          expect(call.arguments['directory'], '.');
          if (cancelPicker) return null;
          if (pickerFailure != null) {
            throw PlatformException(
              code: pickerFailure!,
              message: 'private-provider-message',
              details: 'private-path-details',
            );
          }
          state = 'ready';
          if (changeOwnerAfterPick) core.owner = _key;
          return row();
        case 'listRecoverableUploads':
          if (unreadable) throw PlatformException(code: 'unavailable');
          if (delayedJournal != null) return await delayedJournal!.future;
          return [if (state != null) row()];
        case 'beginRecoverableUpload':
          expect(call.arguments['id'], _id);
          expect(state, 'ready');
          begins++;
          state = 'uncertain';
          return row();
        case 'discardRecoverableUpload':
          expect(call.arguments['id'], _id);
          expect(state, 'ready');
          discards++;
          state = null;
          return true;
        case 'releaseCompletedRecoverableUpload':
          expect(call.arguments, {
            'account': _owner,
            'id': _id,
            'key': _key,
            'stagedIdentity': _identity,
            'contentSha256': _sha,
            'proofId': _proof,
          });
          expect(state, anyOf('queued', 'released'));
          releases++;
          state = 'released';
          return true;
        case 'acknowledgeRecoverableUploadRelease':
          expect(state, 'released');
          expect(call.arguments['proofId'], _proof);
          releaseAcks++;
          state = null;
          return true;
        case 'markRecoverableUploadQueued':
          expect(call.arguments['id'], _id);
          expect(call.arguments['key'], _key);
          expect(state, 'uncertain');
          marks++;
          if (rejectMark) return false;
          state = 'queued';
          return true;
        default:
          fail('Unexpected method ${call.method}');
      }
    });
    addTearDown(
      () => messenger.setMockMethodCallHandler(mobileDownloadDocuments, null),
    );
  }
}

Future<void> _launch(
  WidgetTester t,
  _UploadCore c,
  _Bridge b, {
  bool narrow = false,
}) async {
  if (narrow) {
    t.view.physicalSize = const Size(320, 640);
    t.view.devicePixelRatio = 1;
    t.platformDispatcher.textScaleFactorTestValue = 1.5;
    addTearDown(t.view.resetPhysicalSize);
    addTearDown(t.view.resetDevicePixelRatio);
    addTearDown(t.platformDispatcher.clearTextScaleFactorTestValue);
  }
  b.install(t, c);
  await t.pumpWidget(MobileDrive(create: () => c));
  await t.pumpAndSettle();
}

Future<void> _tap(WidgetTester t, Finder f) async {
  await t.tap(f);
  // A busy page may intentionally animate below a modal confirmation.
  for (var i = 0; i < 8; i++) {
    await t.pump(const Duration(milliseconds: 75));
  }
}

Future<void> _pick(WidgetTester t) => _tap(t, find.byTooltip('上传文件'));
Future<void> _recovery(WidgetTester t) async {
  await _tap(t, find.byTooltip('传输中心'));
  await _tap(t, find.byTooltip('待恢复上传'));
}

void main() {
  testWidgets(
    'transfer center automatically releases only new-format exact done copy',
    (t) async {
      final c = _UploadCore()
        ..positiveProof = true
        ..jobs = [
          {..._job(), 'StagedIdentity': _identity, 'StagedContentSha256': _sha},
        ];
      final b = _Bridge()
        ..state = 'queued'
        ..attestedStaging = true;
      await _launch(t, c, b);
      await _tap(t, find.byTooltip('传输中心'));
      expect(c.proofReads, 1);
      expect(b.releases, 1);
      expect(c.proofAcks, 1);
      expect(b.releaseAcks, 1);
      expect(c.enqueues, 0);
      expect(find.text('fixture.txt'), findsOneWidget);
    },
  );
  testWidgets(
    'after ordinary queue is cleared only exact durable proof releases private copy',
    (t) async {
      final c = _UploadCore()..positiveProof = true;
      final b = _Bridge()
        ..state = 'queued'
        ..attestedStaging = true;
      await _launch(t, c, b);
      await _recovery(t);
      expect(c.proofReads, 1);
      expect(b.releases, 1);
      expect(c.proofAcks, 1);
      expect(b.releaseAcks, 1);
      expect(c.enqueues, 0);
      expect(b.state, isNull);
    },
  );

  testWidgets(
    'ordinary completed row cannot substitute for absent or mismatched proof',
    (t) async {
      final c = _UploadCore()..jobs = [_job()];
      final b = _Bridge()
        ..state = 'queued'
        ..attestedStaging = true;
      await _launch(t, c, b);
      await _recovery(t);
      expect(c.proofReads, 1);
      expect(b.releases, 0);
      c.positiveProof = true;
      c.wrongDigest = true;
      await _tap(t, find.byTooltip('刷新待恢复上传'));
      expect(c.proofReads, 2);
      expect(b.releases, 0);
      expect(b.state, 'queued');
    },
  );

  testWidgets(
    'account changes between terminal proof and release never call native',
    (t) async {
      final c = _UploadCore()
        ..positiveProof = true
        ..changeOwnerAfterProof = true;
      final b = _Bridge()
        ..state = 'queued'
        ..attestedStaging = true;
      await _launch(t, c, b);
      await _recovery(t);
      expect(c.proofReads, 1);
      expect(b.releases, 0);
      expect(c.proofAcks, 0);
    },
  );

  testWidgets(
    'restart after exact native unlink refences tombstone then acknowledges',
    (t) async {
      final c = _UploadCore();
      final b = _Bridge()
        ..state = 'released'
        ..attestedStaging = true;
      await _launch(t, c, b);
      await _recovery(t);
      expect(c.proofReads, 0);
      expect(b.releases, 1);
      expect(c.proofAcks, 1);
      expect(b.releaseAcks, 1);
      expect(c.enqueues, 0);
    },
  );
  testWidgets(
    'READY discard requires local-only confirmation and never enqueues',
    (t) async {
      final c = _UploadCore(), b = _Bridge()..state = 'ready';
      await _launch(t, c, b);
      await _recovery(t);
      await _tap(t, find.text('删除本机暂存'));
      expect(find.text('删除本机暂存副本？'), findsOneWidget);
      await _tap(t, find.text('取消'));
      expect(b.discards, 0);
      await _tap(t, find.text('删除本机暂存'));
      await _tap(t, find.text('删除本机副本'));
      expect(b.discards, 1);
      expect(c.enqueues, 0);
      expect(b.begins, 0);
      expect(find.text('已删除本机暂存副本'), findsOneWidget);
    },
  );

  testWidgets('unconfirmed family never turns into personal upload', (t) async {
    final c = _UploadCore();
    final b = _Bridge()
      ..state = 'ready'
      ..family = '321';
    await _launch(t, c, b);
    await _recovery(t);
    expect(find.text('家庭云（未确认） · /fixture.txt'), findsOneWidget);
    expect(find.text('个人云 · /fixture.txt'), findsNothing);
    await _tap(t, find.text('继续上传'));
    expect(find.text('原家庭云当前无法确认，未提交上传。'), findsOneWidget);
    expect(find.text('确认上传'), findsNothing);
    expect(c.enqueues, 0);
    expect(b.begins, 0);
    c.families = [
      {'familyId': 321, 'remarkName': '个人云'},
    ];
    await _tap(t, find.text('继续上传'));
    expect(find.text('家庭云（个人云） · /fixture.txt'), findsOneWidget);
    expect(find.text('确认上传'), findsOneWidget);
    await _tap(t, find.text('稍后'));
    expect(c.enqueues, 0);
  });
  testWidgets('picker failures show only recognized local staging messages', (
    t,
  ) async {
    final c = _UploadCore(), b = _Bridge()..pickerFailure = 'upload_space';
    await _launch(t, c, b);
    await _pick(t);
    expect(find.text('本地空间不足，或无法检查可用空间。'), findsOneWidget);
    b.pickerFailure = 'private-unknown-code';
    await _pick(t);
    expect(find.text('无法选取上传文件，请重试。'), findsOneWidget);
    expect(find.textContaining('private-'), findsNothing);
    expect(c.enqueues, 0);
  });
  testWidgets(
    'phone confirms then enqueues exactly once and renders no fake speed',
    (t) async {
      final c = _UploadCore(), b = _Bridge();
      await _launch(t, c, b, narrow: true);
      await _pick(t);
      expect(c.enqueues, 0);
      await _tap(t, find.text('上传'));
      expect(c.enqueues, 1);
      expect(b.begins, 1);
      expect(b.marks, 1);
      expect(b.state, 'queued');
      expect(find.text('fixture.txt'), findsOneWidget);
      expect(find.textContaining('MB/s'), findsNothing);
      expect(t.takeException(), isNull);
    },
  );

  testWidgets(
    'cancel picker is no-op; defer confirmation keeps READY for manual upload',
    (t) async {
      final c = _UploadCore(), b = _Bridge()..cancelPicker = true;
      await _launch(t, c, b);
      await _pick(t);
      expect(find.text('确认上传'), findsNothing);
      expect(b.state, isNull);
      b.cancelPicker = false;
      await _pick(t);
      await _tap(t, find.text('稍后'));
      expect(c.enqueues, 0);
      expect(b.state, 'ready');
      await _recovery(t);
      await _tap(t, find.text('继续上传'));
      expect(c.enqueues, 0);
      await _tap(t, find.text('上传'));
      expect(c.enqueues, 1);
      expect(b.state, 'queued');
    },
  );

  testWidgets(
    'lost enqueue never resends; wrong size and duplicate evidence cannot reconcile',
    (t) async {
      final c = _UploadCore()..lost = true;
      final b = _Bridge();
      await _launch(t, c, b);
      await _pick(t);
      await _tap(t, find.text('上传'));
      expect(b.state, 'uncertain');
      await _recovery(t);
      expect(find.textContaining('回执待确认'), findsOneWidget);
      expect(find.text('继续上传'), findsNothing);
      c.jobs = [_job(size: 4)];
      await _tap(t, find.byTooltip('刷新待恢复上传'));
      expect(b.marks, 0);
      c.jobs = [_job(), _job()];
      await _tap(t, find.byTooltip('刷新待恢复上传'));
      expect(b.marks, 0);
      c.jobs = [_job()];
      await _tap(t, find.byTooltip('刷新待恢复上传'));
      expect(b.state, 'queued');
      expect(b.marks, 1);
      expect(c.enqueues, 1);
      expect(find.text('已加入传输队列'), findsOneWidget);
    },
  );

  testWidgets(
    'account change during picker prevents confirmation and queue mutation',
    (t) async {
      final c = _UploadCore(), b = _Bridge()..changeOwnerAfterPick = true;
      await _launch(t, c, b);
      await _pick(t);
      expect(find.text('确认上传'), findsNothing);
      expect(c.enqueues, 0);
      expect(b.begins, 0);
    },
  );

  testWidgets(
    'valid enqueue with failed journal acknowledgment does not re-enqueue',
    (t) async {
      final c = _UploadCore(), b = _Bridge()..rejectMark = true;
      await _launch(t, c, b);
      await _pick(t);
      await _tap(t, find.text('上传'));
      expect(c.enqueues, 1);
      expect(b.state, 'uncertain');
      await _tap(t, find.byTooltip('待恢复上传'));
      expect(c.enqueues, 1);
      expect(find.text('继续上传'), findsNothing);
      expect(find.textContaining('回执待确认'), findsOneWidget);
    },
  );

  for (final pending in <String?>['ready', 'uncertain', 'unreadable', null]) {
    testWidgets(
      'explicit logout warns when journal is $pending but does not block',
      (t) async {
        final c = _UploadCore(),
            b = _Bridge()..state = pending == 'unreadable' ? null : pending;
        b.unreadable = pending == 'unreadable';
        await _launch(t, c, b);
        await _tap(t, find.byType(PopupMenuButton<String>));
        await _tap(t, find.text('退出登录'));
        expect(find.text('退出当前账号？'), findsOneWidget);
        expect(
          find.textContaining('退出后可能无法再访问'),
          pending == 'ready' || pending == 'uncertain'
              ? findsOneWidget
              : findsNothing,
        );
        expect(
          find.textContaining('无法核对是否还有待恢复上传'),
          pending == 'unreadable' ? findsOneWidget : findsNothing,
        );
        expect(c.logouts, 0);
        await _tap(t, find.text('退出登录'));
        expect(c.logouts, 1);
        expect(b.begins, 0);
        expect(b.marks, 0);
      },
    );
  }

  testWidgets('staging path must belong to the verified account', (t) async {
    final c = _UploadCore(), b = _Bridge()..differentOwnerLocal = true;
    await _launch(t, c, b);
    await _pick(t);
    expect(find.text('确认上传'), findsNothing);
    expect(b.begins, 0);
    expect(c.enqueues, 0);
  });

  testWidgets(
    'stalled logout probe warns and allows logout; late reply is ignored',
    (t) async {
      final c = _UploadCore(), b = _Bridge()..state = 'ready';
      final late = b.delayedJournal = Completer<List<Object?>>();
      await _launch(t, c, b);
      await _tap(t, find.byType(PopupMenuButton<String>));
      await _tap(t, find.text('退出登录'));
      expect(find.text('退出当前账号？'), findsNothing);
      await t.pump(const Duration(seconds: 10));
      await t.pump(const Duration(milliseconds: 300));
      expect(find.textContaining('无法核对是否还有待恢复上传'), findsOneWidget);
      await _tap(t, find.text('退出登录'));
      expect(c.logouts, 1);
      late.complete([b.row()]);
      await t.pumpAndSettle();
      expect(find.text('退出当前账号？'), findsNothing);
      expect(c.enqueues, 0);
      expect(b.begins, 0);
      expect(b.marks, 0);
    },
  );

  testWidgets(
    'stalled recovery read releases Back; late UNCERTAIN reply cannot reconcile',
    (t) async {
      final c = _UploadCore()..jobs = [_job()];
      final b = _Bridge()..state = 'uncertain';
      final late = b.delayedJournal = Completer<List<Object?>>();
      await _launch(t, c, b);
      await _recovery(t);
      expect(find.text('待恢复上传'), findsOneWidget);
      await t.binding.handlePopRoute();
      await t.pump();
      expect(find.text('待恢复上传'), findsOneWidget);
      await t.pump(const Duration(seconds: 10));
      await t.pump(const Duration(milliseconds: 300));
      expect(find.text('暂时无法读取待恢复上传。'), findsOneWidget);
      await t.binding.handlePopRoute();
      await t.pumpAndSettle();
      expect(find.text('传输中心'), findsOneWidget);
      late.complete([b.row()]);
      await t.pumpAndSettle();
      expect(c.enqueues, 0);
      expect(b.begins, 0);
      expect(b.marks, 0);
    },
  );
}
