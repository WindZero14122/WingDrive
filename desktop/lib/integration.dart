part of 'main.dart';

const _system = MethodChannel('wingdrive/integration');

bool validUploadPath(String path) =>
    RegExp(r'^[a-zA-Z]:\\').hasMatch(path) &&
    path
        .substring(3)
        .split('\\')
        .every(
          (part) =>
              part.isNotEmpty &&
              !RegExp(
                r'[<>:"/|?*\x00-\x1f\u202a-\u202e\u2066-\u2069]|[. ]$',
              ).hasMatch(part),
        );

extension WindowsIntegration on _DriveState {
  Future<void> disconnectDrive() async {
    await core!.call('unmount');
    if (!mounted) return;
    update(() => disk = null);
    if (widget.native) await windowManager.setPreventClose(jobs.any(activeJob));
  }

  Future<void> diskSettings() async {
    final current = disk;
    final letters = current == null
        ? (await core!.call('letters') as List).cast<String>()
        : <String>[current['Letter']];
    if (!mounted) return;
    if (letters.isEmpty) throw '没有可用的盘符';
    var letter = letters.first;
    final String space = current?['Family'] ?? family,
        folder = current?['Path'] ?? path;
    final confirmed = await showDialog<bool>(
      context: context,
      builder: (ctx) => AlertDialog(
        scrollable: true,
        title: Text(current == null ? '挂载当前文件夹' : '只读磁盘 $letter:'),
        content: SizedBox(
          width: 380,
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.start,
            mainAxisSize: MainAxisSize.min,
            children: [
              Text(accountName(accounts.first)),
              SelectableText(
                '${spaces[space] ?? '家庭云'}:/${folder == '.' ? '' : folder}',
              ),
              const SizedBox(height: 16),
              if (current == null)
                DropdownButtonFormField<String>(
                  initialValue: letter,
                  decoration: const InputDecoration(labelText: '盘符'),
                  items: [
                    for (final l in letters)
                      DropdownMenuItem(value: l, child: Text('$l:')),
                  ],
                  onChanged: (v) => letter = v!,
                ),
              const SizedBox(height: 12),
              Text(
                current == null
                    ? '当前目录将作为只读网络驱动器显示在资源管理器中。本机程序可读取其中的文件，退出客户端时自动断开。'
                    : '断开前请关闭正在使用此盘的文件。切换账号前需要先断开。',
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
            onPressed: () => Navigator.pop(ctx, true),
            child: Text(current == null ? '只读挂载' : '断开磁盘'),
          ),
        ],
      ),
    );
    if (confirmed != true || !mounted) return;
    if (current != null) {
      await disconnectDrive();
      return;
    }
    final mapped =
        await core!.call(
              'mount',
              family: space,
              path: folder,
              options: {'ID': letter},
            )
            as Map;
    if (!mounted) return;
    update(() => disk = mapped);
    if (widget.native) await windowManager.setPreventClose(true);
    if (mounted) notice('已挂载到 $letter:');
  }

  Future<void> checkUpload() async {
    bool ready() =>
        mounted &&
        signed &&
        !busy &&
        !closing &&
        accounts.isNotEmpty &&
        ModalRoute.of(context)?.isCurrent == true;
    if (readingUpload || (!widget.native && requestedUpload == null)) return;
    readingUpload = true;
    try {
      if (!ready()) return;
      requestedUpload ??= await _system.invokeMethod<String>('next');
      final local = requestedUpload;
      if (local == null || !ready()) return;
      requestedUpload = null;
      if (!validUploadPath(local)) {
        notice('请选择本地磁盘上的文件或文件夹');
        return;
      }
      final owner = core;
      final dest = await destination('upload', [
        {'Local': local},
      ]);
      if (dest == null || !mounted || core != owner) return;
      await run('正在读取上传文件', () async {
        final type = await FileSystemEntity.type(local, followLinks: false);
        if (type != FileSystemEntityType.file &&
            type != FileSystemEntityType.directory)
          throw '源文件不存在或是链接';
        if (mounted)
          await enqueue([
            {
              'Upload': true,
              'Dir': type == FileSystemEntityType.directory,
              'Local': local,
              'Family': dest.$1,
              'Path': dest.$2,
            },
          ]);
      });
    } on PlatformException {
      if (mounted) notice('读取右键上传请求失败');
    } finally {
      readingUpload = false;
    }
  }

  Future<void> windowsSettings() async {
    final info = await core!.call('updateInfo') as Map;
    const labels = {'menu': '资源管理器右键上传', 'startup': '登录 Windows 时启动'};
    final states = {
      for (final key in labels.keys) key: await _system.invokeMethod<int>(key),
    };
    if (!mounted) return;
    String? saving;
    String? preferenceError;
    await showDialog<void>(
      context: context,
      builder: (ctx) => StatefulBuilder(
        builder: (ctx, redraw) => AlertDialog(
          title: const Text('Windows 设置'),
          scrollable: true,
          content: SizedBox(
            width: 360,
            child: Column(
              mainAxisSize: MainAxisSize.min,
              children: [
                for (final item in labels.entries)
                  SwitchListTile(
                    contentPadding: EdgeInsets.zero,
                    title: Text(item.value),
                    value: states[item.key] == 1,
                    subtitle: states[item.key] == -1
                        ? const Text('已有其他版本占用或无法访问该设置')
                        : null,
                    onChanged: saving != null || states[item.key] == -1
                        ? null
                        : (enabled) async {
                            redraw(() => saving = item.key);
                            try {
                              states[item.key] = await _system
                                  .invokeMethod<int>(item.key, enabled);
                            } on PlatformException {
                              states[item.key] = -1;
                            } finally {
                              if (ctx.mounted) redraw(() => saving = null);
                            }
                          },
                  ),
                const Text('仅对当前 Windows 用户生效。移动或删除程序前，请先关闭这两项。'),
                const Divider(),
                for (final isNotice in [true, false])
                  SwitchListTile(
                    contentPadding: EdgeInsets.zero,
                    title: Text(isNotice ? '后台传输通知' : '记住文件视图'),
                    subtitle: Text(
                      isNotice ? '最小化或收起到托盘时，提醒完成和异常' : '保留列表或网格、排序和大小列宽',
                    ),
                    value: isNotice ? notifications : rememberView,
                    onChanged: widget.preferences == null
                        ? null
                        : (value) => redraw(() {
                            final old = isNotice ? notifications : rememberView;
                            if (isNotice) {
                              notifications = value;
                            } else {
                              rememberView = value;
                            }
                            preferenceError = null;
                            if (!savePreferences()) {
                              if (isNotice) {
                                notifications = old;
                              } else {
                                rememberView = old;
                              }
                              preferenceError = '保存失败，请检查本机存储权限';
                            }
                          }),
                  ),
                if (preferenceError != null)
                  Text(
                    preferenceError!,
                    style: TextStyle(color: Theme.of(ctx).colorScheme.error),
                  ),
                const Divider(),
                ListTile(
                  contentPadding: EdgeInsets.zero,
                  leading: const Icon(Icons.system_update_alt),
                  title: const Text('检查更新'),
                  subtitle: Text('WingDrive ${info['Version']}'),
                  enabled: saving == null && info['Enabled'] == true,
                  onTap: () => showDialog<void>(
                    context: ctx,
                    barrierDismissible: false,
                    builder: (_) => UpdateDialog(
                      core: core!,
                      info: info,
                      pick: widget.pickDirectory,
                    ),
                  ),
                ),
              ],
            ),
          ),
          actions: [
            TextButton(
              onPressed: saving == null ? () => Navigator.pop(ctx) : null,
              child: const Text('关闭'),
            ),
          ],
        ),
      ),
    );
  }
}
