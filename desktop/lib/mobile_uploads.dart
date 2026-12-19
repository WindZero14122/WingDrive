part of 'mobile.dart';

const _uploadChannel = MethodChannel('wingdrive/documents');
// The shared native worker may be copying another file. A journal read may
// expire locally; the late reply must never continue this action.
const _uploadJournalReadDeadline = Duration(seconds: 10);
final _queueKey = RegExp(r'^[a-f0-9]{32}$');
final _stageHash = RegExp(r'^[a-f0-9]{64}$');
final _uploadId = RegExp(
  r'^[a-f0-9]{8}-[a-f0-9]{4}-4[a-f0-9]{3}-[89ab][a-f0-9]{3}-[a-f0-9]{12}$',
);

bool _uploadDirectory(String directory) =>
    directory == '.' || directory.split('/').every(_safeDownloadLeaf);

class _UploadRow {
  _UploadRow(Object? value, String owner) {
    if (value is! Map) throw const FormatException();
    final fields = [
      value['id'],
      value['local'],
      value['name'],
      value['family'],
      value['directory'],
      value['state'],
    ];
    if (!fields.every((v) => v is String)) throw const FormatException();
    id = fields[0] as String;
    local = fields[1] as String;
    name = fields[2] as String;
    family = fields[3] as String;
    directory = fields[4] as String;
    state = fields[5] as String;
    final n = value['size'];
    final k = value['key'];
    final identity = value['stagedIdentity'];
    final content = value['contentSha256'];
    final proof = value['proofId'];
    final parts = local.split('/');
    if (!_uploadId.hasMatch(id) ||
        !_safeDownloadLeaf(name) ||
        !_uploadDirectory(directory) ||
        !local.startsWith('/') ||
        local.contains('\\') ||
        parts.length < 6 ||
        !parts.skip(1).every(_safeDownloadLeaf) ||
        parts[parts.length - 5] != 'recoverable-uploads-v1' ||
        parts[parts.length - 4] != owner ||
        parts[parts.length - 3] != id ||
        parts[parts.length - 2] != 'data' ||
        parts.last != name ||
        n is! int ||
        n < 0 ||
        n > (8 << 30) ||
        !const {'ready', 'uncertain', 'queued', 'released'}.contains(state) ||
        (state == 'queued' || state == 'released'
            ? k is! String || !_queueKey.hasMatch(k)
            : k != null) ||
        (identity == null
            ? content != null
            : identity is! String ||
                  !_stageHash.hasMatch(identity) ||
                  content is! String ||
                  !_stageHash.hasMatch(content)) ||
        (state == 'released'
            ? proof is! String || !_queueKey.hasMatch(proof) || identity == null
            : proof != null)) {
      throw const FormatException();
    }
    size = n;
    key = k as String?;
    stagedIdentity = identity as String?;
    contentSha256 = content as String?;
    proofId = proof as String?;
    discardable = ready && value['discardable'] == true;
  }

  late final String id, local, name, family, directory, state;
  late final int size;
  late final bool discardable;
  late final String? key, stagedIdentity, contentSha256, proofId;
  bool get ready => state == 'ready';
  bool get uncertain => state == 'uncertain';
  bool get released => state == 'released';
  bool get canCheckCompletion =>
      (state == 'queued' || released) && stagedIdentity != null;
  bool same(_UploadRow other) =>
      id == other.id &&
      local == other.local &&
      name == other.name &&
      family == other.family &&
      directory == other.directory &&
      size == other.size &&
      stagedIdentity == other.stagedIdentity &&
      contentSha256 == other.contentSha256;

  String destination(Map<String, String> spaces) {
    final label = spaces[family];
    final space = family.isEmpty
        ? '个人云'
        : label == null
        ? '家庭云（未确认）'
        : '家庭云（$label）';
    return '$space · /${directory == '.' ? '' : '$directory/'}$name';
  }
}

class _UploadJob {
  _UploadJob(
    this.key,
    this.local,
    this.family,
    this.directory,
    this.state,
    this.done,
    this.size,
    this.file,
    this.stagedIdentity,
    this.contentSha256,
  );
  final String key, local, family, directory, state;
  final int done, size;
  final bool file;
  final String? stagedIdentity, contentSha256;
  bool get candidateForCompletion =>
      file &&
      state == 'done' &&
      stagedIdentity != null &&
      contentSha256 != null;
  String get name => local.split('/').last;
  bool get active => const {'queued', 'running', 'pausing'}.contains(state);

  static List<_UploadJob> snapshot(Object? value) {
    if (value is! List || value.length > 5000) throw const FormatException();
    // Require a complete typed list before accepting any positive receipt.
    _DownloadJob.snapshot(value);
    final result = <_UploadJob>[];
    final keys = <String>{};
    for (final row in value) {
      if (row is! Map ||
          row['Key'] is! String ||
          !keys.add(row['Key'] as String))
        throw const FormatException();
      if (row['Upload'] != true) continue;
      final key = row['Key'] as String;
      final local = row['Local'],
          family = row['Family'],
          directory = row['Path'],
          state = row['State'],
          done = row['Done'],
          size = row['Size'],
          bulk = row['BulkID'];
      if (!_queueKey.hasMatch(key) ||
          local is! String ||
          !local.startsWith('/') ||
          local.contains('\\') ||
          !local.split('/').skip(1).every(_safeDownloadLeaf) ||
          family is! String ||
          directory is! String ||
          !_uploadDirectory(directory) ||
          state is! String ||
          done is! int ||
          size is! int ||
          done < 0 ||
          size < 0 ||
          done > size ||
          (bulk != null && bulk is! String))
        throw const FormatException();
      result.add(
        _UploadJob(
          key,
          local,
          family,
          directory,
          state,
          done,
          size,
          row['Dir'] == false && (bulk == null || bulk == ''),
          safeStageHash(row['StagedIdentity']),
          safeStageHash(row['StagedContentSha256']),
        ),
      );
    }
    return result;
  }

  static String? safeStageHash(Object? value) =>
      value is String && _stageHash.hasMatch(value) ? value : null;

  bool matches(_UploadRow row) =>
      file &&
      local == row.local &&
      name == row.name &&
      family == row.family &&
      directory == row.directory &&
      size == row.size;
}

class _UploadSession {
  const _UploadSession(this.client, this.isCurrent);
  final Core client;
  final bool Function() isCurrent;

  void requireCurrent() {
    if (!isCurrent()) throw '登录状态已变化，没有继续操作。';
  }

  Future<String> account() async {
    requireCurrent();
    final data = await client.call('accounts').timeout(_downloadDeadline);
    requireCurrent();
    if (data is List) {
      final current = data.whereType<Map>().where(
        (row) => row['Current'] == true,
      );
      if (current.length == 1) {
        final id = current.single['ID'];
        if (id is String && _queueKey.hasMatch(id)) return id;
      }
    }
    throw '暂时无法确认当前账号。';
  }

  Future<void> check(String owner) async {
    if (await account() != owner) throw '登录账号已变化，没有继续操作。';
    requireCurrent();
  }

  Future<List<_UploadRow>> rows(String owner) async {
    await check(owner);
    final data = await _uploadChannel
        .invokeListMethod<Object?>('listRecoverableUploads', {'account': owner})
        .timeout(_uploadJournalReadDeadline);
    await check(owner);
    if (data == null) throw const FormatException();
    final found = data.map((row) => _UploadRow(row, owner)).toList();
    if (found.map((r) => r.id).toSet().length != found.length) {
      throw const FormatException();
    }
    return found;
  }

  Future<bool> mark(String owner, _UploadRow row, _UploadJob receipt) async {
    await check(owner);
    return await _uploadChannel.invokeMethod<bool>(
          'markRecoverableUploadQueued',
          {'account': owner, 'id': row.id, 'key': receipt.key},
        ) ==
        true;
  }

  Future<String> familyLabel(String owner, String family) async {
    await check(owner);
    if (family.isEmpty) return '个人云';
    final data = await client.call('families').timeout(_downloadDeadline);
    await check(owner);
    if (data is List) {
      final matching = data.whereType<Map>().where((row) {
        final id = row['familyId'];
        return (id is int || id is String) && '$id' == family;
      });
      if (matching.length == 1) {
        final remark = matching.single['remarkName'];
        return remark is String && remark.trim().isNotEmpty ? remark : family;
      }
    }
    throw '原家庭云当前无法确认，未提交上传。';
  }

  Future<void> discard(String owner, _UploadRow selected) async {
    final fresh = await rows(owner);
    if (!selected.discardable ||
        !fresh.any((r) => r.discardable && r.same(selected))) {
      throw '本机暂存记录已变化，没有删除。';
    }
    await check(owner);
    final result = await _uploadChannel.invokeMethod<bool>(
      'discardRecoverableUpload',
      {'account': owner, 'id': selected.id},
    );
    if (result != true) throw '无法确认本机副本已删除，请刷新核对。';
  }

  Future<bool> submit(String owner, _UploadRow ready) async {
    await check(owner);
    if (!ready.ready) throw '此文件不是待提交状态，不会重复上传。';
    final marked = _UploadRow(
      await _uploadChannel.invokeMethod<Object?>('beginRecoverableUpload', {
        'account': owner,
        'id': ready.id,
      }),
      owner,
    );
    if (!marked.uncertain || !ready.same(marked)) {
      throw '无法确认暂存文件，请到待恢复上传核对。';
    }
    try {
      await check(owner);
      final result = _UploadJob.snapshot(
        await client
            .call(
              'enqueue',
              options: {
                'Tasks': [
                  {
                    'Local': marked.local,
                    'Family': marked.family,
                    'Path': marked.directory,
                    'Upload': true,
                    'Dir': false,
                    'Size': marked.size,
                    if (marked.stagedIdentity != null) ...{
                      'StagedIdentity': marked.stagedIdentity,
                      'StagedContentSha256': marked.contentSha256,
                    },
                  },
                ],
              },
            )
            .timeout(_downloadDeadline),
      );
      final hit = result.where((j) => j.matches(marked));
      if (hit.length != 1) throw const FormatException();
      try {
        return await mark(owner, marked, hit.single);
      } catch (_) {
        return false;
      }
    } catch (_) {
      throw '未能确认上传是否入队。暂存文件已保留，不会自动重传。';
    }
  }

  Future<bool> releaseVerified(String owner, _UploadRow row) async {
    if (!row.canCheckCompletion) return false;
    final key = row.key!,
        identity = row.stagedIdentity!,
        sha = row.contentSha256!;
    await check(owner);
    final options = <String, Object>{
      'Account': owner,
      'Key': key,
      'Size': row.size,
      'StagedIdentity': identity,
      'ContentSha256': sha,
    };
    Future<Object?> call(String op) => client
        .call(
          op,
          family: row.family,
          path: row.directory,
          local: row.local,
          options: options,
        )
        .timeout(_downloadDeadline);

    // Absence, an ordinary done row, and byte counters never authorize an
    // unlink. A native released row already has a durable matching tombstone;
    // its remaining operations are acknowledgments, not deletion.
    final Object? token;
    if (row.released) {
      token = row.proofId;
    } else {
      final proof = await call('androidUploadCompletionProof');
      if (proof is! Map ||
          proof['verified'] != true ||
          proof['contentSha256'] != sha)
        return false;
      token = proof['proofId'];
    }
    if (token is! String || !_queueKey.hasMatch(token)) return false;
    options['ProofId'] = token;
    final nativeArgs = {
      'account': owner,
      'id': row.id,
      'key': key,
      'stagedIdentity': identity,
      'contentSha256': sha,
      'proofId': token,
    };
    await check(owner);
    // Native may read a large copy. Don't time out and issue a concurrent
    // retry while it holds the private storage executor. A recovered already
    // released row only rechecks the tombstone and fences the empty directory.
    final released = await _uploadChannel.invokeMethod<bool>(
      'releaseCompletedRecoverableUpload',
      nativeArgs,
    );
    if (released != true) return false;
    await check(owner);
    final ack = await call('androidUploadCompletionAck');
    if (ack is! Map || ack['acknowledged'] != true) return false;
    await check(owner);
    return await _uploadChannel.invokeMethod<bool>(
          'acknowledgeRecoverableUploadRelease',
          nativeArgs,
        ) ==
        true;
  }

  Future<List<_UploadRow>> inspect(String owner) async {
    var staged = await rows(owner);
    if (staged.any((r) => r.uncertain)) {
      staged = await reconcileUncertain(owner, staged);
    }
    // Bound work per UI refresh. Once there is one positive release, refresh
    // journal state before another independent attempt.
    for (final row in staged.where((r) => r.canCheckCompletion).take(16)) {
      try {
        if (await releaseVerified(owner, row)) {
          staged = await rows(owner);
          break;
        }
      } catch (_) {
        // An old core, failed probe, or state change must leave the source alone.
        break;
      }
    }
    return staged.where((r) => !r.released).toList();
  }

  Future<List<_UploadRow>> reconcileUncertain(
    String owner,
    List<_UploadRow> staged,
  ) async {
    List<_UploadJob> jobs;
    try {
      jobs = _UploadJob.snapshot(
        await client.call('jobs').timeout(_downloadDeadline),
      );
      await check(owner);
    } catch (_) {
      return staged;
    }
    var changed = false;
    for (final row in staged.where((r) => r.uncertain)) {
      final matches = jobs.where((j) => j.matches(row));
      if (matches.length != 1) continue;
      try {
        changed = await mark(owner, row, matches.single) || changed;
      } catch (_) {
        // Failure is not proof the job was absent.
      }
    }
    return changed ? rows(owner) : staged;
  }
}

Future<bool> _confirmUpload(BuildContext context, String location) async =>
    await showDialog<bool>(
      context: context,
      builder: (ctx) => AlertDialog(
        title: const Text('确认上传'),
        content: Text(location),
        actions: [
          TextButton(
            onPressed: () => Navigator.pop(ctx, false),
            child: const Text('稍后'),
          ),
          FilledButton(
            onPressed: () => Navigator.pop(ctx, true),
            child: const Text('上传'),
          ),
        ],
      ),
    ) ==
    true;

Future<bool> _confirmDiscard(BuildContext context, String name) async =>
    await showDialog<bool>(
      context: context,
      builder: (ctx) => AlertDialog(
        title: const Text('删除本机暂存副本？'),
        content: Text('只删除应用内的“$name”暂存副本，不影响原文件或云端文件。'),
        actions: [
          TextButton(
            onPressed: () => Navigator.pop(ctx, false),
            child: const Text('取消'),
          ),
          FilledButton(
            onPressed: () => Navigator.pop(ctx, true),
            child: const Text('删除本机副本'),
          ),
        ],
      ),
    ) ==
    true;

extension _BrowserUploads on _BrowserState {
  _UploadSession uploadSession(Core client) => _UploadSession(
    client,
    () => mounted && signed && identical(core, client),
  );

  Future<void> pickUpload() async {
    final client = core;
    if (busy || !signed || client == null) return;
    final session = uploadSession(client);
    final selectedFamily = family, directory = path;
    final labels = Map<String, String>.of(spaces);
    var accepted = false;
    await run(() async {
      final owner = await session.account();
      if (!_uploadDirectory(directory) ||
          !session.isCurrent() ||
          family != selectedFamily ||
          path != directory)
        return;
      final Object? data;
      try {
        data = await _uploadChannel.invokeMethod<Object?>(
          'pickRecoverableUpload',
          {'account': owner, 'family': selectedFamily, 'directory': directory},
        );
      } on PlatformException catch (e) {
        // Never display platform messages/details, even for known codes.
        throw switch (e.code) {
          'upload_metadata' => '无法读取所选文件的信息，请重新选择。',
          'upload_size' => '文件大小不符或超出本地上传限制。',
          'upload_space' => '本地空间不足，或无法检查可用空间。',
          'upload_storage' => '无法打开应用的本地上传存储。',
          'upload_copy' => '无法把所选文件复制到应用内。',
          'upload_sync' => '无法保存本地上传副本，请先到待恢复上传核对。',
          'upload_publish' => '无法登记本地上传副本，请先到待恢复上传核对。',
          _ => '无法选取上传文件，请重试。',
        };
      }
      if (data == null) return;
      await session.check(owner);
      final row = _UploadRow(data, owner);
      if (!row.ready ||
          row.family != selectedFamily ||
          row.directory != directory ||
          family != selectedFamily ||
          path != directory) {
        throw '上传位置无法确认，请到待恢复上传核对。';
      }
      if (!mounted) return;
      if (row.family.isNotEmpty && !labels.containsKey(row.family)) {
        throw '原家庭云当前无法确认，未提交上传。';
      }
      if (!await _confirmUpload(context, row.destination(labels))) return;
      if (!session.isCurrent() || family != selectedFamily || path != directory)
        return;
      final written = await session.submit(owner, row);
      accepted = true;
      if (mounted && session.isCurrent() && !written) {
        ScaffoldMessenger.of(
          context,
        ).showSnackBar(const SnackBar(content: Text('已入队；待恢复记录可能暂未更新。')));
      }
    });
    if (accepted && session.isCurrent()) await showDownloads();
  }
}

class _UploadRecoveryPage extends StatefulWidget {
  const _UploadRecoveryPage(this.session, this.spaces);
  final _UploadSession session;
  final Map<String, String> spaces;
  @override
  State<_UploadRecoveryPage> createState() => _UploadRecoveryState();
}

class _UploadRecoveryState extends State<_UploadRecoveryPage> {
  String? owner, notice;
  List<_UploadRow> entries = [];
  bool busy = false;

  @override
  void initState() {
    super.initState();
    refresh();
  }

  Future<void> refresh([_UploadRow? selected, bool discard = false]) async {
    if (busy || !widget.session.isCurrent()) return;
    setState(() {
      busy = true;
      notice = null;
    });
    try {
      final account = owner ??= await widget.session.account();
      if (!mounted) return;
      if (selected != null && selected.ready) {
        try {
          if (discard && selected.discardable) {
            if (await _confirmDiscard(context, selected.name) && mounted) {
              await widget.session.discard(account, selected);
              notice = '已删除本机暂存副本';
            }
          } else if (!discard) {
            final label = await widget.session.familyLabel(
              account,
              selected.family,
            );
            if (!mounted) return;
            final location = selected.destination({selected.family: label});
            if (await _confirmUpload(context, location) && mounted) {
              if (await widget.session.familyLabel(account, selected.family) !=
                  label) {
                throw '家庭云显示名称已变化，请重新确认。';
              }
              final written = await widget.session.submit(account, selected);
              notice = written ? '已加入传输队列' : '已入队；待恢复记录可能暂未更新。';
            }
          }
        } catch (e) {
          notice = e is String ? e : '无法确认状态，请刷新核对。';
        }
      }
      if (!mounted) return;
      final current = await widget.session.inspect(account);
      if (mounted && widget.session.isCurrent()) entries = current;
    } catch (_) {
      if (mounted) {
        entries = [];
        notice = '暂时无法读取待恢复上传。';
      }
    } finally {
      if (mounted) setState(() => busy = false);
    }
  }

  @override
  Widget build(BuildContext context) => PopScope(
    canPop: !busy,
    child: Scaffold(
      appBar: AppBar(
        title: const Text('待恢复上传'),
        actions: [
          IconButton(
            tooltip: '刷新待恢复上传',
            onPressed: busy ? null : refresh,
            icon: const Icon(Icons.refresh),
          ),
        ],
      ),
      body: SafeArea(
        child: ListView(
          padding: const EdgeInsets.all(12),
          children: [
            if (busy) const LinearProgressIndicator(),
            if (notice != null) ListTile(title: Text(notice!)),
            if (!busy && entries.isEmpty && notice == null)
              const WingDriveEmpty(
                label: '暂无待恢复上传',
                icon: Icons.cloud_upload_outlined,
              ),
            for (final row in entries)
              Padding(
                padding: const EdgeInsets.only(bottom: 8),
                child: WingDrivePanel(
                  child: Column(
                    crossAxisAlignment: CrossAxisAlignment.start,
                    children: [
                      Text(
                        row.name,
                        maxLines: 2,
                        overflow: TextOverflow.ellipsis,
                      ),
                      Text(
                        row.destination(widget.spaces),
                        maxLines: 2,
                        overflow: TextOverflow.ellipsis,
                      ),
                      Text(
                        row.ready
                            ? '尚未入队'
                            : row.uncertain
                            ? '回执待确认。暂存文件已保留，不会自动重传。'
                            : '已加入传输队列',
                      ),
                      if (row.ready)
                        Wrap(
                          children: [
                            TextButton(
                              onPressed: busy ? null : () => refresh(row),
                              child: const Text('继续上传'),
                            ),
                            if (row.discardable)
                              TextButton(
                                onPressed: busy
                                    ? null
                                    : () => refresh(row, true),
                                child: const Text('删除本机暂存'),
                              ),
                          ],
                        ),
                    ],
                  ),
                ),
              ),
          ],
        ),
      ),
    ),
  );
}
