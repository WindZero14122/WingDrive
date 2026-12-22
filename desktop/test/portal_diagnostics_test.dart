import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:wingdrive/core.dart';
import 'package:wingdrive/main.dart';

import 'drive_test.dart' as fixtures;

class PortalFixture extends fixtures.Fake {
  PortalFixture(this.authorized, this.failure);
  final bool authorized;
  final Object failure;
  @override
  Future<dynamic> call(
    String op, {
    String family = '',
    String path = '.',
    String? local,
    Map<String, dynamic> options = const {},
    void Function(String)? onCode,
  }) async {
    if (op == 'portalStatus') return authorized;
    if (op == 'recycle' || op == 'authorizePortal') {
      ops.add(op);
      throw failure;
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

void main() {
  for (final authorized in [false, true]) {
    for (final typed in [false, true]) {
      testWidgets(
        'portal fallback from recycle authorized=$authorized typed=$typed',
        (t) async {
          final fake = PortalFixture(
            authorized,
            typed
                ? const CoreCommandError('fixture_stage', 'fixture message')
                : 'fixture message',
          );
          t.view.devicePixelRatio = 1;
          t.view.physicalSize = const Size(1100, 680);
          addTearDown(t.view.resetPhysicalSize);
          addTearDown(t.view.resetDevicePixelRatio);
          final messenger = t.binding.defaultBinaryMessenger;
          const channel = MethodChannel('wingdrive/integration');
          int opened = 0;
          messenger.setMockMethodCallHandler(channel, (call) async {
            if (call.method == 'openOfficialCloud') {
              opened++;
              expect(call.arguments, isNull);
              return true;
            }
            return null;
          });
          addTearDown(() => messenger.setMockMethodCallHandler(channel, null));
          await t.pumpWidget(MaterialApp(home: Drive(createCore: () => fake)));
          await t.pump();
          await t.pump(const Duration(milliseconds: 500));
          await t.pump();
          await t.tap(find.text('个人云回收站'));
          await t.pump();
          await t.pump(const Duration(milliseconds: 500));
          await t.pump();
          expect(find.text('fixture message'), findsOneWidget);
          expect(opened, 0);
          expect(
            fake.ops.where((o) => o == 'authorizePortal').length,
            authorized ? 0 : 1,
          );
          expect(
            fake.ops.where((o) => o == 'recycle').length,
            authorized ? 1 : 0,
          );
          await t.tap(find.text('打开天翼云盘官网'));
          await t.pump();
          await t.pump(const Duration(milliseconds: 500));
          await t.pump();
          expect(opened, 1);
          expect(find.text('fixture message'), findsOneWidget);
        },
      );
    }
  }
}
