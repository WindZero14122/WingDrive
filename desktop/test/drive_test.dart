import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:wingdrive/core.dart';
import 'package:wingdrive/main.dart';

class Fake extends Core {
  final ops = <String>[];
  bool saved = true;
  @override
  Future<void> start() async {}
  @override
  Future<dynamic> call(
    String op, {
    String family = '',
    String path = '.',
    String? local,
    void Function(String)? onCode,
  }) async {
    ops.add(op);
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
  testWidgets('restore skips QR and logout clears before next scan', (t) async {
    final fake = Fake();
    await t.pumpWidget(MaterialApp(home: Drive(createCore: () => fake)));
    await t.pumpAndSettle();
    expect(fake.ops, ['restore', 'list', 'families']);
    await t.tap(find.text('退出登录'));
    await t.pumpAndSettle();
    expect(fake.ops, ['restore', 'list', 'families', 'logout', 'login']);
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
