import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:wingdrive/mobile.dart';
import 'mobile_test.dart' show FakeMobile;

class TransferCore extends FakeMobile {
  String owner = 'stable-account';
  bool wrongIdentity = false;
  final writes = <(String, String, String, Map<String, dynamic>)>[];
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
    if (op == 'directoryIdentity') {
      expect(options['ExpectedAccount'], owner);
      return {
        'Family': wrongIdentity ? 'wrong' : family,
        'Path': path,
        'ID': '$family:$path',
      };
    }
    if (op == 'copyChecked' || op == 'moveChecked') {
      writes.add((op, family, path, options));
      return null;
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

Future<void> _tap(WidgetTester t, Finder f) async {
  await t.tap(f);
  for (var i = 0; i < 7; i++) {
    await t.pump(const Duration(milliseconds: 75));
  }
}

Future<void> _start(WidgetTester t, TransferCore c, String verb) async {
  await t.pumpWidget(MobileDrive(create: () => c));
  await t.pumpAndSettle();
  await _tap(t, find.text('Agent Space'));
  await t.longPress(find.text('sample.txt'));
  await t.pump();
  await t.pump(const Duration(milliseconds: 350));
  await _tap(t, find.text('$verb到…'));
}

void main() {
  testWidgets(
    'cross-space copy binds displayed account, target ID and source item',
    (t) async {
      final c = TransferCore();
      await _start(t, c, '复制');
      expect(c.writes, isEmpty);
      await _tap(t, find.text('家庭云').last);
      await _tap(t, find.text('复制到此处'));
      expect(find.textContaining('来源：个人云 · /Agent Space'), findsOneWidget);
      expect(find.textContaining('目标：家庭云 · /'), findsOneWidget);
      expect(c.writes, isEmpty);
      await _tap(t, find.widgetWithText(FilledButton, '确认复制'));
      expect(c.writes.length, 1);
      final call = c.writes.single;
      expect((call.$1, call.$2, call.$3), ('copyChecked', '', 'Agent Space'));
      expect(call.$4, {
        'ExpectedAccount': 'stable-account',
        'ExpectedTargetID': '7:.',
        'TargetFamily': '7',
        'Target': '.',
        'Selected': [
          {'Name': 'sample.txt', 'ID': 'f1'},
        ],
      });
    },
  );

  testWidgets(
    'move cannot choose another space; replaced account cannot dispatch',
    (t) async {
      final c = TransferCore();
      await _start(t, c, '移动');
      expect(find.text('家庭云'), findsNothing);
      await _tap(t, find.text('个人云').last);
      await _tap(t, find.text('移动到此处'));
      c.owner = 'replaced';
      await _tap(t, find.widgetWithText(FilledButton, '确认移动'));
      expect(c.writes, isEmpty);
    },
  );

  testWidgets('wrong target namespace never reaches confirmation', (t) async {
    final c = TransferCore()..wrongIdentity = true;
    await _start(t, c, '复制');
    await _tap(t, find.text('家庭云').last);
    expect(find.textContaining('无法确认此目录'), findsOneWidget);
    expect(find.text('复制到此处'), findsNothing);
    expect(c.writes, isEmpty);
  });
}
