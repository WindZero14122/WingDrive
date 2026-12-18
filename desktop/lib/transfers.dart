part of 'main.dart';

extension Transfers on _DriveState {
  Future<void> transferSettings() async {
    Map<String, dynamic>? loaded;
    await run('正在读取设置', () async {
      try {
        loaded = Map<String, dynamic>.from(await core!.call('limits'));
      } catch (e) {
        if (mounted) notice(e is String ? e : '无法读取传输设置');
      }
    });
    final limits = loaded;
    if (!mounted || limits == null) return;
    final saved = await showDialog<bool>(
      context: context,
      builder: (ctx) => StatefulBuilder(
        builder: (ctx, redraw) {
          Widget choice(String key, String label, List<int> values) =>
              DropdownButtonFormField<int>(
                initialValue: limits[key],
                decoration: InputDecoration(labelText: label),
                items: [
                  for (final n in {
                    ...values,
                    limits[key] as int,
                  }.toList()..sort())
                    DropdownMenuItem(
                      value: n,
                      child: Text(
                        key == 'Parallel'
                            ? '$n 个任务'
                            : n == 0
                            ? '不限速'
                            : '${sizeText(n * 1024)}/s',
                      ),
                    ),
                ],
                onChanged: (n) {
                  if (n != null) redraw(() => limits[key] = n);
                },
              );
          const rates = [
            0,
            128,
            256,
            512,
            1024,
            2048,
            4096,
            8192,
            16384,
            32768,
            65536,
          ];
          return AlertDialog(
            title: const Text('传输设置'),
            scrollable: true,
            content: SizedBox(
              width: 320,
              child: Column(
                mainAxisSize: MainAxisSize.min,
                children: [
                  choice('Parallel', '同时传输', List.generate(8, (i) => i + 1)),
                  choice('UpKiB', '上传总速度', rates),
                  choice('DownKiB', '下载总速度', rates),
                ],
              ),
            ),
            actions: [
              TextButton(
                onPressed: () => Navigator.pop(ctx),
                child: const Text('取消'),
              ),
              FilledButton(
                onPressed: () => Navigator.pop(ctx, true),
                child: const Text('保存'),
              ),
            ],
          );
        },
      ),
    );
    if (!mounted || saved != true) return;
    await run('正在保存设置', () async {
      try {
        final result = await core!.call(
          'setLimits',
          options: {'Limits': limits},
        );
        if (mounted) {
          applyJobs(result);
          notice('已保存传输设置');
        }
      } catch (e) {
        if (mounted) notice(e is String ? e : '无法更新传输设置');
      }
    });
  }

  String timing(Map j) {
    final speed = samples[j['Key']]?.$3 ?? 0;
    if (speed <= 0 || j['State'] != 'running') return '';
    final seconds = ((j['Size'] - j['Done']) / speed).ceil();
    final eta = seconds >= 3600
        ? '${seconds ~/ 3600} 小时 ${seconds % 3600 ~/ 60} 分'
        : seconds >= 60
        ? '${seconds ~/ 60} 分 ${seconds % 60} 秒'
        : '$seconds 秒';
    return '   ${sizeText(speed)}/s${seconds > 0 ? '   剩余 $eta' : ''}';
  }

  Future<void> hideToTray() async {
    try {
      await const MethodChannel('wingdrive/tray').invokeMethod<void>('hide');
    } catch (_) {
      if (mounted) notice('无法隐藏到托盘，窗口保持打开');
    }
  }

  Future<void> handleClose() async {
    if (closing) return;
    if (busy && signed) {
      notice('请等待当前操作结束');
      return;
    }
    closing = true;
    try {
      if (hasActiveTransfers) {
        final exit = await showDialog<bool>(
          context: context,
          builder: (ctx) => AlertDialog(
            title: const Text('仍有任务正在传输'),
            content: const Text('退出会先暂停正在传输的任务，下次打开可手动继续。'),
            actions: [
              TextButton(
                onPressed: () => Navigator.pop(ctx),
                child: const Text('取消'),
              ),
              FilledButton(
                onPressed: () => Navigator.pop(ctx, true),
                child: const Text('暂停并退出'),
              ),
            ],
          ),
        );
        if (!mounted || exit != true) return;
        update(() {
          busy = true;
          activity = '正在保存传输进度';
        });
        final watch = Stopwatch()..start();
        if (jobs.any(activeJob)) applyJobs(await core!.call('pauseAll'));
        for (final group in bulkJobs.where(activeBulk).toList()) {
          await changeBulk(group['ID'] as String, 'bulkPause');
        }
        while (mounted && hasActiveTransfers) {
          if (watch.elapsed.inSeconds >= 15) throw '暂停仍在进行，请稍后再退出';
          await Future<void>.delayed(const Duration(milliseconds: 200));
          if (mounted && jobs.any(activeJob))
            applyJobs(await core!.call('jobs'));
          if (mounted && bulkJobs.any(activeBulk))
            await pollBulk(initial: true);
        }
      }
      if (mounted && disk != null) await disconnectDrive();
      if (mounted) {
        await windowManager.setPreventClose(false);
        try {
          await windowManager.close();
        } catch (_) {
          await windowManager.setPreventClose(true);
          rethrow;
        }
      }
    } catch (e) {
      if (mounted) notice(e is String ? e : '无法退出，请稍后重试');
    } finally {
      closing = false;
      if (mounted && busy) update(() => busy = false);
    }
  }

  Map<String, dynamic> downloadSpec(Map e, String local) => {
    'Family': family,
    'Path': child(path, e['Name']),
    'Local': local,
    'ID': e['ID'],
    'Size': e['Dir'] == true ? 0 : e['Size'],
    'Dir': e['Dir'] == true,
  };
  Future<void> uploadFolder({bool sourceOnly = false}) async {
    final targetFamily = family;
    final targetPath = path;
    final client = core;
    final session = bulkSessionRevision;
    final folder = await widget.pickDirectory(
      confirmButtonText: sourceOnly ? '预览源码上传' : '上传此文件夹',
    );
    if (folder == null ||
        !mounted ||
        client != core ||
        session != bulkSessionRevision)
      return;
    final target = (targetFamily, targetPath, folder);
    bool sameSession() =>
        mounted && client == core && session == bulkSessionRevision;
    if (bulkRequests.containsKey((target, !sourceOnly))) {
      throw '此文件夹有未确认的批量请求，请在同一上传方式下检查或重试';
    }
    if (sourceOnly) {
      final preview = await client!.call('bulkSourcePreview', local: folder);
      if (!sameSession()) return;
      if (preview is! Map ||
          preview['Included'] is! int ||
          (preview['Included'] as int) < 0 ||
          preview['Excluded'] is! int ||
          (preview['Excluded'] as int) < 0 ||
          preview['PreviewIdentity'] is! String ||
          (preview['PreviewIdentity'] as String).isEmpty ||
          preview['Examples'] is! List ||
          !(preview['Examples'] as List).every((item) => item is String)) {
        throw '无法读取源码上传预览，未创建上传任务';
      }
      final included = preview['Included'] as int;
      final excluded = preview['Excluded'] as int;
      final unsupported = preview['Unsupported'];
      final space = spaces[targetFamily] ?? '当前空间';
      final cloudPath = targetPath == '.' ? '/' : '/$targetPath';
      final examples = (preview['Examples'] as List).cast<String>().take(20);
      final confirmed = await showDialog<bool>(
        context: context,
        builder: (ctx) => AlertDialog(
          scrollable: true,
          title: const Text('预览：只传源码'),
          content: Column(
            mainAxisSize: MainAxisSize.min,
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              Text('上传到：$space $cloudPath'),
              Text('拟上传 $included 项 · 排除 $excluded 项'),
              if (unsupported is int && unsupported > 0)
                Text('另有 $unsupported 项不可读取或不受支持，不属于排除规则。'),
              const Text('只排除预设目录和 Git 元数据，不按文件扩展名筛选。其余文件（含隐藏配置）仍会上传。'),
              if (included == 0) const Text('没有可上传的内容。'),
              if (examples.isNotEmpty) ...[
                const SizedBox(height: 12),
                const Text('排除示例（不统计子目录中的文件）'),
                for (final item in examples)
                  Text(item, maxLines: 3, overflow: TextOverflow.ellipsis),
              ],
              if (excluded > examples.length)
                Text('另有 ${excluded - examples.length} 项未显示'),
              const SizedBox(height: 12),
              const Text('仅本次生效。确认后会重新扫描；如果整个文件夹被替换，需要重新预览。'),
            ],
          ),
          actions: [
            TextButton(
              onPressed: () => Navigator.pop(ctx, false),
              child: const Text('取消'),
            ),
            FilledButton(
              onPressed: included == 0 ? null : () => Navigator.pop(ctx, true),
              child: const Text('确认只传源码'),
            ),
          ],
        ),
      );
      if (confirmed == true && sameSession()) {
        await startBulk(
          target,
          previewIdentity: preview['PreviewIdentity'] as String,
        );
      }
      return;
    }
    if (!bulkRequests.containsKey((target, false))) {
      try {
        await enqueue([
          {
            'Upload': true,
            'Dir': true,
            'Family': target.$1,
            'Path': target.$2,
            'Local': target.$3,
          },
        ]);
        return;
      } on CoreCommandError catch (e) {
        if (e.code != 'queue_capacity') rethrow;
      }
    }
    if (mounted && client == core && session == bulkSessionRevision)
      await startBulk(target);
  }

  Future<void> uploadFiles(List<XFile> files) async {
    if (!mounted || files.isEmpty) return;
    await enqueue([
      for (final f in files)
        {
          'Upload': true,
          'Dir': f is DropItemDirectory,
          'Family': family,
          'Path': path,
          'Local': f.path,
        },
    ]);
  }

  Future<void> downloadFiles(List<Map> items) async {
    if (items.length == 1 && !items.single['Dir'])
      return download(items.single['Name']);
    final dir = await widget.pickDirectory();
    if (dir == null || !mounted) return;
    final invalid = RegExp(
      r'[<>:"/\\|?*\x00-\x1f]|[. ]$|^(con|prn|aux|nul|com[1-9]|lpt[1-9])(\.|$)',
      caseSensitive: false,
    );
    if (items.any((e) => invalid.hasMatch(e['Name'])))
      throw '包含 Windows 不支持的文件名，请单独另存为';
    await enqueue([
      for (final e in items) downloadSpec(e, '$dir\\${e['Name']}'),
    ]);
  }

  Future<void> enqueue(List<Map<String, dynamic>> tasks) async {
    final result = await core!.call('enqueue', options: {'Tasks': tasks});
    if (!mounted) return;
    final known = jobs.map((j) => j['Key']).toSet();
    applyJobs(result);
    notice(
      '已加入传输中心，共 ${jobs.where((j) => !known.contains(j['Key'])).length} 项',
    );
  }

  void applyJobs(List result, {bool initial = false, String cursor = ''}) {
    jobCursor = cursor;
    final updated = result.cast<Map>();
    final now = currentElapsedMs;
    final running = {
      for (final j in updated)
        if (j['State'] == 'running') j['Key'] as String: j['Done'] as int,
    };
    samples.removeWhere((k, _) => !running.containsKey(k));
    running.forEach((key, bytes) {
      final old = samples[key];
      if (old == null || old.$2 > bytes) {
        samples[key] = (now, bytes, 0);
      } else if (now - old.$1 >= 500) {
        samples[key] = (
          now,
          bytes,
          ((bytes - old.$2) * 1000) ~/ (now - old.$1),
        );
      }
    });
    final previous = {for (final j in jobs) j['Key']: j['State']};
    if (!initial && !closing && notifications) {
      final issues = <String>{};
      for (final j in updated) {
        final String key = j['Key'];
        final changed = previous[key] != j['State'];
        if (needsAttention(j) && (changed || batchIssues.contains(key)))
          issues.add(key);
        if (changed && j['State'] == 'done') batchCompleted = true;
      }
      batchIssues
        ..clear()
        ..addAll(issues);
      if (widget.native &&
          !updated.any(activeJob) &&
          (batchIssues.isNotEmpty || batchCompleted) &&
          !updated.any(
            (j) => j['State'] == 'paused' && previous[j['Key']] != 'paused',
          )) {
        unawaited(
          const MethodChannel('wingdrive/tray')
              .invokeMethod<void>(
                batchIssues.isNotEmpty ? 'failed' : 'complete',
              )
              .catchError((_) {}),
        );
      }
    }
    if (!updated.any(activeJob) || !notifications || closing) {
      batchIssues.clear();
      batchCompleted = false;
    }
    final finished = updated.where(
      (j) => j['State'] == 'done' && previous[j['Key']] != 'done' && !initial,
    );
    for (final j in finished) {
      if (j['Upload']) {
        quota.remove(j['Family']);
        pendingRefresh.add((j['Family'] as String, j['Path'] as String));
        if ((j['Base'] ?? '') != '')
          pendingRefresh.add((j['Family'] as String, j['Base'] as String));
      }
    }
    final conflicts = updated
        .where(
          (j) => j['State'] == 'conflict' && previous[j['Key']] != 'conflict',
        )
        .length;
    if (!initial && !transferView && conflicts > 0) {
      ScaffoldMessenger.of(context)
        ..hideCurrentSnackBar()
        ..showSnackBar(
          SnackBar(
            content: Text('$conflicts 个同名文件待处理'),
            action: SnackBarAction(
              label: '查看',
              onPressed: () {
                if (mounted)
                  update(() {
                    transferView = true;
                    jobFilter = '待处理';
                  });
              },
            ),
          ),
        );
    }
    update(() {
      jobs = updated;
      jobError = null;
    });
  }

  bool recordTransferSpeeds(Map result, int now) {
    var changed = false;
    final up = parseCumulativeBytes(result, 'UploadBytes');
    if (up != null && uploadSpeed.record(up, now)) changed = true;
    final down = parseCumulativeBytes(result, 'DownloadBytes');
    if (down != null && downloadSpeed.record(down, now)) changed = true;
    return changed;
  }

  Future<void> pollJobs({bool initial = false}) async {
    final c = core;
    final session = bulkSessionRevision;
    if (c == null || !mounted || !signed) return;
    if (!initial) {
      if (closing ||
          busy ||
          !c.idle ||
          ModalRoute.of(context)?.isCurrent != true)
        return;
      if (!transferView &&
          pendingRefresh.contains((family, path)) &&
          selected.isEmpty) {
        pendingRefresh.remove((family, path));
        await run('正在刷新文件', () => load(family, path));
        return;
      }
      if (!jobs.any(activeJob) && !(transferView && bulkJobs.any(activeBulk))) {
        final uploadChanged = uploadSpeed.markIdle();
        final downloadChanged = downloadSpeed.markIdle();
        if (transferView && (uploadChanged || downloadChanged)) update(() {});
        return;
      }
    }
    try {
      final result = await c.call(
        'jobs',
        options: {'Delta': true, 'Cursor': jobCursor},
      );
      if (!mounted || core != c || session != bulkSessionRevision) return;
      if (result is List) {
        applyJobs(result, initial: initial);
        return;
      }
      if (result is! Map) throw '无法读取传输记录';
      final now = currentElapsedMs;
      final speedChanged = recordTransferSpeeds(result, now);
      final String cursor = result['Cursor'];
      if (result['Full'] != null) {
        applyJobs(result['Full'], initial: initial, cursor: cursor);
        return;
      }
      if (jobCursor.isEmpty || result['Count'] != jobs.length)
        throw '传输列表已变化，正在重新读取';
      final changes = result['Changes'] as List? ?? [];
      if (changes.isEmpty) {
        if (cursor != jobCursor) throw '传输进度已变化，正在重新读取';
        var redraw = jobError != null || speedChanged;
        samples.updateAll((key, sample) {
          if (now - sample.$1 < 500) return sample;
          if (sample.$3 != 0) redraw = true;
          return (now, sample.$2, 0);
        });
        if (redraw) update(() => jobError = null);
        return;
      }
      final next = List<Map>.of(jobs);
      for (final change in changes) {
        final int i = change['Index'];
        final Map item = change['Item'];
        if (i < 0 || i >= next.length || next[i]['Key'] != item['Key'])
          throw '传输列表已变化，正在重新读取';
        next[i] = item;
      }
      applyJobs(next, cursor: cursor);
    } catch (e) {
      if (mounted && core == c && session == bulkSessionRevision) {
        jobCursor = '';
        update(() => jobError = e is String ? e : '无法读取传输记录');
      }
    }
  }

  Future<void> resolveConflict(Map job) async {
    final local = job['Local'] as String;
    final name = job['NewName'] ?? local.split(RegExp(r'[/\\]')).last;
    final target = job['Upload']
        ? '${spaces[job['Family']] ?? '家庭云'}:/${child(job['Path'], name)}'
        : local;
    final choice = await showDialog<String>(
      context: context,
      builder: (ctx) => AlertDialog(
        scrollable: true,
        title: Text(
          job['TwoWay'] == true
              ? (job['Upload'] ? '同步冲突 · 本地到云端' : '同步冲突 · 云端到本地')
              : '目标已有同名文件',
        ),
        content: SizedBox(
          width: 390,
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.start,
            mainAxisSize: MainAxisSize.min,
            children: [
              SelectableText(target),
              const SizedBox(height: 12),
              for (final option in [
                if (job['TwoWay'] == true &&
                    job['NewName'] == null &&
                    (job['Upload'] || job['Done'] == 0))
                  ('reverseSync', Icons.swap_vert, '切换传输方向', '重新检查另一端，覆盖前仍需确认'),
                ('keepBoth', Icons.file_copy_outlined, '保留两份', '自动为传入文件添加编号'),
                ('skip', Icons.skip_next_outlined, '跳过', '保留原文件，结束本次任务'),
                ('replace', Icons.find_replace, '覆盖', '使用传入文件替换原文件'),
              ])
                ListTile(
                  contentPadding: EdgeInsets.zero,
                  leading: Icon(option.$2),
                  title: Text(option.$3),
                  subtitle: Text(option.$4),
                  onTap: () => Navigator.pop(ctx, option.$1),
                ),
            ],
          ),
        ),
        actions: [
          TextButton(
            onPressed: () => Navigator.pop(ctx),
            child: const Text('稍后处理'),
          ),
        ],
      ),
    );
    if (!mounted || choice == null) return;
    if (choice == 'replace') {
      final yes = await showDialog<bool>(
        context: context,
        builder: (ctx) => AlertDialog(
          scrollable: true,
          title: const Text('确认覆盖原文件？'),
          content: Text('$target\n\n原文件内容将被替换，此操作无法在客户端撤销。'),
          actions: [
            TextButton(
              autofocus: true,
              onPressed: () => Navigator.pop(ctx),
              child: const Text('取消'),
            ),
            FilledButton(
              style: FilledButton.styleFrom(
                backgroundColor: Theme.of(ctx).colorScheme.error,
                foregroundColor: Theme.of(ctx).colorScheme.onError,
              ),
              onPressed: () => Navigator.pop(ctx, true),
              child: const Text('确认覆盖'),
            ),
          ],
        ),
      );
      if (!mounted || yes != true) return;
    }
    taskAction(choice, job);
  }

  void taskAction(String op, [Map? job]) {
    run('更新传输任务', () async {
      if ((op == 'discard' || op == 'restart') && !finishedJob(job!)) {
        final yes = await showDialog<bool>(
          context: context,
          builder: (ctx) => AlertDialog(
            title: Text(op == 'restart' ? '重新开始？' : '移除任务？'),
            content: Text('将丢弃此任务的断点，不会删除源文件。\n${job['Local']}'),
            actions: [
              TextButton(
                onPressed: () => Navigator.pop(ctx),
                child: const Text('取消'),
              ),
              FilledButton(
                onPressed: () => Navigator.pop(ctx, true),
                child: const Text('确定'),
              ),
            ],
          ),
        );
        if (yes != true || !mounted) return;
      }
      try {
        final result = await core!.call(
          op,
          options: job == null ? {} : {'ID': job['Key']},
        );
        if (mounted) applyJobs(result);
      } catch (e) {
        if (mounted) update(() => jobError = e is String ? e : '无法更新任务');
      }
    });
  }

  Widget transferLink(bool wide) {
    final active =
        jobs.where(activeJob).length + bulkJobs.where(activeBulk).length;
    final failed =
        jobError != null ||
        bulkError != null ||
        jobs.any(needsAttention) ||
        bulkJobs.any(needsBulkAttention);
    return ListTile(
      selected: transferView,
      selectedTileColor: Theme.of(context).colorScheme.primaryContainer,
      leading: Icon(
        failed ? Icons.error_outline : Icons.swap_vert,
        color: failed ? Theme.of(context).colorScheme.error : null,
      ),
      title: const Text('传输中心'),
      trailing: active == 0 ? null : Text('$active'),
      onTap: busy
          ? null
          : () {
              if (!wide) Navigator.pop(context);
              update(() {
                transferView = true;
                jobFilter = '全部';
              });
            },
    );
  }

  Widget transferPanel(bool wide) {
    final colors = Theme.of(context).colorScheme;
    final visible = jobs
        .where(
          (j) => switch (jobFilter) {
            '上传' => j['Upload'] as bool,
            '下载' => !j['Upload'],
            '未完成' => !finishedJob(j),
            '待处理' => j['State'] == 'conflict',
            '已跳过' => j['State'] == 'skipped',
            '失败' => j['State'] == 'failed',
            '已完成' => j['State'] == 'done',
            _ => true,
          },
        )
        .toList()
        .reversed
        .toList();
    final visibleBulk = bulkJobs
        .where((g) => showBulk(g, jobFilter))
        .toList()
        .reversed
        .toList();
    return Column(
      children: [
        Row(
          children: [
            if (!wide) const DrawerButton(),
            IconButton(
              tooltip: '返回文件夹',
              onPressed: () => update(() => transferView = false),
              icon: const Icon(Icons.arrow_back),
            ),
            Expanded(
              child: Text(
                '传输中心',
                style: Theme.of(context).textTheme.titleMedium,
              ),
            ),
            IconButton(
              tooltip: '刷新传输记录',
              onPressed: busy
                  ? null
                  : () => run('正在刷新传输', () async {
                      final result = await core!.call('jobs');
                      if (!mounted) return;
                      applyJobs(result as List);
                      await pollBulk(initial: true, showError: true);
                    }),
              icon: const Icon(Icons.refresh),
            ),
            IconButton(
              tooltip: '全部暂停',
              onPressed: busy || !hasActiveTransfers
                  ? null
                  : () => run('正在暂停传输', () async {
                      if (jobs.any(activeJob)) {
                        final result = await core!.call('pauseAll') as List;
                        if (!mounted) return;
                        applyJobs(result);
                      }
                      for (final group
                          in bulkJobs
                              .where(
                                (g) =>
                                    g['State'] == 'running' ||
                                    g['State'] == 'scanning',
                              )
                              .toList()) {
                        if (!mounted) return;
                        await changeBulk(group['ID'] as String, 'bulkPause');
                      }
                    }),
              icon: const Icon(Icons.pause_circle_outline),
            ),
            IconButton(
              tooltip: '全部继续',
              onPressed:
                  busy ||
                      (!jobs.any((j) => j['State'] == 'paused') &&
                          !bulkJobs.any((g) => g['State'] == 'paused'))
                  ? null
                  : () => run('正在继续传输', () async {
                      if (jobs.any((j) => j['State'] == 'paused')) {
                        final result = await core!.call('resumeAll') as List;
                        if (!mounted) return;
                        applyJobs(result);
                      }
                      for (final group
                          in bulkJobs
                              .where((g) => g['State'] == 'paused')
                              .toList()) {
                        if (!mounted) return;
                        await changeBulk(group['ID'] as String, 'bulkResume');
                      }
                    }),
              icon: const Icon(Icons.play_circle_outline),
            ),
            IconButton(
              tooltip: bulkJobs.isEmpty ? '清除已完成' : '清除已完成的普通传输',
              onPressed: busy || !jobs.any(finishedJob)
                  ? null
                  : () => taskAction('clearDone'),
              icon: const Icon(Icons.clear_all),
            ),
          ],
        ),
        Padding(
          padding: const EdgeInsets.fromLTRB(14, 0, 14, 6),
          child: Align(
            alignment: Alignment.centerLeft,
            child: Wrap(
              spacing: 16,
              runSpacing: 4,
              crossAxisAlignment: WrapCrossAlignment.center,
              children: [
                for (final entry in [
                  (Icons.upload_outlined, '上传', uploadSpeed.mbPerSec),
                  (Icons.download_outlined, '下载', downloadSpeed.mbPerSec),
                ])
                  Row(
                    mainAxisSize: MainAxisSize.min,
                    children: [
                      Icon(entry.$1, size: 15, color: colors.onSurfaceVariant),
                      const SizedBox(width: 4),
                      Text(
                        '${entry.$2} ${formatTransferSpeed(entry.$3)}',
                        style: Theme.of(context).textTheme.bodySmall?.copyWith(
                          color: colors.onSurfaceVariant,
                          fontFeatures: const [FontFeature.tabularFigures()],
                        ),
                      ),
                    ],
                  ),
              ],
            ),
          ),
        ),
        Align(
          alignment: Alignment.centerLeft,
          child: SingleChildScrollView(
            scrollDirection: Axis.horizontal,
            child: Row(
              children: [
                for (final name in [
                  '全部',
                  '下载',
                  '上传',
                  '待处理',
                  '未完成',
                  '失败',
                  '已完成',
                  '已跳过',
                ])
                  TextButton(
                    onPressed: () => update(() => jobFilter = name),
                    style: TextButton.styleFrom(
                      foregroundColor: jobFilter == name
                          ? colors.primary
                          : colors.onSurfaceVariant,
                    ),
                    child: Text(
                      name,
                      style: TextStyle(
                        fontWeight: jobFilter == name
                            ? FontWeight.bold
                            : FontWeight.normal,
                      ),
                    ),
                  ),
              ],
            ),
          ),
        ),
        if (jobFilter == '失败')
          Align(
            alignment: Alignment.centerRight,
            child: Padding(
              padding: const EdgeInsets.symmetric(horizontal: 12),
              child: Tooltip(
                message: '重试所有失败的普通上传，保留已有断点',
                child: TextButton.icon(
                  onPressed:
                      busy ||
                          !jobs.any(
                            (j) =>
                                j['Upload'] == true && j['State'] == 'failed',
                          )
                      ? null
                      : () => taskAction('retryFailedUploads'),
                  icon: const Icon(Icons.replay),
                  label: const Text('全部重试'),
                ),
              ),
            ),
          ),
        const Divider(height: 1),
        if (bulkError != null)
          ListTile(
            dense: true,
            leading: Icon(Icons.error_outline, color: colors.error),
            title: Text(bulkError!),
            trailing: IconButton(
              tooltip: '关闭批量任务提示',
              onPressed: () => update(() => bulkError = null),
              icon: const Icon(Icons.close),
            ),
          ),
        if (jobError != null)
          ListTile(
            leading: Icon(Icons.error_outline, color: colors.error),
            title: Text(jobError!),
            trailing: IconButton(
              onPressed: () => update(() => jobError = null),
              icon: const Icon(Icons.close),
            ),
          ),
        Expanded(
          child: visible.isEmpty && visibleBulk.isEmpty
              ? const Center(child: Text('暂无传输任务'))
              : ListView.separated(
                  itemCount: visibleBulk.length + visible.length,
                  separatorBuilder: (_, _) => const Divider(height: 1),
                  itemBuilder: (_, i) => i < visibleBulk.length
                      ? bulkCard(visibleBulk[i])
                      : jobRow(visible[i - visibleBulk.length]),
                ),
        ),
        const Divider(height: 1),
        ListTile(
          dense: true,
          title: Text(
            '传输中 ${jobs.where((j) => j['State'] == 'running').length}    等待 ${jobs.where((j) => j['State'] == 'queued').length}    失败 ${jobs.where((j) => j['State'] == 'failed').length}',
          ),
        ),
      ],
    );
  }

  Future<void> openDownload(Map j, bool reveal) async {
    try {
      await core!.call(
        reveal ? 'revealLocal' : 'openLocal',
        options: {'ID': j['Key']},
      );
    } catch (_) {
      if (mounted) notice(reveal ? '无法定位，请检查文件是否已移动' : '无法打开，请检查文件或默认应用设置');
    }
  }

  Widget jobRow(Map j) {
    final colors = Theme.of(context).colorScheme;
    final bool upload = j['Upload'];
    final String state = j['State'], local = j['Local'], remote = j['Path'];
    final String name = upload
        ? j['NewName'] ?? local.split(RegExp(r'[/\\]')).last
        : local.split(RegExp(r'[/\\]')).last;
    final total = j['Size'] as int, done = j['Done'] as int;
    final progress = total == 0
        ? (state == 'done' ? 1.0 : 0.0)
        : (done / total).clamp(0.0, 1.0);
    final location =
        '${spaces[j['Family']] ?? '家庭云'}:/${remote == '.' ? '' : remote}';
    Widget button(String label, String op, IconData icon) => IconButton(
      tooltip: label,
      onPressed: busy ? null : () => taskAction(op, j),
      icon: Icon(icon, size: 20),
    );
    return Padding(
      padding: const EdgeInsets.symmetric(vertical: 12, horizontal: 14),
      child: Row(
        children: [
          Icon(
            j['Dir'] == true
                ? Icons.folder_outlined
                : upload
                ? Icons.upload_outlined
                : Icons.download_outlined,
            color: colors.primary,
          ),
          const SizedBox(width: 12),
          Expanded(
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                Tooltip(
                  message: '$location\n$local',
                  child: Text(
                    name,
                    maxLines: 1,
                    overflow: TextOverflow.ellipsis,
                    style: const TextStyle(fontWeight: FontWeight.w600),
                  ),
                ),
                Text(
                  upload ? location : local,
                  maxLines: 1,
                  overflow: TextOverflow.ellipsis,
                  style: Theme.of(context).textTheme.bodySmall,
                ),
                const SizedBox(height: 7),
                LinearProgressIndicator(
                  value: progress,
                  color: state == 'failed'
                      ? colors.error
                      : state == 'done'
                      ? const Color(0xff268459)
                      : colors.primary,
                ),
                const SizedBox(height: 4),
                Text(
                  '${jobLabels[state]}   ${sizeText(done)} / ${sizeText(total)}   ${(progress * 100).toStringAsFixed(1)}%${timing(j)}',
                  style: Theme.of(context).textTheme.bodySmall,
                ),
                if (state == 'failed')
                  Text(j['Error'], style: TextStyle(color: colors.error)),
              ],
            ),
          ),
          if (state == 'conflict')
            TextButton.icon(
              icon: const Icon(Icons.file_copy_outlined),
              label: const Text('处理'),
              onPressed: busy ? null : () => resolveConflict(j),
            )
          else if (state == 'running' || state == 'queued')
            button('暂停', 'pause', Icons.pause)
          else if (state != 'pausing') ...[
            if (state == 'done' && !upload) ...[
              if (j['CanOpen'] == true)
                IconButton(
                  tooltip: '用默认应用打开',
                  onPressed: busy ? null : () => openDownload(j, false),
                  icon: const Icon(Icons.open_in_new, size: 20),
                ),
              IconButton(
                tooltip: '打开所在位置',
                onPressed: busy ? null : () => openDownload(j, true),
                icon: const Icon(Icons.folder_open, size: 20),
              ),
            ],
            if (state == 'paused' || state == 'failed')
              button(
                state == 'failed' ? '重试' : '继续',
                'resume',
                Icons.play_arrow,
              ),
            if (state == 'failed') button('重新开始', 'restart', Icons.restart_alt),
            button('移除任务', 'discard', Icons.close),
          ],
        ],
      ),
    );
  }
}
