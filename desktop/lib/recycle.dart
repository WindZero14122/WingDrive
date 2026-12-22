part of 'main.dart';

extension Recycle on _DriveState {
  Future<void> openRecycle() async {
    if (!await authorizeWeb() || !mounted) return;
    var changed = false;
    await showDialog<void>(
      context: context,
      barrierDismissible: false,
      builder: (_) => _Recycle(client: core!, onChange: () => changed = true),
    );
    if (mounted && changed) {
      quota.remove('');
      if (family.isEmpty) await load('', path);
    }
  }
}

class _Recycle extends StatefulWidget {
  const _Recycle({required this.client, required this.onChange});
  final Core client;
  final VoidCallback onChange;
  @override
  State<_Recycle> createState() => _RecycleState();
}

class _RecycleState extends State<_Recycle> {
  int page = 1, total = 0;
  bool busy = true, more = false;
  List items = [];
  String? error, notice;
  @override
  void initState() {
    super.initState();
    refresh(1);
  }

  Future<void> refresh(int next, {String? success}) async {
    setState(() {
      busy = true;
      error = null;
      notice = success;
    });
    try {
      final data = await widget.client.call('recycle', options: {'page': next});
      if (!mounted) return;
      if (next > 1 && (data['Items'] as List).isEmpty) {
        await refresh(1, success: success);
        return;
      }
      page = next;
      total = data['Total'];
      items = data['Items'];
      more = data['More'];
    } catch (e) {
      error = portalMessage(e, '无法读取回收站');
    }
    if (mounted) setState(() => busy = false);
  }

  Future<void> change(Map e, bool purge) async {
    final action = purge ? '彻底删除' : '还原';
    final ok = await showDialog<bool>(
      context: context,
      builder: (ctx) => AlertDialog(
        title: Text('$action${e['Dir'] ? '文件夹' : '文件'}？'),
        scrollable: true,
        content: Text(
          '${e['Name']}\n${e['Path']}\n\n${purge ? '此操作无法撤销。${e['Dir'] ? '文件夹中的内容也将永久删除。' : ''}' : '将还原到个人云原位置。'}',
        ),
        actions: [
          TextButton(
            autofocus: true,
            onPressed: () => Navigator.pop(ctx, false),
            child: const Text('取消'),
          ),
          FilledButton(
            style: purge
                ? FilledButton.styleFrom(
                    backgroundColor: Theme.of(ctx).colorScheme.error,
                  )
                : null,
            onPressed: () => Navigator.pop(ctx, true),
            child: Text('确认$action'),
          ),
        ],
      ),
    );
    if (!mounted || ok != true) return;
    setState(() {
      busy = true;
      notice = null;
    });
    try {
      await widget.client.call(
        purge ? 'purgeItem' : 'restoreItem',
        options: {'ID': e['ID'], if (purge) 'confirmPurge': true},
      );
      widget.onChange();
      if (mounted) await refresh(page, success: '已$action：${e['Name']}');
    } catch (ex) {
      if (mounted)
        setState(() {
          busy = false;
          error = portalMessage(ex, '未能确认操作结果，请刷新');
        });
    }
  }

  @override
  Widget build(BuildContext context) => PopScope(
    canPop: !busy,
    child: Dialog(
      insetPadding: const EdgeInsets.all(18),
      child: SizedBox(
        width: 740,
        height: 550,
        child: Column(
          children: [
            Padding(
              padding: const EdgeInsets.only(
                left: 18,
                right: 6,
                top: 6,
                bottom: 6,
              ),
              child: Row(
                children: [
                  Expanded(
                    child: Text(
                      '个人云回收站',
                      style: Theme.of(context).textTheme.titleMedium,
                    ),
                  ),
                  IconButton(
                    tooltip: '刷新回收站',
                    onPressed: busy ? null : () => refresh(page),
                    icon: const Icon(Icons.refresh),
                  ),
                  IconButton(
                    tooltip: '关闭回收站',
                    onPressed: busy ? null : () => Navigator.pop(context),
                    icon: const Icon(Icons.close),
                  ),
                ],
              ),
            ),
            const Divider(height: 1),
            if (notice != null)
              Padding(
                padding: const EdgeInsets.all(8),
                child: Text(
                  notice!,
                  maxLines: 1,
                  overflow: TextOverflow.ellipsis,
                ),
              ),
            Expanded(
              child: busy
                  ? const Center(child: CircularProgressIndicator())
                  : error != null
                  ? Center(
                      child: Padding(
                        padding: const EdgeInsets.all(16),
                        child: SingleChildScrollView(
                          child: Column(
                            mainAxisSize: MainAxisSize.min,
                            children: [
                              Text(error!),
                              const _OfficialCloudFallback(),
                            ],
                          ),
                        ),
                      ),
                    )
                  : items.isEmpty
                  ? const Center(child: Text('回收站为空'))
                  : ListView.builder(
                      itemCount: items.length,
                      itemBuilder: (ctx, i) {
                        final e = items[i];
                        return ListTile(
                          leading: Icon(
                            e['Dir']
                                ? Icons.folder_outlined
                                : Icons.insert_drive_file_outlined,
                          ),
                          title: Tooltip(
                            message: e['Name'],
                            child: Text(
                              e['Name'],
                              maxLines: 1,
                              overflow: TextOverflow.ellipsis,
                            ),
                          ),
                          subtitle: Text(
                            '${e['Path']}\n${e['Modified']}',
                            maxLines: 2,
                            overflow: TextOverflow.ellipsis,
                          ),
                          isThreeLine: true,
                          trailing: e['Known']
                              ? Row(
                                  mainAxisSize: MainAxisSize.min,
                                  children: [
                                    IconButton(
                                      tooltip: '还原',
                                      icon: const Icon(Icons.restore),
                                      onPressed: () => change(e, false),
                                    ),
                                    IconButton(
                                      tooltip: '彻底删除',
                                      icon: const Icon(
                                        Icons.delete_forever_outlined,
                                      ),
                                      onPressed: () => change(e, true),
                                    ),
                                  ],
                                )
                              : const Tooltip(
                                  message: '无法确认项目类型',
                                  child: Icon(Icons.info_outline),
                                ),
                        );
                      },
                    ),
            ),
            const Divider(height: 1),
            Row(
              mainAxisAlignment: MainAxisAlignment.center,
              children: [
                IconButton(
                  tooltip: '上一页',
                  onPressed: busy || page == 1 ? null : () => refresh(page - 1),
                  icon: const Icon(Icons.chevron_left),
                ),
                Text('第 $page 页 · 共 $total 项'),
                IconButton(
                  tooltip: '下一页',
                  onPressed: busy || !more ? null : () => refresh(page + 1),
                  icon: const Icon(Icons.chevron_right),
                ),
              ],
            ),
          ],
        ),
      ),
    ),
  );
}
