import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:wingdrive/core.dart';
import 'package:wingdrive/main.dart';

class Fake extends Core {
  final ops = <String>[];
  Map<String, dynamic>? mutation;
  bool saved = true;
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
    if (options.isNotEmpty) mutation = options;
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
          'Name': 'notes.txt',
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

void main() {
  testWidgets(
    'batch delete requires confirmation and filtering clears selection',
    (t) async {
      final fake = Fake();
      await t.pumpWidget(MaterialApp(home: Drive(createCore: () => fake)));
      await t.pumpAndSettle();
      await t.tap(find.byType(Checkbox).first);
      await t.pumpAndSettle();
      await t.tap(find.byTooltip('删除'));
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
  testWidgets('copy sends selected ID and explicit family destination', (
    t,
  ) async {
    final fake = Fake();
    await t.pumpWidget(MaterialApp(home: Drive(createCore: () => fake)));
    await t.pumpAndSettle();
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
  testWidgets('restore skips QR and logout clears before next scan', (t) async {
    final fake = Fake();
    await t.pumpWidget(MaterialApp(home: Drive(createCore: () => fake)));
    await t.pumpAndSettle();
    expect(fake.ops, ['restore', 'list', 'space', 'families']);
    await t.tap(find.text('退出登录'));
    await t.pumpAndSettle();
    expect(fake.ops, [
      'restore',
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
