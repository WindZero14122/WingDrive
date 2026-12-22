part of 'main.dart';

extension Sharing on _DriveState {
  Future<bool> authorizeWeb({bool renew = false}) async {
    final client = core!;
    if (!renew && await client.call('portalStatus') == true) return true;
    if (!mounted) return false;
    final dialog = await showDialog<bool>(
      context: context,
      barrierDismissible: false,
      builder: (_) => _ScanLogin(client),
    );
    return mounted && dialog == true;
  }

  Future<void> createShare(Map item) async {
    var days = 1;
    final proceed = await showDialog<bool>(
      context: context,
      builder: (ctx) => StatefulBuilder(
        builder: (ctx, update) => AlertDialog(
          title: const Text('创建私密分享'),
          scrollable: true,
          content: Column(
            crossAxisAlignment: CrossAxisAlignment.start,
            mainAxisSize: MainAxisSize.min,
            children: [
              Text(item['Name']),
              const SizedBox(height: 16),
              DropdownButtonFormField<int>(
                initialValue: days,
                decoration: const InputDecoration(labelText: '有效期'),
                items: const [
                  DropdownMenuItem(value: 1, child: Text('1 天')),
                  DropdownMenuItem(value: 7, child: Text('7 天')),
                  DropdownMenuItem(value: 2099, child: Text('永久')),
                ],
                onChanged: (n) => update(() => days = n!),
              ),
              const SizedBox(height: 16),
              Text(item['Dir'] ? '持有链接和访问码的人可以查看整个文件夹。' : '持有链接和访问码的人可以查看此文件。'),
            ],
          ),
          actions: [
            TextButton(
              onPressed: () => Navigator.pop(ctx),
              child: const Text('取消'),
            ),
            FilledButton(
              onPressed: () => Navigator.pop(ctx, true),
              child: const Text('创建链接'),
            ),
          ],
        ),
      ),
    );
    if (proceed != true || !mounted || !await authorizeWeb() || !mounted)
      return;
    final result = await core!.call(
      'share',
      path: child(path, item['Name']),
      options: {'ID': item['ID'], 'days': days},
    );
    if (!mounted) return;
    final String link = result['URL'], password = result['Password'];
    await showDialog<void>(
      context: context,
      builder: (ctx) => AlertDialog(
        title: const Text('私密分享已创建'),
        scrollable: true,
        content: SelectableText('$link\n\n访问码：$password'),
        actions: [
          TextButton(
            onPressed: () => Navigator.pop(ctx),
            child: const Text('关闭'),
          ),
          FilledButton.icon(
            icon: const Icon(Icons.copy_outlined),
            label: const Text('复制链接和访问码'),
            onPressed: () async {
              await Clipboard.setData(
                ClipboardData(text: '$link\n访问码：$password'),
              );
              if (ctx.mounted) Navigator.pop(ctx);
              if (mounted) notice('链接和访问码已复制');
            },
          ),
        ],
      ),
    );
  }

  Future<void> importShare() async {
    var url = '', password = '';
    final dest = '个人云:/${path == '.' ? '' : path}';
    final proceed = await showDialog<bool>(
      context: context,
      builder: (ctx) => StatefulBuilder(
        builder: (ctx, update) => AlertDialog(
          title: const Text('转存分享'),
          scrollable: true,
          content: SizedBox(
            width: 420,
            child: Column(
              mainAxisSize: MainAxisSize.min,
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                TextField(
                  autofocus: true,
                  decoration: const InputDecoration(labelText: '天翼云盘分享链接'),
                  onChanged: (s) => update(() => url = s.trim()),
                ),
                TextField(
                  decoration: const InputDecoration(labelText: '访问码（可选）'),
                  onChanged: (s) => password = s.trim(),
                ),
                const SizedBox(height: 16),
                Text('保存到 $dest'),
              ],
            ),
          ),
          actions: [
            TextButton(
              onPressed: () => Navigator.pop(ctx),
              child: const Text('取消'),
            ),
            FilledButton(
              onPressed: url.isEmpty ? null : () => Navigator.pop(ctx, true),
              child: const Text('查看内容'),
            ),
          ],
        ),
      ),
    );
    if (proceed != true || !mounted || !await authorizeWeb() || !mounted)
      return;
    final names = (await core!.call(
      'inspectShare',
      path: path,
      options: {'link': url, 'password': password},
    ) as List).cast<String>();
    if (!mounted) return;
    final ok = await showDialog<bool>(
      context: context,
      builder: (ctx) => AlertDialog(
        title: Text('转存 ${names.length} 项？'),
        content: SizedBox(
          width: 420,
          child: SingleChildScrollView(
            child: Text('保存到 $dest\n\n${names.join('\n')}'),
          ),
        ),
        actions: [
          TextButton(
            onPressed: () => Navigator.pop(ctx),
            child: const Text('取消'),
          ),
          FilledButton(
            onPressed: () => Navigator.pop(ctx, true),
            child: const Text('确认转存'),
          ),
        ],
      ),
    );
    if (!mounted || ok != true) return;
    await core!.call('saveShare', path: path);
    if (!mounted) return;
    quota.remove('');
    await load('', path);
    if (mounted) notice('已转存 ${names.length} 项');
  }
}

String portalMessage(Object error, String fallback) => error is CoreCommandError
    ? error.message
    : error is String
    ? error
    : fallback;

class _OfficialCloudFallback extends StatefulWidget {
  const _OfficialCloudFallback();
  @override
  State<_OfficialCloudFallback> createState() => _OfficialCloudFallbackState();
}

class _OfficialCloudFallbackState extends State<_OfficialCloudFallback> {
  bool failed = false;
  Future<void> open() async {
    bool ok = false;
    try {
      ok =
          await const MethodChannel('wingdrive/integration')
              .invokeMethod<bool>('openOfficialCloud') ==
          true;
    } catch (_) {}
    if (mounted) setState(() => failed = !ok);
  }

  @override
  Widget build(BuildContext context) => Column(
    mainAxisSize: MainAxisSize.min,
    children: [
      const Text('也可在天翼云盘官网进入个人云回收站。浏览器登录不会授权 WingDrive。'),
      TextButton(onPressed: open, child: const Text('打开天翼云盘官网')),
      if (failed) const SelectableText('未能打开浏览器，请访问 https://cloud.189.cn/'),
    ],
  );
}

class _ScanLogin extends StatefulWidget {
  const _ScanLogin(this.client, {this.add = false});
  final bool add;
  final Core client;
  @override
  State<_ScanLogin> createState() => _ScanLoginState();
}

class _ScanLoginState extends State<_ScanLogin> {
  String? image, message;
  bool cancelled = false;
  @override
  void initState() {
    super.initState();
    login();
  }

  Future<void> login() async {
    try {
      await widget.client.call(
        widget.add ? 'addAccount' : 'authorizePortal',
        onCode: (url) {
          if (cancelled) {
            widget.client.cancelScan();
            return;
          }
          if (mounted) setState(() => image = url);
        },
      );
      if (mounted) Navigator.pop(context, widget.add || !cancelled);
    } catch (e) {
      if (!mounted) return;
      if (cancelled) {
        Navigator.pop(context, false);
        return;
      }
      setState(
        () => message = portalMessage(e, widget.add ? '添加账号失败' : '网页授权失败'),
      );
    }
  }

  void cancel() {
    if (message != null) {
      Navigator.pop(context, false);
      return;
    }
    setState(() => cancelled = true);
    widget.client.cancelScan();
  }

  @override
  Widget build(BuildContext context) => PopScope(
    canPop: false,
    onPopInvokedWithResult: (popped, _) {
      if (!popped && !cancelled) cancel();
    },
    child: AlertDialog(
      title: Text(widget.add ? '添加账号' : '天翼云盘网页授权'),
      scrollable: true,
      content: Column(
        mainAxisSize: MainAxisSize.min,
        children: [
          if (message != null) ...[
            Text(message!),
            if (!widget.add) const _OfficialCloudFallback(),
          ] else ...[
            Text(
              widget.add
                  ? '使用天翼云盘 App 扫码，确认后切换到该账号。'
                  : '请用当前云盘账号扫码。退出客户端后需重新授权。',
            ),
            const SizedBox(height: 12),
            SizedBox.square(
              dimension: 190,
              child: image == null || cancelled
                  ? const Center(child: CircularProgressIndicator())
                  : Image.network(
                      image!,
                      filterQuality: FilterQuality.none,
                      errorBuilder: (_, _, _) => const Text('二维码加载失败，请取消后重试'),
                    ),
            ),
          ],
        ],
      ),
      actions: [
        TextButton(
          onPressed: cancelled ? null : cancel,
          child: const Text('取消'),
        ),
      ],
    ),
  );
}
