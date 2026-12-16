import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:wingdrive/core.dart';
import 'package:wingdrive/main.dart';

class UpdateFake extends Core {
  final requests = <String>[];
  @override
  Future<dynamic> call(
    String op, {
    String family = '',
    String path = '.',
    String? local,
    Map<String, dynamic> options = const {},
    void Function(String)? onCode,
  }) async {
    requests.add('$op:$local:${options['ID']}');
    if (op == 'checkUpdate')
      return {
        'Version': '1.2.0+22',
        'Files': [
          {'Name': 'release.zip', 'Size': 200},
        ],
      };
    return 'output/release.zip';
  }
}

void main() {
  testWidgets('local update requires explicit destination and never executes', (
    t,
  ) async {
    final core = UpdateFake();
    final dirs = <String?>['source', null, 'output'];
    await t.pumpWidget(
      MaterialApp(
        home: UpdateDialog(
          core: core,
          info: const {'Version': '1.1.0+21', 'Online': false},
          pick: ({confirmButtonText}) async => dirs.removeAt(0),
        ),
      ),
    );
    expect(find.text('在线检查'), findsNothing);
    await t.tap(find.text('选择本地更新目录'));
    await t.pumpAndSettle();
    expect(find.text('可更新至 1.2.0+22'), findsOneWidget);
    await t.tap(find.text('便携版 ZIP'));
    await t.pumpAndSettle();
    expect(core.requests, ['checkUpdate:source:null']);
    await t.tap(find.text('便携版 ZIP'));
    await t.pumpAndSettle();
    expect(core.requests, [
      'checkUpdate:source:null',
      'saveUpdate:output:release.zip',
    ]);
    expect(find.text('output/release.zip'), findsOneWidget);
  });
}
