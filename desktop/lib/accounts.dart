part of 'main.dart';

String _familyFileLimit(Object? raw) {
  if (raw is! int || raw <= 0) return '服务端未提供';
  const units = ['B', 'KiB', 'MiB', 'GiB', 'TiB', 'PiB', 'EiB'];
  var scale = 1;
  var index = 0;
  while (index < units.length - 1 && raw ~/ scale >= 1024) {
    scale *= 1024;
    index++;
  }
  if (raw % scale == 0) return '${raw ~/ scale} ${units[index]}';
  return '约 ${(raw / scale).toStringAsFixed(2)} ${units[index]}（$raw 字节）';
}

extension Accounts on _DriveState {
  Future<void> profile() async {
    final account = accounts.first;
    final usage = <String, (int, int)>{};
    final familyLimits = <String, String>{};
    String nickname = '';
    for (final id in spaces.keys) {
      try {
        final data = await core!.call('space', family: id) as Map;
        if (!mounted) return;
        if (id.isEmpty) nickname = (data['nickname'] as String? ?? '').trim();
        if (id.isNotEmpty)
          familyLimits[id] = _familyFileLimit(data['maxFileSize']);
        final total = data['capacity'] as int? ?? 0;
        if (total <= 0) continue;
        final free = (data['available'] as int? ?? 0).clamp(0, total);
        usage[id] = (total - free, total);
        quota[id] = '可用 ${sizeText(free)} / ${sizeText(total)}';
      } catch (_) {
        if (!mounted) return;
      }
    }
    if (!mounted) return;
    final alias = account['Alias'] as String? ?? '';
    final name = alias.isNotEmpty
        ? alias
        : nickname.isEmpty
        ? '云盘账号'
        : nickname;
    await showDialog<void>(
      context: context,
      builder: (ctx) => AlertDialog(
        scrollable: true,
        title: const Text('账号资料'),
        content: SizedBox(
          width: 360,
          child: Column(
            mainAxisSize: MainAxisSize.min,
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              ListTile(
                contentPadding: EdgeInsets.zero,
                leading: CircleAvatar(child: Text(name.characters.first)),
                title: Text(name, overflow: TextOverflow.ellipsis),
                subtitle: Text(
                  [
                    if (nickname.isNotEmpty && nickname != name) nickname,
                    account['Label'],
                  ].join('\n'),
                ),
              ),
              for (final s in spaces.entries) ...[
                const SizedBox(height: 14),
                Text(s.value),
                const SizedBox(height: 6),
                if (usage[s.key] case (final used, final total)) ...[
                  LinearProgressIndicator(
                    value: used / total,
                    semanticsLabel: '${s.value}已用',
                  ),
                  const SizedBox(height: 4),
                  Text(
                    '已用 ${sizeText(used)} / ${sizeText(total)}，剩余 ${sizeText(total - used)}',
                  ),
                ] else
                  const Text('容量暂不可用'),
                if (s.key.isNotEmpty) ...[
                  const SizedBox(height: 4),
                  Text('单文件上传上限：${familyLimits[s.key] ?? '暂时无法读取'}'),
                ],
              ],
            ],
          ),
        ),
        actions: [
          TextButton(
            onPressed: () => Navigator.pop(ctx),
            child: const Text('关闭'),
          ),
        ],
      ),
    );
  }

  String accountName(Map a) =>
      (a['Alias'] ?? '').isEmpty ? a['Label'] : a['Alias'];
  Future<void> editAlias(Map account) async {
    var value = account['Alias'] as String? ?? '';
    final label = await showDialog<String>(
      context: context,
      builder: (ctx) => AlertDialog(
        title: Text('账号备注 · ${account['Label']}'),
        scrollable: true,
        content: TextFormField(
          autofocus: true,
          initialValue: value,
          maxLength: 24,
          decoration: const InputDecoration(
            labelText: '本机备注',
            hintText: '留空恢复默认显示',
          ),
          onChanged: (v) => value = v,
          onFieldSubmitted: (v) => Navigator.pop(ctx, v.trim()),
        ),
        actions: [
          TextButton(
            onPressed: () => Navigator.pop(ctx),
            child: const Text('取消'),
          ),
          FilledButton(
            onPressed: () => Navigator.pop(ctx, value.trim()),
            child: const Text('保存'),
          ),
        ],
      ),
    );
    if (!mounted || label == null) return;
    await run('正在保存备注', () async {
      final profiles =
          await core!.call(
                'accountAlias',
                options: {'ID': account['ID'], 'target': label},
              )
              as List;
      if (mounted) update(() => accounts = profiles.cast<Map>());
    });
  }

  Widget accountTile(bool wide) => Column(
    mainAxisSize: MainAxisSize.min,
    children: [
      const Divider(height: 1),
      ListTile(
        leading: const Icon(Icons.account_circle_outlined),
        horizontalTitleGap: 8,
        title: Text(
          accounts.isEmpty ? '账号管理' : accountName(accounts.first),
          maxLines: 1,
          overflow: TextOverflow.ellipsis,
        ),
        subtitle: const Text('切换账号'),
        trailing: const Icon(Icons.unfold_more, size: 18),
        enabled: !busy,
        onTap: () {
          if (!wide) Navigator.pop(context);
          manageAccounts();
        },
      ),
      ListTile(
        enabled: !busy,
        leading: const Icon(Icons.logout),
        title: const Text('退出登录'),
        onTap: logout,
      ),
    ],
  );

  Future<void> manageAccounts() async {
    if (busy) return;
    final id = await showDialog<String>(
      context: context,
      builder: (ctx) => AlertDialog(
        title: const Text('云盘账号'),
        scrollable: true,
        content: SizedBox(
          width: 360,
          child: Column(
            mainAxisSize: MainAxisSize.min,
            children: [
              for (final account in accounts)
                ListTile(
                  contentPadding: EdgeInsets.zero,
                  title: Text(
                    accountName(account),
                    maxLines: 1,
                    overflow: TextOverflow.ellipsis,
                  ),
                  subtitle: Text(
                    [
                      if (accountName(account) != account['Label'])
                        account['Label'],
                      if (account['Current']) quota[''] ?? '当前账号' else '已登录',
                    ].join('\n'),
                  ),
                  leading: IconButton(
                    tooltip: '编辑备注',
                    icon: const Icon(Icons.edit_outlined, size: 18),
                    onPressed: () =>
                        Navigator.pop(ctx, 'edit:${account['ID']}'),
                  ),
                  trailing: account['Current']
                      ? const Tooltip(
                          message: '账号资料',
                          child: Icon(Icons.info_outline),
                        )
                      : const Icon(Icons.chevron_right),
                  onTap: account['Current']
                      ? () => Navigator.pop(ctx, 'profile')
                      : () => Navigator.pop(ctx, account['ID']),
                ),
              if (hasActiveTransfers) const Text('切换或添加账号前，请先暂停传输。'),
            ],
          ),
        ),
        actions: [
          TextButton(
            onPressed: () => Navigator.pop(ctx),
            child: const Text('关闭'),
          ),
          FilledButton.icon(
            onPressed: hasActiveTransfers ? null : () => Navigator.pop(ctx, ''),
            icon: const Icon(Icons.person_add_alt),
            label: const Text('添加账号'),
          ),
        ],
      ),
    );
    if (!mounted || id == null) return;
    if (id == 'profile') return run('正在读取账号资料', profile);
    if (id.startsWith('edit:')) {
      await editAlias(accounts.firstWhere((a) => a['ID'] == id.substring(5)));
      return;
    }
    if (hasActiveTransfers) {
      notice('请先暂停传输');
      return;
    }
    await run('正在切换账号', () async {
      if (id.isEmpty) {
        final ok = await showDialog<bool>(
          context: context,
          barrierDismissible: false,
          builder: (_) => _ScanLogin(core!, add: true),
        );
        if (ok != true) return;
      } else {
        await core!.call('switchAccount', options: {'ID': id});
      }
      if (mounted) {
        ScaffoldMessenger.of(context).clearSnackBars();
        await login(reuse: true);
      }
    });
  }
}
