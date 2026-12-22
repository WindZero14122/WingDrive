part of 'main.dart';

extension Backups on _DriveState {
  void stopWatching() {
    for (final sub in watchers) {
      unawaited(sub.cancel());
    }
    watchers.clear();
    scanDue.clear();
    backups = [];
  }

  void watchBackups(List saved) {
    stopWatching();
    final generation = backups = saved.cast<Map>();
    for (final rule in backups) {
      if (rule['Paused'] == true) continue;
      final String id = rule['ID'];
      scanDue[id] = DateTime.now();
      if (!widget.native) continue;
      void fallback() {
        if (identical(generation, backups)) scanStatus[id] = '监听中断，使用定时扫描';
      }

      try {
        watchers.add(
          Directory(rule['Local'])
              .watch(recursive: true)
              .listen(
                (event) {
                  if (!identical(generation, backups)) return;
                  final due = DateTime.now().add(const Duration(seconds: 3));
                  if (scanDue[id]?.isAfter(due) ?? true) scanDue[id] = due;
                },
                onError: (Object _) => fallback(),
                onDone: fallback,
              ),
        );
      } catch (_) {
        fallback();
      }
    }
  }

  Future<void> checkBackups() async {
    if (!mounted ||
        !signed ||
        busy ||
        closing ||
        scanDue.isEmpty ||
        core?.idle != true ||
        ModalRoute.of(context)?.isCurrent != true)
      return;
    final now = DateTime.now();
    for (final entry in scanDue.entries) {
      if (entry.value.isAfter(now)) continue;
      await run('正在扫描文件夹', () => scanOne(entry.key));
      return;
    }
  }

  Future<void> scanOne(String id, {bool manual = false}) async {
    scanDue[id] = DateTime.now().add(const Duration(minutes: 5));
    try {
      final result = await core!.call(
        'scanBackup',
        options: {'ID': id, 'BackupScanDetails': true},
      );
      final details = result is Map ? result : null;
      final count = details == null ? result as int : details['Added'] as int;
      final warnings = <String>[
        for (final item in const {
          'Links': '链接',
          'Names': '不支持的名称',
          'Conflicts': '重名项',
          'Unreadable': '无法读取的项',
          'SourceChanged': '入队前已变化、移走或锁定的项',
          'TooWide': '单层条目超过 65536 的目录',
          'TooDeep': '嵌套超过 128 层的目录',
          'Other': '其他不支持的项',
        }.entries)
          if (((details?[item.key] as int?) ?? 0) > 0)
            '${item.value} ${details![item.key]}',
      ];
      if (!mounted) return;
      final base = count == 0 ? '没有新增任务' : '已添加 $count 项传输';
      final text = [
        base,
        if (warnings.isNotEmpty) '已跳过：${warnings.join('、')}（未备份）',
        if (details?['StampLimit'] == true)
          '本规则的文件记录达到 8 MiB 安全上限，本轮未添加，请按子目录拆分备份规则',
        if (details?['Pending'] == true) '本轮未全部加入，将在后续扫描继续；队列已满时需先腾出空间',
      ].join('；');
      scanStatus[id] = '${TimeOfDay.now().format(context)}  $text';
      if (count > 0) applyJobs(await core!.call('jobs'));
      if (mounted && (manual || count > 0)) notice(text);
    } catch (e) {
      if (!mounted) return;
      final text = e is String ? e : '请检查本地文件夹';
      if (manual || scanStatus[id] != text) notice('文件夹扫描失败：$text');
      scanStatus[id] = text;
    }
  }

  String backupTarget(Map rule) {
    final folder = (rule['Local'] as String).split('\\').last;
    return '${spaces[rule['Family']] ?? '家庭云'}:/${child(rule['Path'], folder)}';
  }

  Future<void> backupSettings() async {
    final saved = await core!.call('backups') as List;
    if (!mounted) return;
    final result = await showDialog<(String, Map?)>(
      context: context,
      builder: (ctx) => AlertDialog(
        title: const Text('备份与同步'),
        scrollable: true,
        content: SizedBox(
          width: 490,
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.start,
            mainAxisSize: MainAxisSize.min,
            children: [
              if (saved.isEmpty) const Text('还没有关联的文件夹'),
              for (final rule in saved) ...[
                Text(
                  rule['TwoWay'] == true ? '双向同步' : '单向备份',
                  style: TextStyle(color: Theme.of(ctx).colorScheme.primary),
                ),
                Text(rule['Local'], style: Theme.of(ctx).textTheme.titleSmall),
                Text(backupTarget(rule)),
                Row(
                  children: [
                    Expanded(
                      child: Text(
                        rule['Paused']
                            ? '已暂停'
                            : scanStatus[rule['ID']] ?? '等待扫描',
                      ),
                    ),
                    if (!rule['Paused'])
                      IconButton(
                        tooltip: '立即扫描',
                        onPressed: () =>
                            Navigator.pop(ctx, ('scanBackup', rule as Map)),
                        icon: const Icon(Icons.refresh),
                      ),
                    IconButton(
                      tooltip: rule['Paused'] ? '继续备份' : '暂停备份',
                      onPressed: () => Navigator.pop(ctx, (
                        rule['Paused'] ? 'resumeBackup' : 'pauseBackup',
                        rule as Map,
                      )),
                      icon: Icon(
                        rule['Paused'] ? Icons.play_arrow : Icons.pause,
                      ),
                    ),
                    IconButton(
                      tooltip: '移除规则',
                      onPressed: () =>
                          Navigator.pop(ctx, ('removeBackup', rule as Map)),
                      icon: const Icon(Icons.delete_outline),
                    ),
                  ],
                ),
                const Divider(),
              ],
              const Text('客户端运行时监听本地变化，每 5 分钟补扫。暂停或移除规则不会取消已入队的任务。'),
            ],
          ),
        ),
        actions: [
          TextButton(
            onPressed: () => Navigator.pop(ctx),
            child: const Text('关闭'),
          ),
          FilledButton.icon(
            onPressed: saved.length >= 8
                ? null
                : () => Navigator.pop(ctx, ('addBackup', null)),
            icon: const Icon(Icons.add),
            label: const Text('添加文件夹'),
          ),
        ],
      ),
    );
    if (!mounted || result == null) return;
    final (op, rule) = result;
    if (op == 'scanBackup') return scanOne(rule!['ID'], manual: true);
    if (op == 'addBackup') {
      final local = await widget.pickDirectory(confirmButtonText: '选择备份文件夹');
      if (!mounted || local == null) return;
      if (!validUploadPath(local)) throw '请选择本地文件夹';
      final target = await destination('backup', [
        {'Local': local},
      ]);
      if (!mounted || target == null) return;
      final dest = backupTarget({
        'Local': local,
        'Family': target.$1,
        'Path': target.$2,
      });
      var sync = false;
      final mode = await showDialog<bool>(
        context: context,
        builder: (ctx) => StatefulBuilder(
          builder: (ctx, rebuild) => AlertDialog(
            scrollable: true,
            title: Text('关联文件夹 · ${accountName(accounts.first)}'),
            content: SizedBox(
              width: 400,
              child: Column(
                crossAxisAlignment: CrossAxisAlignment.start,
                mainAxisSize: MainAxisSize.min,
                children: [
                  SegmentedButton<bool>(
                    showSelectedIcon: false,
                    segments: const [
                      ButtonSegment(value: false, label: Text('单向备份')),
                      ButtonSegment(value: true, label: Text('双向同步')),
                    ],
                    selected: {sync},
                    onSelectionChanged: (v) => rebuild(() => sync = v.single),
                  ),
                  const SizedBox(height: 16),
                  SelectableText(local),
                  Icon(
                    sync ? Icons.swap_vert : Icons.arrow_downward,
                    color: Theme.of(ctx).colorScheme.primary,
                  ),
                  SelectableText(dest),
                  const Divider(height: 28),
                  Text(
                    sync
                        ? '两边独有的文件会复制到另一边，单侧删除会被补回。同名内容不一致时等待确认。请仅关联可信目录。'
                        : '首次上传全部内容，之后上传新增和修改的文件。同名时等待处理，不同步删除。',
                  ),
                ],
              ),
            ),
            actions: [
              TextButton(
                onPressed: () => Navigator.pop(ctx),
                child: const Text('取消'),
              ),
              FilledButton(
                onPressed: () => Navigator.pop(ctx, sync),
                child: Text(sync ? '启用同步' : '启用备份'),
              ),
            ],
          ),
        ),
      );
      if (!mounted || mode == null) return;
      final list = await core!.call(
        op,
        options: {'TwoWay': mode},
        local: local,
        family: target.$1,
        path: target.$2,
      );
      if (mounted) watchBackups(list as List);
    } else {
      if (op == 'removeBackup' &&
          (!await confirmBackup(
                '移除文件夹规则？',
                "${rule!['Local']}\n\n将清除这条规则的备份记录，保留本地和云端文件。",
                '移除',
              ) ||
              !mounted))
        return;
      final list = await core!.call(op, options: {'ID': rule!['ID']});
      if (mounted) {
        scanStatus.remove(rule['ID']);
        watchBackups(list as List);
      }
    }
  }

  Future<bool> confirmBackup(String title, String text, String action) async =>
      await showDialog<bool>(
        context: context,
        builder: (ctx) => AlertDialog(
          scrollable: true,
          title: Text(title),
          content: Text(text),
          actions: [
            TextButton(
              onPressed: () => Navigator.pop(ctx),
              child: const Text('取消'),
            ),
            FilledButton(
              onPressed: () => Navigator.pop(ctx, true),
              child: Text(action),
            ),
          ],
        ),
      ) ==
      true;
}
