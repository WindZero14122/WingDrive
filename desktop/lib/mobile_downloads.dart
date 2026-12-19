part of 'mobile.dart';

const mobileDownloadDocuments = MethodChannel('wingdrive/documents');
const _downloadDeadline = Duration(seconds: 25);
final _slotPattern = RegExp(
  r'^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$',
);

bool _safeDownloadLeaf(String name) =>
    name.isNotEmpty &&
    name != '.' &&
    name != '..' &&
    !name.contains(RegExp(r'[/\\\x00-\x1f\x7f]')) &&
    utf8.encode(name).length <= 255;

bool _ownsDownloadPath(String candidate) {
  if (!candidate.startsWith('/') || candidate.contains('\\')) return false;
  final pieces = candidate.split('/');
  return pieces.length >= 4 &&
      !pieces.skip(1).any((p) => p.isEmpty || p == '.' || p == '..') &&
      pieces[pieces.length - 3] == 'transfers' &&
      _slotPattern.hasMatch(pieces[pieces.length - 2]) &&
      _safeDownloadLeaf(pieces.last);
}

class _DownloadJob {
  const _DownloadJob(
    this.key,
    this.local,
    this.path,
    this.family,
    this.id,
    this.state,
    this.size,
    this.done,
  );
  static _DownloadJob? read(Object? item) {
    if (item is! Map || item['Upload'] != false) return null;
    final key = item['Key'],
        local = item['Local'],
        path = item['Path'],
        family = item['Family'],
        id = item['ID'],
        state = item['State'],
        size = item['Size'],
        done = item['Done'];
    if (key is! String ||
        key.isEmpty ||
        local is! String ||
        !_ownsDownloadPath(local) ||
        path is! String ||
        path.isEmpty ||
        family is! String ||
        id is! String ||
        id.isEmpty ||
        state is! String ||
        size is! int ||
        size < 0 ||
        done is! int ||
        done < 0 ||
        done > size)
      return null;
    return _DownloadJob(key, local, path, family, id, state, size, done);
  }

  static List<_DownloadJob> snapshot(Object? value) {
    if (value is! List || value.length > 5000) throw const FormatException();
    final jobs = <_DownloadJob>[];
    final keys = <String>{};
    for (final item in value) {
      if (item is! Map || item['Upload'] is! bool)
        throw const FormatException();
      if (item['Upload'] == true) continue;
      final job = read(item);
      if (job == null || !keys.add(job.key)) throw const FormatException();
      jobs.add(job);
    }
    return jobs;
  }

  final String key, local, path, family, id, state;
  final int size, done;
  bool get complete => state == 'done' && done == size;
  bool get active =>
      state == 'queued' || state == 'running' || state == 'pausing';
  String get name => local.split('/').last;
}

extension _BrowserDownloads on _BrowserState {
  Future<void> showDownloads() async {
    final client = core;
    if (busy || !signed || client == null) return;
    await run(() async {
      await Navigator.of(context).push<void>(
        MaterialPageRoute(
          builder: (_) => _DownloadsPage(
            client: client,
            spaces: Map.of(spaces),
            isCurrent: () => mounted && signed && identical(core, client),
          ),
        ),
      );
    });
  }

  Future<void> requestDownload(Map item) async {
    final client = core;
    if (busy || !signed || client == null || !entries.contains(item)) return;
    final name = item['Name'], id = item['ID'], size = item['Size'];
    final directory = path, selectedFamily = family;
    if (item['Dir'] != false ||
        name is! String ||
        !_safeDownloadLeaf(name) ||
        id is! String ||
        id.isEmpty ||
        size is! int ||
        size < 0 ||
        (directory != '.' && !directory.split('/').every(_safeDownloadLeaf))) {
      await run(() async => throw '此文件的信息不完整，无法下载');
      return;
    }
    final remote = directory == '.' ? name : '$directory/$name';
    bool current() =>
        mounted &&
        signed &&
        identical(core, client) &&
        family == selectedFamily &&
        path == directory;
    final target = (selectedFamily, remote, id);
    var accepted = false;
    await run(() async {
      if (unconfirmedDownloads.contains(target)) {
        throw '先前的下载还未确认，本次会话不会重复提交。请到传输中心核对。';
      }
      List<_DownloadJob> existing;
      try {
        existing = _DownloadJob.snapshot(
          await client.call('jobs').timeout(_downloadDeadline),
        );
      } catch (_) {
        throw '暂时无法确认下载记录，请到传输中心刷新';
      }
      if (!current()) return;
      if (existing.any(
        (j) =>
            j.family == selectedFamily &&
            j.path == remote &&
            j.id == id &&
            j.active,
      )) {
        throw '此文件已在下载队列中，请到传输中心查看。';
      }

      final local = await mobileDownloadDocuments
          .invokeMethod<String>('reserve', name)
          .timeout(_downloadDeadline);
      if (!current()) return;
      if (local == null ||
          !_ownsDownloadPath(local) ||
          local.split('/').last != name) {
        throw '无法准备下载位置，请重试';
      }
      unconfirmedDownloads.add(target);
      try {
        final result = await client
            .call(
              'enqueue',
              options: {
                'Tasks': [
                  {
                    'Local': local,
                    'Family': selectedFamily,
                    'Upload': false,
                    'Path': remote,
                    'ID': id,
                    'Size': size,
                  },
                ],
              },
            )
            .timeout(_downloadDeadline);
        accepted =
            _DownloadJob.snapshot(result)
                .where(
                  (j) =>
                      j.local == local &&
                      j.path == remote &&
                      j.family == selectedFamily &&
                      j.id == id &&
                      j.size == size,
                )
                .length ==
            1;
      } catch (_) {
        throw '未收到下载确认，请先到传输中心核对，不要重复提交。';
      }
      if (!accepted) throw '未收到下载确认，请先到传输中心核对，不要重复提交。';
      if (current()) unconfirmedDownloads.remove(target);
    });
    if (accepted && current()) await showDownloads();
  }
}

class _DownloadsPage extends StatefulWidget {
  const _DownloadsPage({
    required this.client,
    required this.isCurrent,
    required this.spaces,
  });
  final Core client;
  final bool Function() isCurrent;
  final Map<String, String> spaces;
  @override
  State<_DownloadsPage> createState() => _DownloadsPageState();
}

class _DownloadsPageState extends State<_DownloadsPage> {
  List<_DownloadJob> jobs = [];
  List<_UploadJob> uploads = [];
  bool uploadReadFailed = false;
  bool busy = false, checkingLocalCopy = false;
  final checkedCompletedCopies = <String>{};
  String? notice;
  Timer? poll;
  final speed = MobileTransferSpeed();
  final elapsed = Stopwatch()..start();
  @override
  void initState() {
    super.initState();
    refresh();
  }

  @override
  void dispose() {
    poll?.cancel();
    super.dispose();
  }

  void _nextPoll() {
    poll?.cancel();
    if (mounted &&
        widget.isCurrent() &&
        (jobs.any((j) => j.active) || uploads.any((j) => j.active))) {
      poll = Timer(const Duration(seconds: 3), refresh);
    }
  }

  Future<void> refresh() async {
    if (busy || !widget.isCurrent()) return;
    poll?.cancel();
    setState(() {
      busy = true;
      notice = null;
    });
    try {
      final snapshot = await widget.client
          .call('jobs', options: const {'Delta': true, 'Cursor': ''})
          .timeout(_downloadDeadline);
      if (!mounted || !widget.isCurrent()) return;
      // Empty cursor requests Full together with account-wide body counters.
      // Legacy cores can still supply the old list without counters.
      final rows = snapshot is Map ? snapshot['Full'] : snapshot;
      jobs = _DownloadJob.snapshot(rows);
      try {
        uploads = _UploadJob.snapshot(rows);
        uploadReadFailed = false;
      } catch (_) {
        uploads = [];
        uploadReadFailed = true;
      }
      speed.record(
        snapshot,
        elapsed.elapsedMilliseconds,
        uploading: !uploadReadFailed && uploads.any((j) => j.active),
        downloading: jobs.any((j) => j.active),
      );
      await releaseVisibleCompletedCopy();
    } catch (_) {
      speed.reset();
      if (mounted && widget.isCurrent()) notice = '暂时无法读取下载记录，请刷新';
    } finally {
      if (mounted) setState(() => busy = false);
      // Retry only safe reads, and only after a successful active snapshot.
      if (notice == null) _nextPoll();
    }
  }

  Future<void> releaseVisibleCompletedCopy() async {
    final candidates = uploads
        .where(
          (job) =>
              job.candidateForCompletion &&
              !checkedCompletedCopies.contains(job.key),
        )
        .toList();
    if (candidates.isEmpty || !mounted || !widget.isCurrent()) return;

    final session = _UploadSession(
      widget.client,
      () => mounted && widget.isCurrent(),
    );
    try {
      final owner = await session.account();
      final staged = await session.rows(owner);
      for (final job in candidates) {
        final exact = staged.where(
          (row) =>
              row.canCheckCompletion &&
              row.key == job.key &&
              job.matches(row) &&
              row.stagedIdentity == job.stagedIdentity &&
              row.contentSha256 == job.contentSha256,
        );
        if (exact.length != 1 || !session.isCurrent()) continue;
        // Bound potentially large hash I/O to one exact copy per refresh.
        checkedCompletedCopies.add(job.key);
        setState(() => checkingLocalCopy = true);
        await session.releaseVerified(owner, exact.single);
        break;
      }
    } catch (_) {
      // Ordinary queue display is independent of cleanup. A failed or
      // unsupported attestation deliberately leaves the private copy alone.
    } finally {
      if (mounted && checkingLocalCopy)
        setState(() => checkingLocalCopy = false);
    }
  }

  Future<void> showRecovery() async {
    if (busy || !widget.isCurrent()) return;
    poll?.cancel();
    await Navigator.of(context).push<void>(
      MaterialPageRoute(
        builder: (_) => _UploadRecoveryPage(
          _UploadSession(widget.client, () => mounted && widget.isCurrent()),
          widget.spaces,
        ),
      ),
    );
    if (mounted && widget.isCurrent()) await refresh();
  }

  Future<void> save(_DownloadJob item) async {
    if (busy || !widget.isCurrent() || !item.complete || !jobs.contains(item))
      return;
    poll?.cancel();
    setState(() {
      busy = true;
      notice = null;
    });
    try {
      final fresh = _DownloadJob.snapshot(
        await widget.client.call('jobs').timeout(_downloadDeadline),
      );
      if (!mounted || !widget.isCurrent()) return;
      jobs = fresh;
      if (!fresh.any(
        (j) =>
            j.key == item.key &&
            j.local == item.local &&
            j.family == item.family &&
            j.id == item.id &&
            j.path == item.path &&
            j.size == item.size &&
            j.complete,
      )) {
        notice = '下载记录已变化，请刷新后再保存';
        return;
      }
      // Let the system document picker stay open until the user acts. The
      // copy remains even if saving fails or the user cancels.
      final saved = await mobileDownloadDocuments.invokeMethod<bool>('save', {
        'path': item.local,
        'expectedSize': item.size,
      });
      if (mounted && widget.isCurrent() && saved == true) notice = '已保存到所选位置';
    } catch (_) {
      if (mounted) notice = '保存失败，应用内的下载副本仍保留';
    } finally {
      if (mounted) setState(() => busy = false);
      _nextPoll();
    }
  }

  @override
  Widget build(BuildContext context) => Scaffold(
    appBar: AppBar(
      title: const Text('传输中心'),
      actions: [
        IconButton(
          tooltip: '待恢复上传',
          onPressed: busy ? null : showRecovery,
          icon: const Icon(Icons.history),
        ),
        IconButton(
          tooltip: '刷新下载',
          onPressed: busy ? null : refresh,
          icon: const Icon(Icons.refresh),
        ),
      ],
    ),
    body: SafeArea(
      child: ListView(
        children: [
          if (widget.isCurrent())
            ListTile(
              title: Text('上传 ${speed.uploadLabel}'),
              subtitle: Text('下载 ${speed.downloadLabel}'),
            ),
          if (busy) const LinearProgressIndicator(),
          if (checkingLocalCopy)
            const ListTile(title: Text('正在核对已完成上传的本机暂存副本')),
          if (notice != null) ListTile(title: Text(notice!)),
          if (uploadReadFailed) const ListTile(title: Text('暂时无法读取上传记录')),
          if (jobs.isEmpty &&
              uploads.isEmpty &&
              !busy &&
              notice == null &&
              !uploadReadFailed)
            const WingDriveEmpty(label: '暂无下载', icon: Icons.download_outlined),
          for (final job in uploads.reversed)
            Padding(
              key: ValueKey('upload:${job.key}'),
              padding: const EdgeInsets.symmetric(horizontal: 12, vertical: 4),
              child: WingDrivePanel(
                padding: EdgeInsets.zero,
                child: ListTile(
                  leading: Icon(
                    Icons.upload_file_outlined,
                    color: job.state == 'failed'
                        ? Theme.of(context).colorScheme.error
                        : Theme.of(context).colorScheme.primary,
                  ),
                  title: Text(
                    job.name,
                    maxLines: 2,
                    overflow: TextOverflow.ellipsis,
                  ),
                  subtitle: Text(
                    '上传 · ${jobLabels[job.state] ?? '等待确认'} · ${job.done} / ${job.size} B',
                  ),
                ),
              ),
            ),
          for (final job in jobs.reversed)
            Padding(
              key: ValueKey(job.key),
              padding: const EdgeInsets.symmetric(horizontal: 12, vertical: 4),
              child: WingDrivePanel(
                padding: EdgeInsets.zero,
                child: ListTile(
                  leading: Icon(
                    Icons.download_outlined,
                    color: job.state == 'failed'
                        ? Theme.of(context).colorScheme.error
                        : Theme.of(context).colorScheme.primary,
                  ),
                  title: Text(
                    job.name,
                    maxLines: 2,
                    overflow: TextOverflow.ellipsis,
                  ),
                  subtitle: Text(
                    '${_label(job)} · ${job.done} / ${job.size} B',
                  ),
                  trailing: job.complete
                      ? IconButton(
                          tooltip: '另存到设备',
                          onPressed: busy ? null : () => save(job),
                          icon: const Icon(Icons.save_alt),
                        )
                      : null,
                ),
              ),
            ),
        ],
      ),
    ),
  );

  String _label(_DownloadJob j) => switch (j.state) {
    'done' when j.complete => '已完成',
    'failed' => '下载失败',
    'paused' => '已暂停',
    'queued' => '正在排队',
    'running' => '下载中',
    'pausing' => '正在暂停',
    _ => '等待确认',
  };
}
