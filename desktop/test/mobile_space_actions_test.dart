import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:wingdrive/mobile.dart';

import 'mobile_test.dart' show FakeMobile;

class QuotaCore extends FakeMobile {
  String owner = 'original';
  bool ownerChanges = false;
  final scope = <String>[];
  bool familyRemoved = false;
  final mutations = <(String, String, String, Map<String, dynamic>)>[];
  @override
  Future<dynamic> call(
    String op, {
    String family = '',
    String path = '.',
    String? local,
    Map<String, dynamic> options = const {},
    void Function(String)? onCode,
  }) async {
    if (op == 'accounts')
      return [
        {'Current': true, 'ID': owner},
      ];
    if (op == 'families' && familyRemoved) return [];
    if (op == 'mkdir' || op == 'rename') {
      mutations.add((op, family, path, options));
      return null;
    }
    if (op == 'space') {
      scope.add(family);
      if (ownerChanges) owner = 'replacement';
      return family.isEmpty
          ? {'availableKnown': true, 'capacity': 1024}
          : {'capacityKnown': true};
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

Future<void> tap(WidgetTester t, Finder f) async {
  await t.tap(f);
  for (var i = 0; i < 6; i++) {
    await t.pump(const Duration(milliseconds: 75));
  }
}

Future<void> details(WidgetTester t) async {
  await tap(t, find.byType(PopupMenuButton<String>));
  await tap(t, find.text('空间详情'));
}

void main() {
  testWidgets(
    'reports known zero separately from missing, with exact personal and family scope',
    (t) async {
      final c = QuotaCore();
      await t.pumpWidget(MobileDrive(create: () => c));
      await t.pumpAndSettle();
      await details(t);
      expect(find.text('剩余：0 B'), findsOneWidget);
      expect(find.text('总量：1.0 KB'), findsOneWidget);
      await tap(t, find.text('关闭'));
      await tap(t, find.text('个人云').first);
      await tap(t, find.text('家庭云'));
      await details(t);
      expect(find.text('剩余：未知'), findsOneWidget);
      expect(find.text('总量：0 B'), findsOneWidget);
      expect(c.scope, ['', '7']);
    },
  );

  testWidgets('account replacement cannot display old quota', (t) async {
    final c = QuotaCore()..ownerChanges = true;
    await t.pumpWidget(MobileDrive(create: () => c));
    await t.pumpAndSettle();
    await details(t);
    expect(find.textContaining('账号或位置已变化'), findsOneWidget);
    expect(find.text('剩余：0 B'), findsNothing);
    expect(c.scope, ['']);
  });

  testWidgets('personal mkdir is explicit, safe and one scoped mutation', (
    t,
  ) async {
    final c = QuotaCore();
    await t.pumpWidget(MobileDrive(create: () => c));
    await t.pumpAndSettle();
    await tap(t, find.byType(PopupMenuButton<String>));
    await tap(t, find.text('新建文件夹'));
    await t.enterText(find.byType(TextFormField), '../escape');
    await t.pump();
    expect(
      t.widget<FilledButton>(find.widgetWithText(FilledButton, '创建')).onPressed,
      isNull,
    );
    await t.enterText(find.byType(TextFormField), 'new-folder');
    await t.pump();
    expect(c.mutations, isEmpty);
    await tap(t, find.text('创建'));
    expect(c.mutations.length, 1);
    final call = c.mutations.single;
    expect((call.$1, call.$2, call.$3), ('mkdir', '', 'new-folder'));
  });

  for (final removed in [false, true]) {
    testWidgets('family rename uses exact identity (removed=$removed)', (
      t,
    ) async {
      final c = QuotaCore();
      await t.pumpWidget(MobileDrive(create: () => c));
      await t.pumpAndSettle();
      await tap(t, find.text('个人云').first);
      await tap(t, find.text('家庭云'));
      await tap(t, find.text('Agent Space'));
      await t.longPress(find.text('sample.txt'));
      for (var i = 0; i < 6; i++) {
        await t.pump(const Duration(milliseconds: 75));
      }
      await tap(t, find.text('重命名'));
      expect(find.text('重命名'), findsOneWidget);
      await t.enterText(find.byType(TextFormField), 'updated.txt');
      await t.pump();
      expect(c.mutations, isEmpty);
      c.familyRemoved = removed;
      await tap(t, find.text('确认重命名'));
      if (removed) {
        expect(c.mutations, isEmpty);
        expect(find.textContaining('无法确认所选家庭云'), findsOneWidget);
      } else {
        expect(c.mutations.length, 1);
        final call = c.mutations.single;
        expect((call.$1, call.$2, call.$3), ('rename', '7', 'Agent Space'));
        expect(call.$4, {
          'target': 'updated.txt',
          'selected': [
            {'Name': 'sample.txt', 'ID': 'f1'},
          ],
        });
      }
    });
  }
}
