part of 'main.dart';

String transferError(Object error, String fallback) => switch (error) {
  CoreCommandError(:final message) => message,
  String text => text,
  _ => fallback,
};
int bulkCount(Map row, String key) => (row[key] as num?)?.toInt() ?? 0;
bool activeBulk(Map row) =>
    const {'scanning', 'running', 'pausing'}.contains(row['State']);
bool needsBulkAttention(Map row) =>
    const {'attention', 'failed'}.contains(row['State']);
String bulkStateLabel(Object? state) => switch (state) {
  'scanning' => '正在扫描',
  'running' => '正在上传',
  'pausing' => '正在暂停',
  'paused' => '已暂停',
  'attention' => '待处理',
  'done' => '已完成',
  'failed' => '失败',
  'skipped' => '已跳过',
  'conflict' => '同名冲突',
  _ => '等待上传',
};
bool showBulk(Map row, String filter) => switch (filter) {
  '下载' => false,
  '已完成' => row['State'] == 'done',
  '已跳过' => bulkCount(row, 'Skipped') > 0,
  '失败' => row['State'] == 'failed' || bulkCount(row, 'Failed') > 0,
  '待处理' => needsBulkAttention(row) || bulkCount(row, 'Conflict') > 0,
  '未完成' => row['State'] != 'done',
  _ => true,
};
String bulkNewRequestID() {
  final random = Random.secure();
  return List.generate(
    16,
    (_) => random.nextInt(256),
  ).map((b) => b.toRadixString(16).padLeft(2, '0')).join();
}

extension BulkUploads on _DriveState {
  Future<void> pollTransfers() async {
    final client = core;
    await pollJobs();
    if (mounted && core == client) await pollBulk();
  }

  Future<void> pollBulk({bool initial = false, bool showError = false}) async {
    final client = core;
    final session = bulkSessionRevision;
    if (client == null || !mounted || !signed) return;
    final now = currentElapsedMs;
    if (!initial &&
        (closing ||
            busy ||
            !client.idle ||
            ModalRoute.of(context)?.isCurrent != true ||
            (!transferView && !bulkJobs.any(activeBulk)) ||
            now - lastBulkPoll < 1200))
      return;
    lastBulkPoll = now;
    try {
      final result = await client.call('bulkList');
      if (mounted &&
          core == client &&
          session == bulkSessionRevision &&
          result is List)
        applyBulk(result.cast<Map>());
    } catch (e) {
      if (mounted &&
          core == client &&
          session == bulkSessionRevision &&
          (showError || bulkJobs.isNotEmpty)) {
        update(() => bulkError = transferError(e, '无法读取批量任务'));
      }
    }
  }

  void applyBulk(List<Map> groups) {
    final now = currentElapsedMs;
    final old = {for (final row in bulkJobs) row['ID']: row};
    final ids = groups.map((row) => row['ID']).toSet();
    bulkSamples.removeWhere((id, _) => !ids.contains(id));
    bulkByteSpeeds.removeWhere((id, _) => !ids.contains(id));
    for (final row in groups) {
      final id = row['ID'] as String;
      if (row['State'] == 'done' &&
          old[id] != null &&
          old[id]!['State'] != 'done') {
        pendingRefresh.add((
          row['Family'] as String? ?? '',
          row['Path'] as String? ?? '.',
        ));
      }
      final count = bulkCount(row, 'Done');
      final prev = bulkSamples[id];
      if (prev == null || !activeBulk(row) || count < prev.$2) {
        bulkSamples[id] = (now, count, 0);
      } else if (now - prev.$1 >= 900) {
        bulkSamples[id] = (
          now,
          count,
          (count - prev.$2) * 1000 / (now - prev.$1),
        );
      }
      final uploadBytes = parseCumulativeBytes(row, 'UploadBytes');
      if (uploadBytes != null) {
        final meter = bulkByteSpeeds.putIfAbsent(id, TransferSpeedMeter.new);
        if (!activeBulk(row)) {
          meter.rebaseline(uploadBytes, now);
        } else {
          meter.record(uploadBytes, now);
        }
      } else if (!activeBulk(row)) {
        bulkByteSpeeds[id]?.markIdle();
      }
    }
    update(() {
      bulkJobs = groups;
      bulkError = null;
    });
  }

  void upsertBulk(Map row) {
    final groups = bulkJobs.toList();
    final index = groups.indexWhere((g) => g['ID'] == row['ID']);
    if (index < 0) {
      groups.add(row);
    } else {
      groups[index] = row;
    }
    applyBulk(groups);
  }

  Future<void> startBulk(
    (String, String, String) target, {
    String? previewIdentity,
  }) async {
    final sourceOnly = previewIdentity != null;
    final client = core!;
    final session = bulkSessionRevision;
    final request = (target, sourceOnly);
    final alreadyPending = bulkRequests.containsKey(request);
    final id = bulkRequests.putIfAbsent(request, bulkNewRequestID);
    Map? summary;
    try {
      summary =
          await client.call(
                sourceOnly ? 'bulkSourceStart' : 'bulkStart',
                family: target.$1,
                path: target.$2,
                local: target.$3,
                options: {
                  'ID': id,
                  if (previewIdentity != null)
                    'PreviewIdentity': previewIdentity,
                },
              )
              as Map;
      if ((summary['SourceOnly'] == true) != sourceOnly) {
        summary = null;
        throw const FormatException('Bulk upload mode not confirmed');
      }
    } catch (error) {
      if (error is CoreCommandError &&
          (error.code == 'bulk_source_mode_conflict' ||
              error.code == 'bulk_source_preview_stale')) {
        if (!alreadyPending &&
            mounted &&
            core == client &&
            session == bulkSessionRevision) {
          bulkRequests.remove(request);
        }
        rethrow;
      }
      // Reconcile first; a deliberate retry uses the original key.
      if (mounted &&
          core == client &&
          session == bulkSessionRevision &&
          client.idle) {
        await pollBulk(initial: true);
        for (final row in bulkJobs) {
          if (row['ID'] == id && (row['SourceOnly'] == true) == sourceOnly) {
            summary = row;
            break;
          }
        }
      }
      if (summary == null) {
        throw '暂未确认批量任务是否已创建。请先查看传输中心；如需重试，请重新选择同一文件夹。';
      }
    }
    if (!mounted || core != client || session != bulkSessionRevision) return;
    bulkRequests.remove(request);
    upsertBulk(summary);
    update(() {
      transferView = true;
      jobFilter = '全部';
    });
    notice('已加入批量上传，可在传输中心查看进度');
  }

  Future<void> changeBulk(
    String id,
    String op, {
    Map<String, dynamic> extra = const {},
  }) async {
    final client = core!;
    final session = bulkSessionRevision;
    final result = await client.call(op, options: {'ID': id, ...extra}) as Map;
    if (mounted && core == client && session == bulkSessionRevision)
      upsertBulk(result);
  }

  void bulkAction(Map group, String op) {
    unawaited(run('正在更新批量任务', () => changeBulk(group['ID'] as String, op)));
  }

  Future<void> discardBulk(Map group) async {
    final client = core;
    final session = bulkSessionRevision;
    final id = group['ID'] as String;
    final confirm = await showDialog<bool>(
      context: context,
      builder: (ctx) => AlertDialog(
        title: const Text('移除批量任务？'),
        content: const Text('只删除本机的任务记录和断点。不会删除已上传的文件，也不会改动本机源文件。'),
        actions: [
          TextButton(
            onPressed: () => Navigator.pop(ctx),
            child: const Text('取消'),
          ),
          FilledButton(
            onPressed: () => Navigator.pop(ctx, true),
            child: const Text('确认移除'),
          ),
        ],
      ),
    );
    if (!mounted ||
        confirm != true ||
        core != client ||
        session != bulkSessionRevision)
      return;
    await run('正在移除批量任务', () async {
      if (await client!.call('bulkDiscard', options: {'ID': id}) != true) {
        throw '未确认移除结果，请刷新后重试';
      }
      if (mounted && core == client && session == bulkSessionRevision) {
        applyBulk(bulkJobs.where((row) => row['ID'] != id).toList());
      }
    });
  }

  Future<void> showBulkDetails(Map group) async {
    final client = core;
    final session = bulkSessionRevision;
    if (client == null || busy || !mounted) return;
    final id = group['ID'] as String;
    await showDialog<void>(
      context: context,
      builder: (_) => _BulkDetails(
        title: group['Name'] as String? ?? '批量上传',
        load: (offset, count, filter) async {
          if (!mounted || core != client || session != bulkSessionRevision)
            throw '当前账号已变化，请重新打开';
          return await client.call(
                'bulkDetail',
                options: {
                  'ID': id,
                  'Offset': offset,
                  'Count': count,
                  'StateFilter': filter,
                },
              )
              as Map;
        },
        action: (key, action) async {
          if (!mounted || core != client || session != bulkSessionRevision)
            throw '当前账号已变化，请重新打开';
          await changeBulk(
            id,
            'bulkItem',
            extra: {'ItemID': key, 'Action': action},
          );
        },
      ),
    );
  }

  Widget bulkCard(Map row) {
    final total = bulkCount(row, 'Total'), done = bulkCount(row, 'Done');
    final skipped = bulkCount(row, 'Skipped'),
        rate = bulkSamples[row['ID']]?.$3 ?? 0;
    final byteSpeed = bulkByteSpeeds[row['ID']]?.mbPerSec;
    final state = row['State'];
    final remote = row['Path'] as String? ?? '.';
    final location =
        '${spaces[row['Family']] ?? '家庭云'}: /${remote == '.' ? '' : remote}';
    final actions = Wrap(
      alignment: WrapAlignment.end,
      children: [
        if (state == 'scanning' || state == 'running')
          IconButton(
            tooltip: '暂停批量上传',
            icon: const Icon(Icons.pause),
            onPressed: busy ? null : () => bulkAction(row, 'bulkPause'),
          ),
        if (state == 'paused' || state == 'failed')
          IconButton(
            tooltip: state == 'failed' ? '重试批量上传' : '继续批量上传',
            icon: const Icon(Icons.play_arrow),
            onPressed: busy ? null : () => bulkAction(row, 'bulkResume'),
          ),
        if (const {'paused', 'done', 'failed', 'attention'}.contains(state))
          IconButton(
            tooltip: '移除批量任务',
            icon: const Icon(Icons.delete_outline),
            onPressed: busy ? null : () => discardBulk(row),
          ),
        TextButton(
          onPressed: busy ? null : () => showBulkDetails(row),
          child: const Text('查看批量明细'),
        ),
      ],
    );
    final content = Column(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: [
        Text(
          row['Name'] as String? ?? '批量上传',
          maxLines: 1,
          overflow: TextOverflow.ellipsis,
          style: const TextStyle(fontWeight: FontWeight.w600),
        ),
        Text(location, maxLines: 1, overflow: TextOverflow.ellipsis),
        const SizedBox(height: 4),
        Wrap(
          spacing: 10,
          runSpacing: 4,
          children: [
            Text(bulkStateLabel(state)),
            Text(
              state == 'scanning' || total == 0
                  ? '已发现 ${bulkCount(row, 'Scanned')} 项'
                  : '已上传 $done / $total 项',
            ),
            if (skipped > 0) Text('已跳过 $skipped'),
            if (bulkCount(row, 'Failed') > 0)
              Text('失败 ${bulkCount(row, 'Failed')}'),
            if (bulkCount(row, 'Conflict') > 0)
              Text('待处理 ${bulkCount(row, 'Conflict')}'),
            if (state == 'running' && rate > 0)
              Text('${rate.toStringAsFixed(1)} 项/秒'),
            if (state == 'running' && byteSpeed != null)
              Text(
                formatTransferSpeed(byteSpeed),
                style: const TextStyle(
                  fontFeatures: [FontFeature.tabularFigures()],
                ),
              ),
          ],
        ),
        if ((row['Error'] as String?)?.isNotEmpty == true)
          Text(
            row['Error'] as String,
            style: TextStyle(color: Theme.of(context).colorScheme.error),
          ),
        const SizedBox(height: 5),
        if (state == 'scanning' || total > 0)
          LinearProgressIndicator(
            value: state == 'scanning' || total == 0
                ? null
                : ((done + skipped) / total).clamp(0.0, 1.0),
          ),
      ],
    );
    return Card(
      key: ValueKey('bulk-${row['ID']}'),
      margin: const EdgeInsets.symmetric(horizontal: 12, vertical: 6),
      child: Padding(
        padding: const EdgeInsets.all(12),
        child: LayoutBuilder(
          builder: (_, box) => box.maxWidth < 460
              ? Column(
                  crossAxisAlignment: CrossAxisAlignment.stretch,
                  children: [content, actions],
                )
              : Row(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: [
                    Expanded(child: content),
                    const SizedBox(width: 12),
                    actions,
                  ],
                ),
        ),
      ),
    );
  }
}

class _BulkDetails extends StatefulWidget {
  const _BulkDetails({
    required this.title,
    required this.load,
    required this.action,
  });
  final String title;
  final Future<Map> Function(int offset, int count, String filter) load;
  final Future<void> Function(String item, String action) action;

  @override
  State<_BulkDetails> createState() => _BulkDetailsState();
}

class _BulkDetailsState extends State<_BulkDetails> {
  static const pageSize = 50;
  List<Map> items = [];
  int offset = 0, nextOffset = -1, total = 0;
  String stateFilter = '';
  bool busy = true;
  String? error;

  @override
  void initState() {
    super.initState();
    unawaited(fetch(0));
  }

  Future<void> fetch(int start) async {
    setState(() {
      busy = true;
      error = null;
    });
    try {
      final result = await widget.load(start, pageSize, stateFilter);
      if (start > 0 && bulkCount(result, 'Total') <= start) {
        if (mounted) await fetch(0);
        return;
      }
      if (!mounted) return;
      setState(() {
        offset = start;
        items = (result['Items'] as List?)?.cast<Map>() ?? [];
        total = bulkCount(result, 'Total');
        nextOffset = (result['NextOffset'] as int?) ?? -1;
      });
    } catch (e) {
      if (mounted) setState(() => error = transferError(e, '无法读取批量明细'));
    } finally {
      if (mounted) setState(() => busy = false);
    }
  }

  Future<void> change(Map item, String action) async {
    if (busy) return;
    try {
      if (action == 'replace') {
        final confirm = await showDialog<bool>(
          context: context,
          builder: (ctx) => AlertDialog(
            title: const Text('覆盖同名文件？'),
            content: const Text('此操作只覆盖这一项，其他同名项仍逐项处理。'),
            actions: [
              TextButton(
                onPressed: () => Navigator.pop(ctx),
                child: const Text('取消'),
              ),
              FilledButton(
                onPressed: () => Navigator.pop(ctx, true),
                child: const Text('确认覆盖'),
              ),
            ],
          ),
        );
        if (!mounted || confirm != true) return;
      }
      setState(() {
        busy = true;
        error = null;
      });
      await widget.action(item['Key'] as String, action);
      if (mounted) await fetch(offset);
    } catch (e) {
      if (mounted) setState(() => error = transferError(e, '无法更新该文件，请刷新后重试'));
    } finally {
      if (mounted) setState(() => busy = false);
    }
  }

  @override
  Widget build(BuildContext context) {
    final colors = Theme.of(context).colorScheme;
    final height = MediaQuery.sizeOf(context).height;
    return AlertDialog(
      title: Text(widget.title, maxLines: 2, overflow: TextOverflow.ellipsis),
      content: SizedBox(
        width: 620,
        height: (height * .46).clamp(140, 420).toDouble(),
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.stretch,
          children: [
            Align(
              alignment: Alignment.centerLeft,
              child: DropdownButton<String>(
                value: stateFilter,
                items: const [
                  DropdownMenuItem(value: '', child: Text('全部文件')),
                  DropdownMenuItem(value: 'conflict', child: Text('只看冲突')),
                  DropdownMenuItem(value: 'failed', child: Text('只看失败')),
                ],
                onChanged: busy
                    ? null
                    : (value) {
                        if (value == null || value == stateFilter) return;
                        setState(() {
                          stateFilter = value;
                          items = [];
                          offset = total = 0;
                          nextOffset = -1;
                        });
                        unawaited(fetch(0));
                      },
              ),
            ),
            if (busy) const LinearProgressIndicator(),
            if (error != null)
              Text(error!, style: TextStyle(color: colors.error)),
            Expanded(
              child: items.isEmpty
                  ? Center(child: Text(busy ? '正在读取…' : '暂无文件明细，请稍后刷新'))
                  : ListView.builder(
                      itemCount: items.length,
                      itemBuilder: (_, i) {
                        final item = items[i], state = item['State'];
                        final local = item['Local'] as String? ?? '';
                        final name =
                            item['NewName'] as String? ??
                            local.split(RegExp(r'[/\\]')).last;
                        final path = item['Path'] as String? ?? '';
                        final detail = item['Error'] as String? ?? '';
                        final receiptPending = item['ReceiptPending'] == true;
                        final status = receiptPending
                            ? '上传回执待核对'
                            : bulkStateLabel(state);
                        final allowed =
                            (item['Actions'] as List?)
                                ?.whereType<String>()
                                .toSet() ??
                            {};
                        final commands =
                            <String, String>{
                              'retry': item['ReceiptPending'] == true
                                  ? '核对云端'
                                  : '重试',
                              'keepBoth': '保留两份',
                              'replace': '覆盖',
                              'skip': '跳过',
                            }..removeWhere(
                              (command, _) => !allowed.contains(command),
                            );
                        return ListTile(
                          key: ValueKey(item['Key']),
                          leading: Icon(
                            item['Dir'] == true
                                ? Icons.folder_outlined
                                : Icons.description_outlined,
                          ),
                          title: Text(
                            name,
                            maxLines: 1,
                            overflow: TextOverflow.ellipsis,
                          ),
                          subtitle: Text(
                            '$path\n$status${detail.isEmpty ? '' : ' · $detail'}',
                            maxLines: 3,
                            overflow: TextOverflow.ellipsis,
                          ),
                          trailing: commands.isNotEmpty
                              ? PopupMenuButton<String>(
                                  tooltip: '处理这一项',
                                  enabled: !busy,
                                  onSelected: (action) => change(item, action),
                                  itemBuilder: (_) => [
                                    for (final command in commands.entries)
                                      PopupMenuItem(
                                        value: command.key,
                                        child: Text(command.value),
                                      ),
                                  ],
                                )
                              : null,
                        );
                      },
                    ),
            ),
            Text(
              items.isEmpty
                  ? '共 $total 项'
                  : '${offset + 1}–${offset + items.length} / $total 项',
            ),
          ],
        ),
      ),
      actions: [
        TextButton(
          onPressed: busy || offset == 0
              ? null
              : () => fetch(max(0, offset - pageSize)),
          child: const Text('上一页'),
        ),
        TextButton(
          onPressed: busy || nextOffset < 0 ? null : () => fetch(nextOffset),
          child: const Text('下一页'),
        ),
        TextButton(
          onPressed: busy ? null : () => fetch(offset),
          child: const Text('刷新明细'),
        ),
        TextButton(
          onPressed: () => Navigator.pop(context),
          child: const Text('关闭'),
        ),
      ],
    );
  }
}
