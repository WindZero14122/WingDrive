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
    const labels = {'menu': '资源管理器右键上传', 'startup': '登录 Windows 时启动'};
    final states = {
      for (final key in labels.keys) key: await _system.invokeMethod<int>(key),
    };
    if (!mounted) return;
    String? saving;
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
