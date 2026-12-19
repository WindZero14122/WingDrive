import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:wingdrive/mobile.dart';
import 'mobile_test.dart' show FakeMobile;

class QuotaCore extends FakeMobile {
  String owner = 'original';
  bool ownerChanges = false;
  final scope = <String>[];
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
}
