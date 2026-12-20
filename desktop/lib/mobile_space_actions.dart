part of 'mobile.dart';

class _SpaceAction {
  const _SpaceAction(this.client, this.family, this.directory, this.isCurrent);
  final Core client;
  final String family, directory;
  final bool Function() isCurrent;

  Future<String> account() async {
    if (!isCurrent()) throw '位置已变化，请重试。';
    final accounts = await client.call('accounts').timeout(_downloadDeadline);
    if (!isCurrent()) throw '位置已变化，请重试。';
    if (accounts is List) {
      final owners = accounts.whereType<Map>().where(
        (row) => row['Current'] == true,
      );
      if (owners.length == 1 &&
          owners.single['ID'] is String &&
          (owners.single['ID'] as String).isNotEmpty)
        return owners.single['ID'] as String;
    }
    throw '暂时无法确认当前账号。';
  }

  Future<void> check(String owner) async {
    if (await account() != owner || !isCurrent()) throw '账号或位置已变化，请重试。';
  }
}

String _readSpaceAmount(Map value, String field) {
  final amount = value[field];
  // A positive old-core value is known. Zero in a new payload has a presence
  // flag, while an older core omits the field entirely for zero.
  if (amount is int && amount > 0) return sizeText(amount);
  if ((amount == null || (amount is int && amount == 0)) &&
      value['${field}Known'] == true)
    return '0 B';
  return '未知';
}

extension _BrowserSpaceActions on _BrowserState {
  _SpaceAction? currentSpaceAction() {
    final client = core;
    if (busy || !signed || client == null) return null;
    final selected = family, directory = path;
    return _SpaceAction(
      client,
      selected,
      directory,
      () =>
          mounted &&
          signed &&
          identical(core, client) &&
          family == selected &&
          path == directory,
    );
  }

  Future<void> showSpaceDetails() async {
    final action = currentSpaceAction();
    if (action == null) return;
    final label =
        spaces[action.family] ?? (action.family.isEmpty ? '个人云' : '家庭云');
    await run(() async {
      final owner = await action.account();
      Object? result;
      try {
        result = await action.client
            .call('space', family: action.family)
            .timeout(_downloadDeadline);
      } catch (_) {
        // A quota failure never borrows values from the other space.
      }
      await action.check(owner);
      if (!mounted || !action.isCurrent()) return;
      final values = result is Map ? result : const {};
      await showDialog<void>(
        context: context,
        builder: (context) => AlertDialog(
          title: Text('$label · 空间详情'),
          content: Column(
            mainAxisSize: MainAxisSize.min,
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              Text('剩余：${_readSpaceAmount(values, 'available')}'),
              Text('总量：${_readSpaceAmount(values, 'capacity')}'),
            ],
          ),
          actions: [
            TextButton(
              onPressed: () => Navigator.pop(context),
              child: const Text('关闭'),
            ),
          ],
        ),
      );
    });
  }

  Future<void> changeSpaceEntry([
    Map? selected,
    _SpaceAction? captured,
    String? capturedOwner,
  ]) async {
    final action = captured ?? currentSpaceAction();
    if (action == null ||
        !action.isCurrent() ||
        (selected != null && !entries.contains(selected))) {
      return;
    }
    final source = selected?['Name'], id = selected?['ID'];
    final rename = selected != null;
    if (rename &&
        (source is! String ||
            !_safeDownloadLeaf(source) ||
            id is! String ||
            id.isEmpty)) {
      await run(() async => throw '无法确认文件身份，未重命名。');
      return;
    }
    final place =
        '${spaces[action.family] ?? (action.family.isEmpty ? '个人云' : '家庭云')} · /${action.directory == '.' ? '' : action.directory}';
    bool succeeded = false;
    await run(() async {
      final owner = capturedOwner ?? await action.account();
      if (capturedOwner != null) await action.check(capturedOwner);
      if (!mounted || !action.isCurrent()) return;
      final next = await _spaceNameDialog(
        context,
        rename ? source as String : '',
        place,
        rename,
      );
      if (next == null || !action.isCurrent() || (rename && next == source))
        return;
      await action.check(owner);
      // Never turn an unavailable family into personal space. This read is
      // repeated after confirmation and before the one mutating RPC.
      if (action.family.isNotEmpty) {
        final response = await action.client
            .call('families')
            .timeout(_downloadDeadline);
        if (response is! List ||
            response
                    .whereType<Map>()
                    .where(
                      (r) =>
                          (r['familyId'] is int || r['familyId'] is String) &&
                          r['familyId'].toString() == action.family,
                    )
                    .length !=
                1) {
          throw '无法确认所选家庭云，未执行操作。';
        }
        await action.check(owner);
      }
      try {
        if (rename) {
          await action.client
              .call(
                'rename',
                family: action.family,
                path: action.directory,
                options: {
                  'selected': [
                    {'Name': source, 'ID': id},
                  ],
                  'target': next,
                },
              )
              .timeout(_downloadDeadline);
        } else {
          await action.client
              .call(
                'mkdir',
                family: action.family,
                path: action.directory == '.'
                    ? next
                    : '${action.directory}/$next',
              )
              .timeout(_downloadDeadline);
        }
      } on TimeoutException {
        throw '未收到操作确认。请刷新当前目录核对，不要直接重试。';
      }
      succeeded = true;
    });
    if (succeeded && action.isCurrent()) {
      await load(action.family, action.directory);
    }
  }
}

bool _validSpaceName(String input) =>
    _safeDownloadLeaf(input) &&
    input.length <= 128 &&
    !input.contains(RegExp(r'[<>:"|?*]'));

Future<String?> _spaceNameDialog(
  BuildContext context,
  String initial,
  String place,
  bool rename,
) {
  var value = initial;
  var submitted = false;
  return showDialog<String>(
    context: context,
    builder: (context) => StatefulBuilder(
      builder: (context, update) {
        void confirm() {
          if (submitted ||
              !_validSpaceName(value) ||
              (rename && initial == value))
            return;
          submitted = true;
          Navigator.pop(context, value);
        }

        return AlertDialog(
          title: Text(rename ? '重命名' : '新建文件夹'),
          content: Column(
            mainAxisSize: MainAxisSize.min,
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              Text(place),
              if (rename)
                Text(
                  '原名称：$initial',
                  maxLines: 2,
                  overflow: TextOverflow.ellipsis,
                ),
              TextFormField(
                initialValue: initial,
                autofocus: true,
                maxLength: 128,
                decoration: InputDecoration(
                  labelText: rename ? '新名称' : '文件夹名称',
                ),
                onChanged: (input) => update(() => value = input.trim()),
                onFieldSubmitted: (_) => confirm(),
              ),
            ],
          ),
          actions: [
            TextButton(
              onPressed: () => Navigator.pop(context),
              child: const Text('取消'),
            ),
            FilledButton(
              onPressed: _validSpaceName(value) && (!rename || initial != value)
                  ? confirm
                  : null,
              child: Text(rename ? '确认重命名' : '创建'),
            ),
          ],
        );
      },
    ),
  );
}
