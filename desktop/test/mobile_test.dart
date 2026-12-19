import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:wingdrive/core.dart';
import 'package:wingdrive/mobile.dart';
import 'package:wingdrive/wingdrive_ui.dart';

class FakeMobile extends Core {
  final calls = <String>[];
  bool restored = true, fail = false;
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
    calls.add('$op:$family:$path');
    switch (op) {
      case 'jobs':
        return const [];
      case 'restore':
        return restored;
      case 'login':
        if (fail) throw '二维码已失效';
        return true;
      case 'families':
        return [
          {'familyId': 7, 'remarkName': '家庭云'},
        ];
      case 'list':
        if (fail) throw '读取失败';
        return [
          if (path == '.')
            {'Dir': true, 'Name': 'Agent Space', 'Modified': '2026-12-16'}
          else
            {
              'Dir': false,
              'Name': 'sample.txt',
              'ID': 'f1',
              'Size': 3,
              'Modified': '2026-12-16',
            },
        ];
      case 'text':
        expect(options['ID'], 'f1');
        return {'text': 'abc', 'truncated': false};
      default:
        throw StateError(op);
    }
  }
}

void main() {
  testWidgets('small screen: switch space, browse, preview and go back', (
    t,
  ) async {
    t.view.physicalSize = const Size(320, 568);
    t.view.devicePixelRatio = 1;
    addTearDown(t.view.resetPhysicalSize);
    addTearDown(t.view.resetDevicePixelRatio);
    final c = FakeMobile();
    await t.pumpWidget(MobileDrive(create: () => c));
    await t.pumpAndSettle();
    expect(c.calls, ['restore::.', 'list::.']);
    for (final label in ['个人云', '家庭云', 'Agent Space', 'sample.txt']) {
      await t.tap(find.text(label));
      await t.pumpAndSettle();
    }
    expect(find.text('abc'), findsOneWidget);
    expect(c.calls.last, 'text:7:Agent Space/sample.txt');
    await t.pageBack();
    await t.pumpAndSettle();
    await t.binding.handlePopRoute();
    await t.pumpAndSettle();
    expect(c.calls.last, 'list:7:.');
    expect(find.text('全部文件'), findsOneWidget);
  });
  testWidgets('failed directory navigation keeps current list and location', (
    t,
  ) async {
    final c = FakeMobile();
    await t.pumpWidget(MobileDrive(create: () => c));
    await t.pumpAndSettle();
    c.fail = true;
    await t.tap(find.text('Agent Space'));
    await t.pumpAndSettle();
    expect(find.text('读取失败'), findsOneWidget);
    expect(find.text('全部文件'), findsOneWidget);
    c.fail = false;
    await t.tap(find.byTooltip('刷新'));
    await t.pumpAndSettle();
    expect(c.calls.last, 'list::.');
    expect(find.text('读取失败'), findsNothing);
  });
  testWidgets('expired QR can retry without listing before login', (t) async {
    final c = FakeMobile()
      ..restored = false
      ..fail = true;
    await t.pumpWidget(MobileDrive(create: () => c));
    await t.pumpAndSettle();
    expect(c.calls, ['restore::.', 'login::.']);
    expect(find.text('二维码已失效'), findsOneWidget);
    c.fail = false;
    await t.tap(find.text('重试'));
    await t.pumpAndSettle();
    expect(find.text('Agent Space'), findsOneWidget);
  });
  testWidgets('phone drawer and wide tablet sidebar share themed file rows', (
    t,
  ) async {
    t.view.devicePixelRatio = 1;
    t.view.physicalSize = const Size(360, 740);
    addTearDown(t.view.resetPhysicalSize);
    addTearDown(t.view.resetDevicePixelRatio);
    final fake = FakeMobile();
    await t.pumpWidget(MobileDrive(create: () => fake));
    await t.pumpAndSettle();
    expect(find.byType(WingDriveBreadcrumb), findsOneWidget);
    expect(find.byType(WingDriveFileRow), findsOneWidget);
    expect(find.byType(DrawerButton), findsOneWidget);
    await t.tap(find.byType(DrawerButton));
    await t.pumpAndSettle();
    expect(find.text('WingDrive'), findsOneWidget);
    await t.tap(find.widgetWithText(ListTile, '文件'));
    await t.pumpAndSettle();
    expect(find.text('WingDrive'), findsNothing);
    await t.tap(find.text('Agent Space'));
    await t.pumpAndSettle();
    expect(find.text('sample.txt'), findsOneWidget);

    t.view.physicalSize = const Size(1024, 780);
    await t.pumpAndSettle();
    expect(find.text('WingDrive'), findsOneWidget);
    expect(find.byType(DrawerButton), findsNothing);
    expect(find.text('sample.txt'), findsOneWidget);
    await t.tap(find.widgetWithText(ListTile, '文件'));
    await t.pumpAndSettle();
    expect(find.text('Agent Space'), findsOneWidget);
    expect(t.takeException(), isNull);
  });

  testWidgets(
    'dark theme uses platform brightness without losing transfer entry',
    (t) async {
      final platform = t.binding.platformDispatcher;
      platform.platformBrightnessTestValue = Brightness.dark;
      addTearDown(platform.clearPlatformBrightnessTestValue);
      final fake = FakeMobile();
      await t.pumpWidget(MobileDrive(create: () => fake));
      await t.pumpAndSettle();
      final breadcrumb = t.element(find.byType(WingDriveBreadcrumb));
      expect(Theme.of(breadcrumb).brightness, Brightness.dark);
      await t.tap(find.byTooltip('传输中心'));
      await t.pumpAndSettle();
      expect(find.text('暂无下载'), findsOneWidget);
      expect(find.byType(WingDriveEmpty), findsOneWidget);
      expect(t.takeException(), isNull);
    },
  );
  testWidgets('compact nested folder keeps both back and drawer access', (
    t,
  ) async {
    t.view.devicePixelRatio = 1;
    t.view.physicalSize = const Size(320, 720);
    final platform = t.binding.platformDispatcher;
    platform.textScaleFactorTestValue = 1.5;
    addTearDown(t.view.resetPhysicalSize);
    addTearDown(t.view.resetDevicePixelRatio);
    addTearDown(platform.clearTextScaleFactorTestValue);
    final fake = FakeMobile();
    await t.pumpWidget(MobileDrive(create: () => fake));
    await t.pumpAndSettle();
    await t.tap(find.text('Agent Space'));
    await t.pumpAndSettle();

    expect(find.byType(BackButton), findsOneWidget);
    expect(find.byType(DrawerButton), findsOneWidget);
    expect(
      t.widget<DrawerButton>(find.byType(DrawerButton)).onPressed,
      isNotNull,
    );
    await t.tap(find.byType(DrawerButton));
    await t.pumpAndSettle();
    expect(find.text('WingDrive'), findsOneWidget);
    await t.binding.handlePopRoute();
    await t.pumpAndSettle();
    expect(find.text('WingDrive'), findsNothing);
    expect(find.text('sample.txt'), findsOneWidget);
    await t.tap(find.byType(BackButton));
    await t.pumpAndSettle();
    expect(find.text('Agent Space'), findsOneWidget);
    expect(t.takeException(), isNull);
  });
  testWidgets(
    'resize while drawer is open does not strand nested phone back navigation',
    (t) async {
      t.view.devicePixelRatio = 1;
      t.view.physicalSize = const Size(320, 720);
      addTearDown(t.view.resetDevicePixelRatio);
      addTearDown(t.view.resetPhysicalSize);
      await t.pumpWidget(MobileDrive(create: FakeMobile.new));
      await t.pumpAndSettle();
      await t.tap(find.text('Agent Space'));
      await t.pumpAndSettle();
      await t.tap(find.byType(DrawerButton));
      await t.pumpAndSettle();
      expect(find.text('WingDrive'), findsOneWidget);
      t.view.physicalSize = const Size(1024, 780);
      await t.pumpAndSettle();
      t.view.physicalSize = const Size(320, 720);
      await t.pumpAndSettle();
      expect(find.text('sample.txt'), findsOneWidget);
      await t.binding.handlePopRoute();
      await t.pumpAndSettle();
      expect(find.text('Agent Space'), findsOneWidget);
      expect(t.takeException(), isNull);
    },
  );
}
