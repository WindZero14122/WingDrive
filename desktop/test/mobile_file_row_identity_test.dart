import 'dart:ui' show SemanticsAction;

import 'package:flutter/material.dart';
import 'package:flutter/rendering.dart' show MatrixUtils;
import 'package:flutter_test/flutter_test.dart';
import 'package:wingdrive/mobile.dart';
import 'package:wingdrive/wingdrive_ui.dart';

import 'mobile_test.dart' show FakeMobile;

const target = 'wdcm-synthetic-probe.txt';
const original = 'alpha-03.txt';

Map<String, Object> file(String name, String id) => {
  'Dir': false,
  'Name': name,
  'ID': id,
  'Size': 46,
  'Modified': '2026-12-20',
};

class MultiRowCore extends FakeMobile {
  List<Map<String, Object>> personal = [
    for (var i = 0; i < 42; i++)
      file('alpha-' + i.toString().padLeft(2, '0') + '.txt', 'a-$i'),
    file(target, 'exact-target-id'),
    file('zz-neighbor.txt', 'neighbor-id'),
  ];
  String owner = 'synthetic-account';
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
    switch (op) {
      case 'accounts':
        return [
          {'Current': true, 'ID': owner},
        ];
      case 'list':
        return [
          if (family.isEmpty)
            for (final row in personal) Map<String, Object>.of(row)
          else
            file('family-neighbor.txt', 'family-id'),
        ];
      case 'directoryIdentity':
        return {
          'Family': family,
          'Path': path,
          'ID': 'synthetic-directory-$family-$path',
          'Items': [],
        };
      case 'copyChecked':
      case 'moveChecked':
      case 'mkdir':
        writes.add((op, family, path, options));
        return null;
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

void tabletViewport(WidgetTester t) {
  t.view.devicePixelRatio = 2.125;
  t.view.physicalSize = const Size(2560, 1600);
  addTearDown(t.view.resetPhysicalSize);
  addTearDown(t.view.resetDevicePixelRatio);
}

Finder rowNamed(String name) => find.byWidgetPredicate(
  (widget) => widget is WingDriveFileRow && widget.title == name,
);

Future<void> tapAndSettle(WidgetTester t, Finder f) async {
  await t.tap(f);
  await t.pumpAndSettle();
}

Future<void> verifyCopyPreview(
  WidgetTester t,
  String name,
  MultiRowCore fake, {
  bool dispatchMock = false,
}) async {
  await tapAndSettle(t, find.text('复制到…'));
  await tapAndSettle(t, find.widgetWithText(ListTile, '家庭云').last);
  await tapAndSettle(t, find.text('复制到此处'));
  expect(find.text('项目：$name\n来源：个人云 · /\n目标：家庭云 · /'), findsOneWidget);
  expect(fake.writes, isEmpty);
  if (!dispatchMock) {
    await tapAndSettle(t, find.text('取消'));
    return;
  }
  await tapAndSettle(t, find.widgetWithText(FilledButton, '确认复制'));
  final call = fake.writes.single;
  expect((call.$1, call.$2, call.$3), ('copyChecked', '', '.'));
  expect(call.$4, {
    'ExpectedAccount': 'synthetic-account',
    'ExpectedTargetID': 'synthetic-directory-7-.',
    'TargetFamily': '7',
    'Target': '.',
    'Selected': [
      {'Name': name, 'ID': 'exact-target-id'},
    ],
  });
}

void main() {
  testWidgets('exact row after scroll keeps its subject through copy preview', (
    t,
  ) async {
    tabletViewport(t);
    final fake = MultiRowCore();
    await t.pumpWidget(MobileDrive(create: () => fake));
    await t.pumpAndSettle();
    final scrollable = find.descendant(
      of: find.byType(RefreshIndicator),
      matching: find.byType(Scrollable),
    );
    await t.scrollUntilVisible(rowNamed(target), 320, scrollable: scrollable);
    await t.pumpAndSettle();
    final row = rowNamed(target);
    expect(row, findsOneWidget);
    final semantics = t.getSemantics(row);
    expect(
      semantics.getSemanticsData().hasAction(SemanticsAction.longPress),
      isTrue,
    );
    var bounds = semantics.rect;
    for (var node = semantics; ;) {
      if (node.transform case final transform?) {
        bounds = MatrixUtils.transformRect(transform, bounds);
      }
      final parent = node.parent;
      if (parent == null) break;
      node = parent;
    }
    expect(semantics.getSemanticsData().label, contains(target));
    final painted = t.getRect(row);
    final density = t.view.devicePixelRatio;
    // Semantics ancestry includes the view's pixel ratio. Android consumes
    // those physical bounds; WidgetTester gestures take logical coordinates.
    expect(bounds.left / density, closeTo(painted.left, 1));
    expect(bounds.top / density, closeTo(painted.top, 1));
    final logical = bounds.center / density;
    expect(painted.contains(logical), isTrue);
    final gesture = await t.startGesture(logical);
    await t.pump(const Duration(milliseconds: 750));
    await gesture.up();
    await t.pumpAndSettle();
    expect(find.text('复制到…'), findsOneWidget);
    expect(find.text('所选项目：$target'), findsOneWidget);
    await verifyCopyPreview(t, target, fake, dispatchMock: true);
    expect(t.takeException(), isNull);
  });

  testWidgets('a refresh during a long-press must not select a replacement', (
    t,
  ) async {
    tabletViewport(t);
    final fake = MultiRowCore();
    await t.pumpWidget(MobileDrive(create: () => fake));
    await t.pumpAndSettle();
    final prior = rowNamed(original);
    expect(prior, findsOneWidget);
    final point = t.getCenter(prior);
    final first = await t.startGesture(point, pointer: 12);
    await t.pump(const Duration(milliseconds: 50));
    fake.personal = [
      for (var i = 0; i < 42; i++)
        file('beta-' + i.toString().padLeft(2, '0') + '.txt', 'b-$i'),
    ];
    await t.tap(find.byTooltip('刷新'), pointer: 13);
    await t.pump();
    expect(prior, findsNothing);
    expect(rowNamed('beta-03.txt'), findsOneWidget);
    expect(t.getCenter(rowNamed('beta-03.txt')), point);
    await t.pump(const Duration(milliseconds: 550));
    await first.up();
    await t.pumpAndSettle();
    if (find.text('复制到…').evaluate().isNotEmpty) {
      await verifyCopyPreview(t, 'beta-03.txt', fake);
      fail(
        'Pointer started on alpha-03, but the exact confirmation subject became beta-03.',
      );
    }
    expect(fake.writes, isEmpty);
  });

  testWidgets('a same-name new ID cannot inherit the previous file gesture', (
    t,
  ) async {
    tabletViewport(t);
    final fake = MultiRowCore();
    await t.pumpWidget(MobileDrive(create: () => fake));
    await t.pumpAndSettle();
    final point = t.getCenter(rowNamed(original));
    final first = await t.startGesture(point, pointer: 14);
    await t.pump(const Duration(milliseconds: 50));
    fake.personal = [
      for (final item in fake.personal)
        {...item, 'ID': 'replacement-' + (item['ID'] as String)},
    ];
    await t.tap(find.byTooltip('刷新'), pointer: 15);
    await t.pump();
    expect(t.getCenter(rowNamed(original)), point);
    await t.pump(const Duration(milliseconds: 550));
    await first.up();
    await t.pumpAndSettle();
    expect(find.text('复制到…'), findsNothing);
    expect(fake.writes, isEmpty);
  });

  testWidgets(
    'account switch after named entry menu cannot open a copy picker',
    (t) async {
      tabletViewport(t);
      final fake = MultiRowCore();
      await t.pumpWidget(MobileDrive(create: () => fake));
      await t.pumpAndSettle();
      await t.longPress(rowNamed(original));
      await t.pumpAndSettle();
      expect(find.text('所选项目：$original'), findsOneWidget);
      fake.owner = 'different-synthetic-account';
      await tapAndSettle(t, find.text('复制到…'));
      expect(find.text('选择复制目标'), findsNothing);
      expect(find.text('账号或位置已变化，请重试。'), findsOneWidget);
      expect(fake.writes, isEmpty);
    },
  );

  testWidgets(
    'a list revision after preview cannot submit the stale selection',
    (t) async {
      tabletViewport(t);
      final fake = MultiRowCore();
      await t.pumpWidget(MobileDrive(create: () => fake));
      await t.pumpAndSettle();
      final dynamic browser = t.state(
        find.byWidgetPredicate(
          (widget) => widget.runtimeType.toString() == '_Browser',
        ),
      );
      await t.longPress(rowNamed(original));
      await t.pumpAndSettle();
      expect(find.text('所选项目：$original'), findsOneWidget);
      await tapAndSettle(t, find.text('复制到…'));
      await tapAndSettle(t, find.widgetWithText(ListTile, '家庭云').last);
      await tapAndSettle(t, find.text('复制到此处'));
      expect(find.textContaining('项目：$original'), findsOneWidget);

      fake.personal = [
        for (final entry in fake.personal)
          {...entry, if (entry['Name'] == original) 'ID': 'different-row-id'},
      ];
      // This models a list reload completed behind the picker, not a second
      // user tap or provider mutation.
      await browser.load('', '.');
      await t.pumpAndSettle();
      await tapAndSettle(t, find.widgetWithText(FilledButton, '确认复制'));
      expect(fake.writes, isEmpty);
    },
  );
}
