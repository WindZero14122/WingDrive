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
}
