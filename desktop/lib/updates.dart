part of 'main.dart';

class UpdateDialog extends StatefulWidget {
  const UpdateDialog({
    super.key,
    required this.core,
    required this.info,
    required this.pick,
  });
  final Core core;
  final Map info;
  final Future<String?> Function({String? confirmButtonText}) pick;
  @override
  State<UpdateDialog> createState() => _UpdateDialogState();
}

class _UpdateDialogState extends State<UpdateDialog> {
  Map? plan;
  String? progress, error, saved;
  bool cancelling = false;

  Future<void> request({bool online = false, String? name}) async {
    setState(() {
      saved = error = null;
      if (name == null) plan = null;
      progress = '正在选择文件夹';
    });
    try {
      final dir = online
          ? null
          : await widget.pick(
              confirmButtonText: name == null ? '选择更新包所在目录' : '保存到此文件夹',
            );
      if (!mounted || (!online && dir == null)) return;
      setState(() => progress = name == null ? '正在核验更新清单' : '正在保存并校验更新包');
      if (name == null) {
        plan = await widget.core.call('checkUpdate', local: dir) as Map;
      } else {
        saved =
            await widget.core.call(
                  'saveUpdate',
                  local: dir,
                  options: {'ID': name},
                )
                as String;
      }
    } catch (e) {
      if (!cancelling) error = e.toString();
    } finally {
      if (mounted)
        setState(() {
          progress = null;
          cancelling = false;
        });
    }
  }

  @override
  Widget build(BuildContext context) {
    final files = plan?['Files'] as List?;
    final busy = progress != null;
    return PopScope(
      canPop: !busy,
      child: AlertDialog(
        scrollable: true,
        title: const Text('检查更新'),
        content: SizedBox(
          width: 390,
          child: Column(
            mainAxisSize: MainAxisSize.min,
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              Text('当前版本 ${widget.info['Version']}'),
              const SizedBox(height: 12),
              if (widget.info['Online'] == true)
                FilledButton.icon(
                  onPressed: busy ? null : () => request(online: true),
                  icon: const Icon(Icons.refresh),
                  label: const Text('在线检查'),
                ),
              OutlinedButton.icon(
                onPressed: busy ? null : () => request(),
                icon: const Icon(Icons.folder_open),
                label: const Text('选择本地更新目录'),
              ),
              const SizedBox(height: 12),
              if (busy) ...[
                const LinearProgressIndicator(),
                Text(progress!),
              ] else if (saved != null) ...[
                const Text('校验通过，已保存到：'),
                SelectableText(saved!),
                const Text('请退出 WingDrive 后手动安装或解压。'),
              ] else if (plan != null) ...[
                Text(files == null ? '此来源没有更高版本' : '可更新至 ${plan!['Version']}'),
                for (final file in files ?? [])
                  ListTile(
                    contentPadding: EdgeInsets.zero,
                    title: Text(
                      (file['Name'] as String).endsWith('.zip')
                          ? '便携版 ZIP'
                          : '安装版 EXE',
                    ),
                    subtitle: Text(sizeText(file['Size'])),
                    trailing: const Icon(Icons.download_outlined),
                    onTap: () => request(name: file['Name']),
                  ),
              ] else if (error == null)
                const Text('本地目录需包含 wingdrive-update.json 和对应的更新包。'),
              if (error != null)
                Text(
                  error!,
                  style: TextStyle(color: Theme.of(context).colorScheme.error),
                ),
            ],
          ),
        ),
        actions: [
          if (busy)
            TextButton(
              onPressed: cancelling || progress == '正在选择文件夹'
                  ? null
                  : () {
                      setState(() => cancelling = true);
                      widget.core.cancelScan();
                    },
              child: const Text('取消'),
            )
          else
            TextButton(
              onPressed: () => Navigator.pop(context),
              child: const Text('关闭'),
            ),
        ],
      ),
    );
  }
}
