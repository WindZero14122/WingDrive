import 'dart:async';
import 'dart:io';

import 'package:flutter/foundation.dart' show compute;
import 'package:flutter/material.dart';
import 'package:flutter/gestures.dart' show PointerDeviceKind;
import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:wingdrive/core.dart';
import 'package:wingdrive/document.dart';
import 'package:wingdrive/main.dart';

class Fake extends Core {
  int many = 0;
  Object scanResult = 0;
  Map familySpace = {'capacity': 4096};
  Map personalSpace = {'nickname': '小翼', 'capacity': 2048, 'available': 1024};
  final listed = <(String, String)>[];
  List<Map> rules = [];
  bool multiple = false, second = false;
  final scan = Completer<bool>();
  @override
  void cancelScan() {
    scan.completeError('取消');
  }

  String noteName = 'notes.txt', noteText = '预览文字';
  bool gallery = false;
  final ops = <String>[];
  Map<String, dynamic>? mutation;
  bool saved = true;
  List pins = [];
  final tasks = <Map<String, dynamic>>[];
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
    ops.add(op);
    if (op == 'updateInfo')
      return {'Version': '0.6.1+20', 'Enabled': true, 'Online': false};
    if (op == 'space') return family.isEmpty ? personalSpace : familySpace;
    if (op == 'list') {
      listed.add((family, path));
      if (many > 0)
        return [
          for (var i = 0; i < many; i++)
            {
              'ID': '$i',
              'Name': 'file-${i.toString().padLeft(3, '0')}',
              'Size': 10,
              'Dir': false,
              'Modified': '2026-12-15',
            },
        ];
    }
    if (op == 'letters') return ['Z', 'Y'];
    if (op == 'mount') {
      mutation = {'Family': family, 'Path': path, 'Letter': options['ID']};
      return mutation;
    }
    if (op == 'backups') return rules;
    if (op == 'addBackup') {
      mutation = options;
      rules = [
        {
          'ID': 'test',
          'Local': local,
          'Path': path,
          'Family': family,
          'Paused': false,
        },
      ];
      return rules;
    }
    if (op == 'scanBackup') return scanResult;
    if (op == 'pauseBackup') {
      rules.single['Paused'] = true;
      return rules;
    }
    if (op == 'removeBackup') {
      rules = [];
      return rules;
    }
    if (op == 'accountAlias') {
      mutation = options;
      return [
        {
          'ID': 'a',
          'Current': true,
          'Alias': options['target'],
          'Label': '130****0001',
        },
      ];
    }
    if (op == 'accounts')
      return [
        {
          'Current': true,
          'ID': second ? 'b' : 'a',
          'Label': second ? '130****0002' : '130****0001',
        },
        if (multiple)
          {
            'Current': false,
            'ID': second ? 'a' : 'b',
            'Label': second ? '130****0001' : '130****0002',
          },
      ];
    if (op == 'switchAccount') {
      mutation = options;
      second = true;
      noteName = 'new.txt';
      pins = [];
      tasks.clear();
      return true;
    }
    if (op == 'addAccount') return scan.future;
    if (op == 'portalStatus') return true;
    if (op == 'recycle')
      return {
        'Total': 1,
        'More': false,
        'Items': [
          {
            'ID': '91',
            'Name': 'old.md',
            'Dir': false,
            'Known': true,
            'Modified': '2026-12-15',
            'Path': '/notes',
          },
        ],
      };
    if (op == 'share') {
      mutation = options;
      return {'URL': 'https://cloud.189.cn/t/abcd1234', 'Password': '1234'};
    }
    if (op == 'inspectShare') {
      mutation = options;
      return ['a.txt', 'b.txt'];
    }
    if (op == 'limits') return {'Parallel': 3, 'UpKiB': 0, 'DownKiB': 0};
    if (op == 'setLimits') {
      mutation = options;
      return tasks;
    }
    if (op == 'jobs') return tasks.toList();
    if (op == 'reverseSync') {
      mutation = options;
      tasks[0] = {
        ...tasks.single,
        'Upload': false,
        'Path': 'docs/photo.png',
        'Key': 'reversed',
      };
      return [
        for (final j in tasks) {...j, 'Upload': false, 'State': 'queued'},
      ];
    }
    if (const {'keepBoth', 'skip', 'replace'}.contains(op)) {
      mutation = options;
      return [
        for (final j in tasks)
          {...j, 'State': op == 'skip' ? 'skipped' : 'done'},
      ];
    }
    if (const {
      'pause',
      'resume',
      'pauseAll',
      'resumeAll',
      'discard',
      'clearDone',
    }.contains(op)) {
      if (op == 'clearDone') {
        tasks.removeWhere((j) => j['State'] == 'done');
      } else if (op == 'discard') {
        tasks.removeWhere((j) => j['Key'] == options['ID']);
      } else {
        for (final j in tasks) {
          if (j['State'] != 'done' &&
              (op.endsWith('All') || j['Key'] == options['ID'])) {
            j['State'] = op.startsWith('pause') ? 'paused' : 'running';
          }
        }
      }
      return tasks.toList();
    }
    if (options.isNotEmpty) mutation = options;
    if (op == 'enqueue') return tasks;
    if (op == 'text') return {'text': noteText, 'truncated': true};
    if (op == 'image' || op == 'thumb')
      return 'iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAACklEQVR42mNkAAAAAgABSK+kcQAAAABJRU5ErkJggg==';
    if (gallery && op == 'list')
      return [
        for (final name in ['a.png', 'b.png'])
          {
            'Name': name,
            'ID': name,
            'Dir': false,
            'Size': 68,
            'Modified': '2026-12-16',
          },
      ];
    if (op == 'pins') return pins;
    if (op == 'savePins') {
      pins = options['pins'];
      return null;
    }
    if (op == 'restore') return saved;
    if (op == 'logout') saved = false;
    if (op == 'login') throw '等待扫码';
    if (op == 'families')
      return [
        {'familyId': 12, 'remarkName': '我们的家'},
      ];
    if (op == 'list')
      return [
        {
          'ID': '2',
          'Name': path == '.' ? noteName : 'inside.txt',
          'Dir': false,
          'Size': 8,
          'Modified': '2026-12-15 12:10',
        },
        {
          'ID': '1',
          'Name': family == '12'
              ? '家庭相册'
              : path == '.'
              ? '工作资料'
              : '文件内容',
          'Dir': true,
          'Modified': '2026-12-15 12:10',
        },
      ];
    return true;
  }
}

Future<void> openFileByName(WidgetTester t, String name) async {
  await t.tap(find.text(name));
  await t.pump(const Duration(milliseconds: 60));
  await t.tap(find.text(name));
  await t.pumpAndSettle();
}

void main() {
  bulkUploadTests();
  testWidgets(
    'drive mapping needs consent, retains selected folder and disconnects',
    (t) async {
      final fake = Fake();
      t.view.physicalSize = const Size(1100, 950);
      t.view.devicePixelRatio = 1;
      addTearDown(t.view.reset);
      await t.pumpWidget(MaterialApp(home: Drive(createCore: () => fake)));
      await t.pumpAndSettle();
      await openFileByName(t, '工作资料');
      Future<void> press(String label) async {
        await t.tap(find.text(label).first);
        await t.pump();
        await t.pump(const Duration(milliseconds: 400));
        await t.pump();
      }

      await press('虚拟磁盘');
      expect(find.text('个人云:/工作资料'), findsOneWidget);
      await press('取消');
      expect(fake.ops, isNot(contains('mount')));
      await press('虚拟磁盘');
      await press('Z:');
      await t.tap(find.text('Y:').last);
      await t.pump(const Duration(milliseconds: 400));
      await t.pump(const Duration(milliseconds: 400));
      await press('只读挂载');
      expect(fake.mutation, {'Family': '', 'Path': '工作资料', 'Letter': 'Y'});
      await press('只读磁盘 Y:');
      await press('断开磁盘');
      expect(fake.ops, contains('unmount'));
      expect(find.text('虚拟磁盘'), findsOneWidget);
    },
  );
  testWidgets('folder backup needs consent and stops scanning when paused', (
    t,
  ) async {
    final fake = Fake();
    t.view.physicalSize = const Size(1100, 950);
    t.view.devicePixelRatio = 1;
    addTearDown(t.view.reset);
    await t.pumpWidget(
      MaterialApp(
        home: Drive(
          createCore: () => fake,
          pickDirectory: ({String? confirmButtonText}) async => r'D:\资料',
        ),
      ),
    );
    await t.pumpAndSettle();
    Future<void> press(Finder item) async {
      await t.tap(item);
      await t.pump();
      await t.pump(const Duration(milliseconds: 400));
      await t.pump();
    }

    await press(find.text('备份与同步'));
    await press(find.text('添加文件夹'));
    await press(find.text('备份到此处'));
    expect(fake.rules, isEmpty);
    expect(find.textContaining('个人云:/资料'), findsOneWidget);
    await press(find.text('双向同步'));
    expect(find.text('启用同步'), findsOneWidget);
    expect(find.textContaining('单侧删除会被补回'), findsOneWidget);
    await press(find.text('单向备份'));
    fake.scanResult = {'Added': 0, 'Links': 8, 'Pending': true};
    await press(find.text('启用备份'));
    expect(fake.mutation?['TwoWay'], false);
    await t.pump(const Duration(seconds: 1));
    expect(fake.ops.where((op) => op == 'scanBackup'), hasLength(1));
    await press(find.text('备份与同步'));
    expect(find.textContaining('链接 8'), findsOneWidget);
    expect(find.textContaining('后续扫描'), findsOneWidget);
    await press(find.byTooltip('暂停备份'));
    expect(fake.rules.single['Paused'], true);
    await t.pump(const Duration(minutes: 6));
    expect(fake.ops.where((op) => op == 'scanBackup'), hasLength(1));
    await press(find.text('备份与同步'));
    await press(find.byTooltip('移除规则'));
    await press(find.text('移除'));
    expect(fake.rules, isEmpty);
  });
  test('Explorer rejects relative, network and deceptive paths', () {
    expect(validUploadPath(r'D:\资料\a b.pdf'), isTrue);
    for (final path in [
      r'C:\',
      r'C:\..\a',
      r'\\server\share',
      r'C:\a:b',
      'C:\\a\u202eb',
      r'.\x',
    ]) {
      expect(validUploadPath(path), isFalse);
    }
  });
  for (final confirm in [false, true]) {
    testWidgets('Explorer upload requires confirmation: $confirm', (t) async {
      final fake = Fake();
      final local = File('pubspec.yaml').absolute.path;
      if (!confirm) {
        t.view.physicalSize = const Size(420, 388);
        t.view.devicePixelRatio = 1;
        addTearDown(t.view.reset);
      }
      await t.pumpWidget(
        MaterialApp(
          home: Drive(createCore: () => fake, uploadPath: local),
        ),
      );
      await t.pumpAndSettle();
      await t.pump(const Duration(milliseconds: 650));
      await t.pumpAndSettle();
      expect(find.text('上传 · 130****0001'), findsOneWidget);
      expect(find.text(local), findsOneWidget);
      expect(fake.ops, isNot(contains('enqueue')));
      if (confirm) {
        await t.tap(find.byType(DropdownButton<String>));
        await t.pumpAndSettle();
        await t.tap(find.textContaining('我们的家').last);
        await t.pumpAndSettle();
        await t.tap(find.text('家庭相册'));
        await t.pumpAndSettle();
      }
      await t.tap(find.text(confirm ? '上传到此处' : '取消'));
      await t.pump();
      if (confirm) {
        await t.runAsync(
          () => Future<void>.delayed(const Duration(milliseconds: 100)),
        );
        await t.pumpAndSettle();
        expect(fake.mutation?['Tasks'], [
          {
            'Upload': true,
            'Local': local,
            'Dir': false,
            'Family': '12',
            'Path': '家庭相册',
          },
        ]);
      } else {
        expect(fake.ops, isNot(contains('enqueue')));
      }
    }, skip: !Platform.isWindows);
  }
  for (final choice in {
    '切换传输方向': 'reverseSync',
    '保留两份': 'keepBoth',
    '跳过': 'skip',
    '覆盖': 'replace',
  }.entries) {
    testWidgets('resolve conflict ${choice.value} only after user choice', (
      t,
    ) async {
      final fake = Fake();
      fake.tasks.add({
        'Key': 'abc',
        'TwoWay': choice.value == 'reverseSync',
        'Upload': true,
        'Family': '',
        'Local': r'C:\source\photo.png',
        'Path': 'docs',
        'Size': 12,
        'Done': 0,
        'State': 'conflict',
      });
      await t.pumpWidget(MaterialApp(home: Drive(createCore: () => fake)));
      await t.pumpAndSettle();
      Future<void> tap(String text) async {
        await t.tap(find.text(text).first);
        await t.pumpAndSettle();
      }

      await tap('传输中心');
      await tap('待处理');
      await tap('处理');
      if (choice.value == 'reverseSync')
        expect(find.text('同步冲突 · 本地到云端'), findsOneWidget);
      expect(find.byType(SelectableText), findsOneWidget);
      await tap('稍后处理');
      expect(fake.ops, isNot(contains(choice.value)));
      await tap('处理');
      await tap(choice.key);
      if (choice.value == 'replace') {
        expect(fake.ops, isNot(contains('replace')));
        await tap('取消');
        await tap('处理');
        await tap('覆盖');
        await tap('确认覆盖');
      }
      expect(fake.ops.where((v) => v == choice.value), hasLength(1));
      if (choice.value == 'reverseSync')
        expect(fake.ops, isNot(contains('replace')));
      expect(fake.mutation, {'ID': 'abc'});
      if (choice.value == 'reverseSync') {
        await t.pump(const Duration(milliseconds: 650));
        await t.pumpAndSettle();
        await tap('处理');
        expect(find.text('同步冲突 · 云端到本地'), findsOneWidget);
        expect(
          find.descendant(
            of: find.byType(AlertDialog),
            matching: find.text(r'C:\source\photo.png'),
          ),
          findsOneWidget,
        );
        await tap('稍后处理');
        expect(fake.ops, isNot(contains('replace')));
      } else {
        expect(find.text('处理'), findsNothing);
      }
    });
  }
  testWidgets(
    'folder upload menu and mixed selection download retain directory IDs',
    (t) async {
      final fake = Fake();
      await t.pumpWidget(
        MaterialApp(
          home: Drive(
            createCore: () => fake,
            pickDirectory: ({String? confirmButtonText}) async => r'C:\Tree',
          ),
        ),
      );
      await t.pumpAndSettle();
      Future<void> tap(Finder f) async {
        await t.tap(f);
        await t.pumpAndSettle();
      }

      await tap(find.text('上传'));
      await tap(find.text('上传文件夹'));
      expect(fake.mutation!['Tasks'].single, {
        'Upload': true,
        'Dir': true,
        'Path': '.',
        'Family': '',
        'Local': r'C:\Tree',
      });
      await tap(find.byType(Checkbox).first);
      await tap(find.byTooltip('更多操作'));
      await tap(find.text('下载'));
      final tasks = fake.mutation!['Tasks'] as List;
      expect(tasks, hasLength(2));
      expect(tasks.firstWhere((j) => j['Dir'])['ID'], '1');
      expect(tasks.firstWhere((j) => !j['Dir'])['Local'], r'C:\Tree\notes.txt');
    },
  );
  testWidgets(
    'close hides active transfers and explicit exit offers pause or cancel',
    (t) async {
      final fake = Fake();
      fake.tasks.add({
        'Key': 'x',
        'Family': '',
        'Local': 'x',
        'Path': 'x',
        'Size': 100,
        'Done': 55,
        'State': 'running',
        'Upload': false,
      });
      final messenger = t.binding.defaultBinaryMessenger;
      for (final name in ['window_manager', 'wingdrive/tray']) {
        final channel = MethodChannel(name);
        messenger.setMockMethodCallHandler(channel, (call) async {
          fake.ops.add(call.method);
          return null;
        });
        addTearDown(() => messenger.setMockMethodCallHandler(channel, null));
      }
      await t.pumpWidget(MaterialApp(home: Drive(createCore: () => fake)));
      await t.pumpAndSettle();
      final dynamic state = t.state(find.byType(Drive));
      state.onWindowClose();
      await t.pumpAndSettle();
      expect(fake.ops, contains('hide'));
      expect(fake.ops, isNot(contains('pauseAll')));
      expect(fake.tasks.single['State'], 'running');
      for (final label in ['取消', '暂停并退出']) {
        unawaited(Transfers(state).handleClose());
        await t.pumpAndSettle();
        await t.tap(find.text(label));
        await t.pumpAndSettle();
        if (label == '取消') expect(fake.ops, isNot(contains('pauseAll')));
      }
      expect(
        fake.ops,
        containsAllInOrder(['hide', 'pauseAll', 'setPreventClose', 'close']),
      );
      expect(fake.tasks.single['State'], 'paused');
    },
  );
  testWidgets('transfer settings save chosen concurrency and rate', (t) async {
    final fake = Fake();
    await t.pumpWidget(MaterialApp(home: Drive(createCore: () => fake)));
    await t.pumpAndSettle();
    Future<void> tap(Finder f) async {
      await t.tap(f);
      await t.pumpAndSettle();
    }

    await tap(find.text('传输设置'));
    await tap(find.text('3 个任务').first);
    await tap(find.text('2 个任务').last);
    await tap(find.text('不限速').first);
    await tap(find.text('256.0 KB/s').last);
    await tap(find.text('保存'));
    expect(fake.mutation?['Limits'], {
      'Parallel': 2,
      'UpKiB': 256,
      'DownKiB': 0,
    });
  });
  testWidgets(
    'transfer controls, filters, narrow layout and discard confirmation',
    (t) async {
      t.view.devicePixelRatio = 1;
      addTearDown(t.view.resetPhysicalSize);
      addTearDown(t.view.resetDevicePixelRatio);
      final fake = Fake();
      for (final name in ['a.bin', 'b.bin']) {
        final upload = name == 'a.bin';
        fake.tasks.add({
          'Key': name,
          'Family': '',
          'Local': 'C:\\tmp\\$name',
          'Path': upload ? '.' : name,
          'Size': 100,
          'Done': upload ? 25 : 100,
          'State': upload ? 'running' : 'done',
          'Upload': upload,
        });
      }
      await t.pumpWidget(MaterialApp(home: Drive(createCore: () => fake)));
      await t.pumpAndSettle();
      Future<void> tap(Finder f) async {
        await t.tap(f);
        await t.pumpAndSettle();
      }

      await tap(find.text('传输中心'));
      expect(find.textContaining('25.0%'), findsOneWidget);
      await tap(find.byTooltip('全部暂停'));
      expect(find.byTooltip('继续'), findsOneWidget);
      await tap(find.byTooltip('全部继续'));
      await tap(find.byTooltip('暂停'));
      await tap(find.byTooltip('继续'));
      await tap(find.text('下载'));
      expect(find.text('a.bin'), findsNothing);
      expect(find.text('b.bin'), findsOneWidget);
      await tap(find.byTooltip('清除已完成'));
      await tap(find.text('全部'));
      t.view.physicalSize = const Size(420, 420);
      await t.pumpAndSettle();
      await tap(find.byTooltip('暂停'));
      await tap(find.byTooltip('移除任务'));
      await tap(find.text('取消'));
      expect(fake.tasks, hasLength(1));
      await tap(find.byTooltip('移除任务'));
      await tap(find.text('确定'));
      expect(find.text('暂无传输任务'), findsOneWidget);
      await tap(find.byTooltip('返回文件夹'));
      expect(find.text('notes.txt'), findsOneWidget);
    },
  );
  testWidgets('Markdown renders safely and can switch back to source', (
    t,
  ) async {
    final fake = Fake()
      ..noteName = '资料.MD'
      ..noteText =
          '# 文档标题\n\n![外部图](https://example.invalid/p.png)\n\n![本地图](file:///C:/local.png)';
    await t.pumpWidget(MaterialApp(home: Drive(createCore: () => fake)));
    await t.pumpAndSettle();
    await openFileByName(t, fake.noteName);
    expect(find.text('文档标题', findRichText: true), findsOneWidget);
    expect(find.text('[图片：外部图]', findRichText: true), findsOneWidget);
    expect(find.text('[图片：本地图]', findRichText: true), findsOneWidget);
    expect(
      find.descendant(
        of: find.byType(DocumentView),
        matching: find.byType(Image),
      ),
      findsNothing,
    );
    await t.tap(find.byTooltip('查看原文'));
    await t.pumpAndSettle();
    expect(find.text(fake.noteText), findsOneWidget);
    await t.tap(find.byTooltip('排版预览'));
    await t.pumpAndSettle();
    expect(find.text('文档标题', findRichText: true), findsOneWidget);
    expect(fake.ops.where((op) => op == 'text'), hasLength(1));
  });
  testWidgets('completed downloads use task IDs for Windows actions', (
    t,
  ) async {
    final fake = Fake();
    for (final name in ['report.pdf', 'setup.exe']) {
      fake.tasks.add({
        'Key': 'id-$name',
        'Family': '',
        'Local': name,
        'Path': name,
        'Size': 8,
        'Done': 8,
        'State': 'done',
        'Upload': false,
        'CanOpen': name.endsWith('.pdf'),
      });
    }
    await t.pumpWidget(MaterialApp(home: Drive(createCore: () => fake)));
    await t.pumpAndSettle();
    await t.tap(find.text('传输中心'));
    await t.pumpAndSettle();
    expect(find.byTooltip('打开所在位置'), findsNWidgets(2));
    await t.tap(find.byTooltip('用默认应用打开'));
    await t.pumpAndSettle();
    expect(fake.mutation, {'ID': 'id-report.pdf'});
    await t.tap(find.byTooltip('打开所在位置').first);
    await t.pumpAndSettle();
    expect(fake.ops, containsAllInOrder(['openLocal', 'revealLocal']));
  });
  test('highlighted spans survive background processing', () async {
    const source = 'int main() { return 0; }';
    final span = await compute(colorCode, (source, 'c', false));
    expect(span.toPlainText(), source);
    expect(span.children?.length, greaterThan(1));
  });
  test('code highlighting preserves source in light and dark themes', () {
    for (final dark in [true, false]) {
      for (final lang in codeLanguages.values.toSet()) {
        const code = 'int main() { return 42; } // 测试\n';
        final span = colorCode((code, lang, dark));
        expect(span.toPlainText(), code, reason: lang);
        if (lang == 'c') expect(span.children?.length, greaterThan(1));
      }
    }
  });

  testWidgets(
    'text preview uses the selected file ID, marks truncation and closes',
    (t) async {
      final fake = Fake();
      await t.pumpWidget(MaterialApp(home: Drive(createCore: () => fake)));
      await t.pumpAndSettle();
      await openFileByName(t, 'notes.txt');
      expect(find.text('预览文字'), findsOneWidget);
      expect(find.textContaining('256 KiB'), findsOneWidget);
      expect(fake.ops.last, 'text');
      expect(fake.mutation!['ID'], '2');
      await t.tap(find.byType(CloseButton));
      await t.pumpAndSettle();
      expect(find.text('notes.txt'), findsOneWidget);
    },
  );
  testWidgets('gallery rotates, zooms and changes images', (t) async {
    final fake = Fake()..gallery = true;
    await t.pumpWidget(MaterialApp(home: Drive(createCore: () => fake)));
    await t.pumpAndSettle();
    await openFileByName(t, 'a.png');
    await t.tap(find.byTooltip('放大'));
    await t.pumpAndSettle();
    expect(
      t
          .widget<InteractiveViewer>(find.byType(InteractiveViewer))
          .transformationController!
          .value
          .getMaxScaleOnAxis(),
      greaterThan(1),
    );
    await t.tap(find.byTooltip('顺时针旋转'));
    await t.pumpAndSettle();
    expect(
      t
          .widget<RotatedBox>(
            find.descendant(
              of: find.byType(InteractiveViewer),
              matching: find.byType(RotatedBox),
            ),
          )
          .quarterTurns,
      1,
    );
    await t.tap(find.byTooltip('下一张'));
    await t.pumpAndSettle();
    expect(find.text('2 / 2'), findsOneWidget);
    expect(fake.mutation!['ID'], 'b.png');
  });
  Future<Fake> boot(WidgetTester t, {List pins = const []}) async {
    t.view.devicePixelRatio = 1;
    t.view.physicalSize = const Size(1100, 680);
    addTearDown(t.view.resetPhysicalSize);
    addTearDown(t.view.resetDevicePixelRatio);
    final fake = Fake()..pins = pins;
    await t.pumpWidget(MaterialApp(home: Drive(createCore: () => fake)));
    await t.pumpAndSettle();
    return fake;
  }

  testWidgets(
    'rename updates nested pins only on the active drive and logout can be cancelled',
    (t) async {
      final fake = await boot(
        t,
        pins: [
          {'Family': '', 'Path': '工作资料/项目'},
          {'Family': '12', 'Path': '工作资料/项目'},
        ],
      );
      await t.tap(find.byType(Checkbox).at(1));
      await t.pump(const Duration(milliseconds: 400));
      await t.pumpAndSettle();
      await t.tap(find.byTooltip('重命名'));
      await t.pump();
      await t.pump(const Duration(milliseconds: 400));
      await t.enterText(find.byType(TextFormField), '归档');
      await t.pump();
      await t.tap(find.text('确定'));
      await t.pumpAndSettle();
      expect(fake.pins, [
        {'Family': '', 'Path': '归档/项目'},
        {'Family': '12', 'Path': '工作资料/项目'},
      ]);
      await t.tap(find.text('退出登录'));
      await t.pumpAndSettle();
      await t.tap(find.text('取消'));
      await t.pumpAndSettle();
      expect(fake.ops, isNot(contains('logout')));
    },
  );
  testWidgets('pin, reopen from sidebar, unpin and clear recent folders', (
    t,
  ) async {
    final fake = await boot(t);
    await t.tap(find.byTooltip('打开'));
    await t.pump(const Duration(milliseconds: 400));
    await t.pumpAndSettle();
    expect(find.text('inside.txt'), findsOneWidget);
    await t.tap(find.byTooltip('收藏当前文件夹'));
    await t.pumpAndSettle();
    expect(fake.pins, [
      {'Family': '', 'Path': '工作资料'},
    ]);
    await t.tap(find.byTooltip('上一级'));
    await t.pumpAndSettle();
    await t.tap(find.byTooltip('个人云:/工作资料'));
    await t.pumpAndSettle();
    expect(find.text('inside.txt'), findsOneWidget);
    await t.tap(find.byTooltip('取消收藏').first);
    await t.pumpAndSettle();
    expect(fake.pins, isEmpty);
    await t.tap(find.byTooltip('清空最近访问'));
    await t.pumpAndSettle();
    expect(find.text('最近访问'), findsNothing);
  });
  for (final (caseName, familySpace, text) in <(String, Map, String)>[
    ('2GiB', {'maxFileSize': 2 << 30}, '2 GiB'),
    ('49GiB', {'maxFileSize': 49 << 30}, '49 GiB'),
    ('exact bytes', {'maxFileSize': 2000000000}, '约 1.86 GiB（2000000000 字节）'),
    ('missing', {}, '服务端未提供'),
    ('null', {'maxFileSize': null}, '服务端未提供'),
    ('zero', {'maxFileSize': 0}, '服务端未提供'),
    ('negative', {'maxFileSize': -1}, '服务端未提供'),
  ]) {
    testWidgets('family file limit in account profile: $caseName', (t) async {
      final narrow = caseName == '49GiB';
      final fake = Fake()
        ..familySpace = familySpace
        ..personalSpace = {
          'capacity': 2048,
          'available': 1024,
          'maxFileSize': 123,
        };
      t.view.devicePixelRatio = 1;
      t.view.physicalSize = Size(narrow ? 480 : 1100, 720);
      addTearDown(t.view.reset);
      await t.pumpWidget(
        MaterialApp(
          theme: narrow ? ThemeData.dark() : ThemeData.light(),
          home: Drive(createCore: () => fake),
        ),
      );
      await t.pumpAndSettle();
      if (narrow) {
        await t.tap(find.byType(DrawerButton));
        await t.pumpAndSettle();
      }
      await t.tap(find.text('切换账号'));
      await t.pumpAndSettle();
      await t.tap(find.byTooltip('账号资料'));
      await t.pump();
      await t.pump(const Duration(milliseconds: 500));
      await t.pump(const Duration(milliseconds: 500));
      expect(find.text('单文件上传上限：$text').hitTestable(), findsOneWidget);
      expect(find.textContaining('单文件上传上限'), findsOneWidget);
      expect(find.text('已用 1.0 KB / 2.0 KB，剩余 1.0 KB'), findsOneWidget);
      expect(fake.ops, isNot(contains('enqueue')));
      expect(t.takeException(), isNull);
    });
  }

  testWidgets('profile shows masked account, nickname and full family quota', (
    t,
  ) async {
    await boot(t);
    await t.tap(find.text('切换账号'));
    await t.pumpAndSettle();
    await t.tap(find.byTooltip('账号资料'));
    await t.pump();
    await t.pump(const Duration(milliseconds: 500));
    await t.pump(const Duration(milliseconds: 500));
    expect(find.text('小翼'), findsOneWidget);
    expect(find.text('已用 1.0 KB / 2.0 KB，剩余 1.0 KB'), findsOneWidget);
    expect(find.text('已用 4.0 KB / 4.0 KB，剩余 0 B'), findsOneWidget);
    expect(
      find.descendant(
        of: find.byType(AlertDialog),
        matching: find.text('130****0001'),
      ),
      findsOneWidget,
    );
  });
  for (final grid in [false, true]) {
    testWidgets('mouse marquee selects and clears visible tiles grid=$grid', (
      t,
    ) async {
      await boot(t);
      if (grid) {
        await t.tap(find.byTooltip('网格视图'));
        await t.pumpAndSettle();
      }
      final a = t.getCenter(find.text('工作资料')),
          b = t.getCenter(find.text('notes.txt'));
      await t.dragFrom(a, b - a, kind: PointerDeviceKind.mouse);
      await t.pumpAndSettle();
      expect(find.textContaining('已选 2 项'), findsOneWidget);
      await t.tapAt(b + const Offset(0, 180), kind: PointerDeviceKind.mouse);
      await t.pumpAndSettle();
      expect(find.textContaining('已选 0 项'), findsOneWidget);
      await t.tapAt(a, kind: PointerDeviceKind.mouse);
      await t.pump(const Duration(milliseconds: 400));
      await t.pumpAndSettle();
      expect(find.textContaining('已选 1 项'), findsOneWidget);
      await t.sendKeyDownEvent(LogicalKeyboardKey.controlLeft);
      await t.dragFrom(
        b - const Offset(18, 0),
        const Offset(36, 0),
        kind: PointerDeviceKind.mouse,
      );
      await t.sendKeyUpEvent(LogicalKeyboardKey.controlLeft);
      await t.pumpAndSettle();
      expect(find.textContaining('已选 2 项'), findsOneWidget);
    });
  }
  testWidgets('marquee extends past viewport and keeps offscreen entries', (
    t,
  ) async {
    final fake = Fake()..many = 90;
    await t.pumpWidget(MaterialApp(home: Drive(createCore: () => fake)));
    await t.pumpAndSettle();
    final view = find.ancestor(
      of: find.text('file-000'),
      matching: find.byType(ListView),
    );
    final drag = await t.startGesture(
      t.getCenter(find.text('file-000')),
      kind: PointerDeviceKind.mouse,
    );
    await drag.moveTo(t.getBottomLeft(view) + const Offset(150, -3));
    await t.pump(const Duration(milliseconds: 640));
    await drag.up();
    await t.pumpAndSettle();
    expect(find.text('file-000').hitTestable(), findsNothing);
    expect(find.textContaining(RegExp('已选 [1-9][0-9] 项')), findsOneWidget);
  });
  for (final all in [false, true]) {
    testWidgets(
      'search from subfolder scopes roots and resolves identical IDs all=$all',
      (t) async {
        final fake = await boot(t);
        await openFileByName(t, '工作资料');
        fake.listed.clear();
        await t.enterText(find.byType(TextField), 'inside');
        await t.pumpAndSettle();
        await t.tap(find.byTooltip('搜索范围'));
        await t.pumpAndSettle();
        await t.tap(find.text(all ? '所有云盘' : '当前云盘'));
        await t.pump();
        await t.pump(const Duration(milliseconds: 500));
        await t.pump(const Duration(milliseconds: 500));
        expect(fake.listed, contains(('', '.')));
        expect(fake.listed.contains(('12', '家庭相册')), all);
        final location = all ? '我们的家:/家庭相册' : '个人云:/工作资料';
        await t.tap(find.text(location));
        await t.pumpAndSettle();
        expect(fake.listed.last, all ? ('12', '家庭相册') : ('', '工作资料'));
        expect(find.textContaining('已选 1 项'), findsOneWidget);
      },
    );
  }
  testWidgets('recursive result opens its parent and selects only that file', (
    t,
  ) async {
    await boot(t);
    await t.enterText(find.byType(TextField), 'INSIDE');
    await t.pumpAndSettle();
    await t.tap(find.byTooltip('搜索此处及子文件夹'));
    await t.pump();
    await t.pump(const Duration(milliseconds: 400));
    await t.tap(find.text('inside.txt'));
    await t.pumpAndSettle();
    expect(find.textContaining('已选 1 项'), findsOneWidget);
    expect(
      t.widget<TextField>(find.byType(TextField)).controller!.text,
      isEmpty,
    );
  });
  testWidgets(
    'batch delete requires confirmation and filtering clears selection',
    (t) async {
      final fake = Fake();
      await t.pumpWidget(MaterialApp(home: Drive(createCore: () => fake)));
      await t.pumpAndSettle();
      await t.tap(find.byType(Checkbox).first);
      await t.pumpAndSettle();
      await t.tap(find.byTooltip('更多操作'));
      await t.pumpAndSettle();
      await t.tap(find.text('删除'));
      await t.pump();
      await t.pump(const Duration(milliseconds: 400));
      expect(find.text('从云盘删除 2 项？'), findsOneWidget);
      await t.tap(find.text('取消'));
      await t.pumpAndSettle();
      expect(fake.ops, isNot(contains('delete')));
      await t.enterText(find.byType(TextField), 'notes');
      await t.pumpAndSettle();
      expect(find.textContaining('已选 0 项'), findsOneWidget);
      await t.tap(find.byTooltip('网格视图'));
      await t.pumpAndSettle();
      expect(find.text('notes.txt'), findsOneWidget);
    },
  );
  testWidgets('private link requires confirmation and selected duration', (
    t,
  ) async {
    final fake = await boot(t);
    Future<void> tap(Finder f) async {
      await t.tap(f);
      await t.pump();
      await t.pump(const Duration(milliseconds: 500));
    }

    await tap(find.text('notes.txt'));
    await tap(find.byTooltip('更多操作'));
    await tap(find.text('创建私密分享'));
    expect(fake.ops, isNot(contains('share')));
    await tap(find.text('1 天').first);
    await tap(find.text('7 天').last);
    await tap(find.text('创建链接'));
    expect(fake.mutation, {'ID': '2', 'days': 7});
    expect(find.textContaining('访问码：1234'), findsOneWidget);
    await tap(find.text('关闭'));
  });
  testWidgets('share preview can be cancelled before saving', (t) async {
    final fake = await boot(t);
    Future<void> tap(Finder f) async {
      await t.tap(f);
      await t.pump();
      await t.pump(const Duration(milliseconds: 500));
    }

    for (final action in ['取消', '确认转存']) {
      await tap(find.byTooltip('更多操作'));
      await tap(find.text('转存分享'));
      await t.enterText(
        find
            .descendant(
              of: find.byType(AlertDialog),
              matching: find.byType(TextField),
            )
            .first,
        'https://cloud.189.cn/t/abcd1234',
      );
      await t.pump();
      await tap(find.text('查看内容'));
      expect(find.text('转存 2 项？'), findsOneWidget);
      expect(fake.ops, isNot(contains('saveShare')));
      await tap(find.text(action));
    }
    expect(fake.ops.where((op) => op == 'saveShare'), hasLength(1));
  });
  for (final purge in [false, true]) {
    testWidgets('recycle requires explicit confirmation purge=$purge', (
      t,
    ) async {
      final fake = await boot(t);
      Future<void> tap(Finder f) async {
        await t.tap(f);
        await t.pump();
        await t.pump(const Duration(milliseconds: 500));
      }

      await tap(find.text('个人云回收站'));
      expect(find.text('old.md'), findsOneWidget);
      final label = purge ? '彻底删除' : '还原';
      final op = purge ? 'purgeItem' : 'restoreItem';
      await tap(find.byTooltip(label));
      await tap(find.text('取消'));
      expect(fake.ops, isNot(contains(op)));
      await tap(find.byTooltip(label));
      await tap(find.text('确认$label'));
      expect(fake.ops.where((s) => s == op), hasLength(1));
      expect(fake.mutation, {'ID': '91', if (purge) 'confirmPurge': true});
      await tap(find.byTooltip('关闭回收站'));
    });
  }
  testWidgets('copy sends selected ID and explicit family destination', (
    t,
  ) async {
    final fake = await boot(t);
    await t.tap(find.byType(Checkbox).last);
    await t.pump(const Duration(milliseconds: 400));
    await t.pumpAndSettle();
    expect(find.textContaining('已选 1 项'), findsOneWidget);
    await t.tap(find.byTooltip('复制到'));
    await t.pump();
    await t.pump(const Duration(milliseconds: 400));
    await t.tap(find.byType(DropdownButton<String>));
    await t.pump();
    await t.pump(const Duration(milliseconds: 400));
    await t.tap(find.text('我们的家').last);
    await t.pump();
    await t.pump(const Duration(milliseconds: 400));
    await t.tap(find.text('复制到此处'));
    await t.pumpAndSettle();
    expect(fake.ops, contains('copy'));
    expect(fake.mutation, {
      'targetFamily': '12',
      'target': '.',
      'selected': [
        {'Name': 'notes.txt', 'ID': '2'},
      ],
    });
  });
  testWidgets(
    'switch reloads root without retaining previous search and folders',
    (t) async {
      final fake = Fake()..multiple = true;
      await t.pumpWidget(MaterialApp(home: Drive(createCore: () => fake)));
      await t.pumpAndSettle();
      await openFileByName(t, '工作资料');
      await t.enterText(find.byType(TextField), 'inside');
      await t.pumpAndSettle();
      await t.tap(find.text('切换账号'));
      await t.pumpAndSettle();
      await t.tap(find.text('130****0002'));
      await t.pumpAndSettle();
      expect(fake.mutation, {'ID': 'b'});
      expect(find.text('new.txt'), findsOneWidget);
      expect(find.text('130****0001'), findsNothing);
      expect(
        t.widget<TextField>(find.byType(TextField)).controller!.text,
        isEmpty,
      );
      expect(fake.ops.where((op) => op == 'restore'), hasLength(1));
      expect(fake.ops, isNot(contains('logout')));
      await t.tap(find.text('退出登录'));
      await t.pump();
      await t.pump(const Duration(milliseconds: 400));
      expect(find.textContaining('退出后切换至 130****0001'), findsOneWidget);
      await t.tap(find.text('取消'));
      await t.pumpAndSettle();
    },
  );
  testWidgets('cancel account scan leaves desktop signed in', (t) async {
    final fake = await boot(t);
    await t.tap(find.text('切换账号'));
    await t.pumpAndSettle();
    await t.tap(find.text('添加账号'));
    await t.pump();
    await t.pump(const Duration(milliseconds: 500));
    expect(fake.ops, contains('addAccount'));
    await t.tap(find.text('取消'));
    await t.pumpAndSettle();
    expect(find.text('notes.txt'), findsOneWidget);
    expect(find.text('130****0001'), findsOneWidget);
    expect(fake.ops, isNot(contains('logout')));
  });
  testWidgets('account alias changes only the selected local profile', (
    t,
  ) async {
    final fake = await boot(t);
    await t.tap(find.text('切换账号'));
    await t.pumpAndSettle();
    await t.tap(find.byTooltip('编辑备注'));
    await t.pumpAndSettle();
    await t.enterText(find.byType(TextFormField), ' 工作盘 ');
    await t.tap(find.text('保存'));
    await t.pumpAndSettle();
    expect(fake.mutation, {'ID': 'a', 'target': '工作盘'});
    expect(find.text('工作盘'), findsOneWidget);
    expect(fake.ops, isNot(contains('switchAccount')));
  });
  testWidgets('restore skips QR and logout clears before next scan', (t) async {
    final fake = Fake();
    await t.pumpWidget(MaterialApp(home: Drive(createCore: () => fake)));
    await t.pumpAndSettle();
    expect(fake.ops, [
      'restore',
      'accounts',
      'jobs',
      'bulkList',
      'pins',
      'list',
      'space',
      'families',
    ]);
    await t.tap(find.text('退出登录'));
    await t.pumpAndSettle();
    expect(fake.ops, [
      'restore',
      'accounts',
      'jobs',
      'bulkList',
      'pins',
      'list',
      'space',
      'families',
      'logout',
      'login',
    ]);
    expect(find.text('工作资料'), findsNothing);
    expect(find.text('刷新二维码'), findsOneWidget);
  });
  for (final width in [420.0, 1100.0]) {
    testWidgets('browse and change space $width', (t) async {
      t.view.devicePixelRatio = 1;
      t.view.physicalSize = Size(width, 600);
      addTearDown(t.view.resetPhysicalSize);
      addTearDown(t.view.resetDevicePixelRatio);
      await t.pumpWidget(MaterialApp(home: Drive(createCore: Fake.new)));
      await t.pumpAndSettle();
      await t.tap(find.text('工作资料'));
      await t.pump(const Duration(milliseconds: 60));
      await t.tap(find.text('工作资料'));
      await t.pumpAndSettle();
      expect(find.text('文件内容'), findsOneWidget);
      await t.tap(find.byTooltip('上一级'));
      await t.pumpAndSettle();
      await t.enterText(find.byType(TextField), 'abc');
      await t.pumpAndSettle();
      expect(find.text('没有匹配的文件'), findsOneWidget);
      if (width < 780) {
        await t.tap(find.byType(DrawerButton));
        await t.pumpAndSettle();
      }
      await t.tap(find.text('我们的家'));
      await t.pumpAndSettle();
      expect(find.text('家庭相册'), findsOneWidget);
    });
  }
}

class BulkFake extends Fake {
  BulkFake({this.capacity = true, this.loseReceipt = false});
  final bool capacity;
  bool loseReceipt;
  final starts = <String>[];
  final modes = <bool>[];
  bool sourceModeConflict = false, sourcePreviewStale = false;
  bool sourceWrongReceipt = false;
  final startOps = <String>[];
  Object? preview = {
    'Included': 7,
    'Excluded': 2,
    'PreviewIdentity': 'test-preview-identity',
    'Examples': ['node_modules', 'nested/build'],
  };
  final offsets = <int>[];
  final filters = <String>[];
  int discards = 0;
  final decisions = <(String, String)>[];
  bool childResolved = false;
  Map<String, dynamic>? group;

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
      case 'enqueue':
        ops.add(op);
        if (!capacity) throw '没有收到响应';
        throw const CoreCommandError('queue_capacity', '队列额度不足');
      case 'bulkSourcePreview':
        ops.add(op);
        expect(local, r'C:\Tree');
        return preview;
      case 'bulkStart':
      case 'bulkSourceStart':
        final source = op == 'bulkSourceStart';
        startOps.add(op);
        modes.add(source);
        expect(options.containsKey('SourceOnly'), isFalse);
        expect(
          options['PreviewIdentity'],
          source ? 'test-preview-identity' : null,
        );
        final id = options['ID'] as String;
        starts.add(id);
        expect(id, matches(RegExp(r'^[a-f0-9]{32}$')));
        expect(local, r'C:\Tree');
        expect(path, '.');
        expect(family, '');
        if (sourceModeConflict) {
          sourceModeConflict = false;
          throw const CoreCommandError(
            'bulk_source_mode_conflict',
            '同一目录已有不同上传方式的任务',
          );
        }
        if (sourcePreviewStale) {
          sourcePreviewStale = false;
          throw const CoreCommandError(
            'bulk_source_preview_stale',
            '文件夹已变化，请重新预览',
          );
        }
        if (loseReceipt) {
          loseReceipt = false;
          throw '没有收到批量创建回执';
        }
        return group = {
          'ID': id,
          'Name': '大目录',
          if (source && !sourceWrongReceipt) 'SourceOnly': true,
          'Local': local,
          'Path': path,
          'Family': family,
          'State': 'running',
          'Scanned': 10000,
          'Total': 10000,
          'Done': 300,
          'Failed': 2,
          'Conflict': 1,
          'Skipped': 0,
        };
      case 'bulkList':
        return [if (group != null) group];
      case 'bulkDetail':
        expect(options['ID'], group!['ID']);
        expect(options['Count'], 50);
        final offset = options['Offset'] as int;
        offsets.add(offset);
        final filter = options['StateFilter'] as String? ?? '';
        filters.add(filter);
        if (filter == 'conflict' && childResolved) {
          return {'Items': [], 'Total': 0, 'NextOffset': -1};
        }
        return {
          'Items': [
            {
              'Key': offset == 0 ? 'a' : 'b',
              'State': offset == 0
                  ? (childResolved ? 'done' : 'conflict')
                  : 'failed',
              'ReceiptPending': offset != 0,
              'Actions': offset != 0
                  ? ['retry', 'skip']
                  : !childResolved
                  ? ['retry', 'skip', 'keepBoth', 'replace']
                  : <String>[],
              'Local': offset == 0 ? r'C:\Tree\a.txt' : r'C:\Tree\b.txt',
              'Path': 'Tree',
              'Size': 4,
              'Done': 0,
              'Dir': false,
            },
          ],
          'Total': 10000,
          'NextOffset': offset == 0 ? 50 : -1,
        };
      case 'bulkItem':
        expect(options['ID'], group!['ID']);
        decisions.add((
          options['ItemID'] as String,
          options['Action'] as String,
        ));
        childResolved = true;
        return group;
      case 'bulkDiscard':
        expect(options['ID'], group!['ID']);
        expect(group!['State'], 'paused');
        discards++;
        group = null;
        return true;
      case 'bulkPause':
      case 'bulkResume':
        expect(options['ID'], group!['ID']);
        group = {...group!, 'State': op == 'bulkPause' ? 'paused' : 'running'};
        return group;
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

Future<void> openManualFolder(WidgetTester t) async {
  await t.tap(find.text('上传'));
  await t.pumpAndSettle();
  await t.tap(find.text('上传文件夹'));
  await t.pumpAndSettle();
}

Widget bulkTestHome(BulkFake fake) => MaterialApp(
  home: Drive(
    createCore: () => fake,
    pickDirectory: ({String? confirmButtonText}) async => r'C:\Tree',
  ),
);

void bulkUploadTests() {
  Future<void> openSourcePreview(WidgetTester t) async {
    await t.tap(find.text('上传'));
    await t.pumpAndSettle();
    await t.tap(find.text('上传文件夹（只传源码）'));
    await t.pump();
    await t.pump(const Duration(milliseconds: 300));
  }

  testWidgets('source-only preview is opt-in and can cancel on narrow screen', (
    t,
  ) async {
    t.view.devicePixelRatio = 1;
    t.view.physicalSize = const Size(420, 600);
    addTearDown(t.view.resetPhysicalSize);
    addTearDown(t.view.resetDevicePixelRatio);
    final fake = BulkFake();
    await t.pumpWidget(bulkTestHome(fake));
    await t.pumpAndSettle();
    await openSourcePreview(t);
    expect(find.text('预览：只传源码'), findsOneWidget);
    expect(find.text('拟上传 7 项 · 排除 2 项'), findsOneWidget);
    expect(find.text('node_modules'), findsOneWidget);
    expect(find.textContaining('含隐藏配置'), findsOneWidget);
    expect(fake.starts, isEmpty);
    expect(fake.ops.where((op) => op == 'enqueue'), isEmpty);
    await t.tap(find.text('取消'));
    await t.pumpAndSettle();
    expect(fake.starts, isEmpty);
    expect(t.takeException(), isNull);

    await openManualFolder(t);
    expect(fake.ops.where((op) => op == 'bulkSourcePreview'), hasLength(1));
    expect(fake.ops.where((op) => op == 'enqueue'), hasLength(1));
    expect(fake.modes, [false]);
  });

  testWidgets('source-only retries use the same id without downgrading', (
    t,
  ) async {
    final fake = BulkFake(loseReceipt: true);
    await t.pumpWidget(bulkTestHome(fake));
    await t.pumpAndSettle();
    await openSourcePreview(t);
    expect(fake.starts, isEmpty);
    await t.tap(find.text('确认只传源码'));
    await t.pumpAndSettle();
    expect(fake.modes, [true]);
    expect(find.textContaining('暂未确认批量任务'), findsOneWidget);

    await openManualFolder(t);
    expect(fake.starts, hasLength(1));
    expect(fake.ops.where((op) => op == 'enqueue'), isEmpty);
    expect(find.textContaining('有未确认的批量请求'), findsOneWidget);

    await openSourcePreview(t);
    await t.tap(find.text('确认只传源码'));
    await t.pumpAndSettle();
    expect(fake.modes, [true, true]);
    expect(fake.starts, [fake.starts.first, fake.starts.first]);
    expect(fake.ops.where((op) => op == 'enqueue'), isEmpty);
  });

  testWidgets('source-only mode conflict is definite and does not reuse id', (
    t,
  ) async {
    final fake = BulkFake()..sourceModeConflict = true;
    await t.pumpWidget(bulkTestHome(fake));
    await t.pumpAndSettle();
    await openSourcePreview(t);
    await t.tap(find.text('确认只传源码'));
    await t.pumpAndSettle();
    expect(find.text('同一目录已有不同上传方式的任务'), findsOneWidget);
    await openSourcePreview(t);
    await t.tap(find.text('确认只传源码'));
    await t.pumpAndSettle();
    expect(fake.starts, hasLength(2));
    expect(fake.starts.first, isNot(fake.starts.last));
    expect(fake.modes, [true, true]);
    expect(fake.ops.where((op) => op == 'enqueue'), isEmpty);
  });

  testWidgets('source-only stale preview requires a new preview', (t) async {
    final fake = BulkFake()..sourcePreviewStale = true;
    await t.pumpWidget(bulkTestHome(fake));
    await t.pumpAndSettle();
    await openSourcePreview(t);
    await t.tap(find.text('确认只传源码'));
    await t.pumpAndSettle();
    expect(find.text('文件夹已变化，请重新预览'), findsOneWidget);
    expect(fake.startOps, ['bulkSourceStart']);
    expect(fake.ops.where((op) => op == 'enqueue'), isEmpty);
    await openSourcePreview(t);
    await t.tap(find.text('确认只传源码'));
    await t.pumpAndSettle();
    expect(fake.starts, hasLength(2));
    expect(fake.starts.first, isNot(fake.starts.last));
    expect(fake.startOps, ['bulkSourceStart', 'bulkSourceStart']);
  });

  testWidgets('source-only rejects a summary without a confirmed mode', (
    t,
  ) async {
    final fake = BulkFake()..sourceWrongReceipt = true;
    await t.pumpWidget(bulkTestHome(fake));
    await t.pumpAndSettle();
    await openSourcePreview(t);
    await t.tap(find.text('确认只传源码'));
    await t.pumpAndSettle();
    expect(find.textContaining('暂未确认批量任务'), findsOneWidget);
    expect(fake.startOps, ['bulkSourceStart']);
    expect(fake.ops.where((op) => op == 'enqueue'), isEmpty);
  });

  testWidgets('source-only preview with no eligible entries cannot submit', (
    t,
  ) async {
    final fake = BulkFake()
      ..preview = {
        'Included': 0,
        'Excluded': 1,
        'PreviewIdentity': 'test-preview-identity',
        'Unsupported': 1,
        'Examples': ['build'],
      };
    await t.pumpWidget(bulkTestHome(fake));
    await t.pumpAndSettle();
    await openSourcePreview(t);
    expect(find.text('没有可上传的内容。'), findsOneWidget);
    final confirm = t.widget<FilledButton>(
      find.ancestor(
        of: find.text('确认只传源码'),
        matching: find.byType(FilledButton),
      ),
    );
    expect(confirm.onPressed, isNull);
    expect(fake.starts, isEmpty);
    await t.tap(find.text('取消'));
    await t.pumpAndSettle();
  });

  testWidgets(
    'bulk group opens from pre-admission capacity failure and pages details',
    (t) async {
      final fake = BulkFake();
      await t.pumpWidget(bulkTestHome(fake));
      await t.pumpAndSettle();
      await openManualFolder(t);
      expect(fake.starts, hasLength(1));
      expect(find.text('大目录'), findsOneWidget);
      expect(find.text('已上传 300 / 10000 项'), findsOneWidget);
      expect(find.text('失败 2'), findsOneWidget);

      await t.tap(find.byTooltip('暂停批量上传'));
      await t.pumpAndSettle();
      expect(fake.group!['State'], 'paused');
      await t.tap(find.byTooltip('继续批量上传'));
      await t.pumpAndSettle();
      expect(fake.group!['State'], 'running');

      await t.tap(find.text('查看批量明细'));
      await t.pumpAndSettle();
      expect(find.text('a.txt'), findsOneWidget);
      await t.tap(find.byTooltip('处理这一项'));
      await t.pumpAndSettle();
      await t.tap(find.text('覆盖'));
      await t.pumpAndSettle();
      await t.tap(find.text('取消'));
      await t.pumpAndSettle();
      expect(fake.decisions, isEmpty);
      await t.tap(find.byTooltip('处理这一项'));
      await t.pumpAndSettle();
      await t.tap(find.text('保留两份'));
      await t.pumpAndSettle();
      expect(fake.decisions, [('a', 'keepBoth')]);
      await t.tap(find.text('下一页'));
      await t.pumpAndSettle();
      expect(fake.offsets, [0, 0, 50]);
      expect(find.text('a.txt'), findsNothing);
      expect(find.text('b.txt'), findsOneWidget);
      expect(find.textContaining('上传回执待核对'), findsOneWidget);
      await t.tap(find.byTooltip('处理这一项'));
      await t.pumpAndSettle();
      expect(find.text('核对云端'), findsOneWidget);
      expect(find.text('覆盖'), findsNothing);
      await t.tapAt(const Offset(1, 1));
      await t.pumpAndSettle();
      await t.tap(find.text('上一页'));
      await t.pumpAndSettle();
      expect(fake.offsets.last, 0);

      await t.tap(find.text('全部文件'));
      await t.pumpAndSettle();
      await t.tap(find.text('只看冲突').last);
      await t.pumpAndSettle();
      expect(fake.filters.last, 'conflict');
      expect(find.text('共 0 项'), findsOneWidget);
      await t.tap(find.text('关闭'));
      await t.pumpAndSettle();

      await t.tap(find.byTooltip('暂停批量上传'));
      await t.pumpAndSettle();
      await t.tap(find.byTooltip('移除批量任务'));
      await t.pumpAndSettle();
      await t.tap(find.text('取消'));
      await t.pumpAndSettle();
      expect(fake.discards, 0);
      await t.tap(find.byTooltip('移除批量任务'));
      await t.pumpAndSettle();
      await t.tap(find.text('确认移除'));
      await t.pumpAndSettle();
      expect(fake.discards, 1);
      expect(find.text('暂无传输任务'), findsOneWidget);
    },
  );

  testWidgets('ambiguous regular enqueue never starts a bulk upload', (
    t,
  ) async {
    final fake = BulkFake(capacity: false);
    await t.pumpWidget(bulkTestHome(fake));
    await t.pumpAndSettle();
    await openManualFolder(t);
    expect(find.text('没有收到响应'), findsOneWidget);
    expect(fake.starts, isEmpty);
  });

  testWidgets('bulk retry for the same source keeps the original id', (
    t,
  ) async {
    final fake = BulkFake(loseReceipt: true);
    await t.pumpWidget(bulkTestHome(fake));
    await t.pumpAndSettle();
    await openManualFolder(t);
    expect(fake.starts, hasLength(1));
    expect(find.textContaining('暂未确认批量任务'), findsOneWidget);
    await openManualFolder(t);
    expect(fake.starts, hasLength(2));
    expect(fake.starts.first, fake.starts.last);
    expect(fake.ops.where((op) => op == 'enqueue'), hasLength(1));
  });
}
