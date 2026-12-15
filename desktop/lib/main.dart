import 'package:flutter/material.dart';
import 'package:file_selector/file_selector.dart';
import 'core.dart';

void main() => runApp(
  MaterialApp(
    debugShowCheckedModeBanner: false,
    title: 'WingDrive',
    theme: ThemeData(
      fontFamily: 'Microsoft YaHei UI',
      colorScheme: ColorScheme.fromSeed(
        seedColor: blue,
        primary: blue,
        surface: Colors.white,
      ),
      scaffoldBackgroundColor: Colors.white,
      filledButtonTheme: FilledButtonThemeData(
        style: FilledButton.styleFrom(
          shape: RoundedRectangleBorder(borderRadius: BorderRadius.circular(6)),
        ),
      ),
    ),
    home: const Drive(),
  ),
);
const blue = Color(0xff1264c4),
    ink = Color(0xff192737),
    muted = Color(0xff586879),
    wash = Color(0xfff3f6fa);

String sizeText(int n) {
  var v = n.toDouble();
  for (final u in ['B', 'KB', 'MB', 'GB', 'TB']) {
    if (v < 1024 || u == 'TB')
      return '${v.toStringAsFixed(u == 'B' ? 0 : 1)} $u';
    v /= 1024;
  }
  return '';
}

String child(String parent, String name) =>
    parent == '.' ? name : '$parent/$name';

class Drive extends StatefulWidget {
  const Drive({super.key, this.createCore = Core.new});
  final Core Function() createCore;
  @override
  State<Drive> createState() => _DriveState();
}

class _DriveState extends State<Drive> {
  Core? core;
  String? qr, error;
  bool signed = false, busy = false;
  String family = '', path = '.', filter = '', activity = '';
  final spaces = {'': '个人云'};
  List rows = [];
  @override
  void initState() {
    super.initState();
    login(restore: true);
  }

  @override
  void dispose() {
    core?.close();
    super.dispose();
  }

  Future<void> logout() async {
    if (busy) return;
    await run('正在退出登录', () async {
      await core!.call('logout');
      if (mounted) login();
    });
  }

  Future<void> login({bool restore = false}) async {
    core?.close();
    final c = core = widget.createCore();
    setState(() {
      signed = false;
      qr = error = null;
      spaces.removeWhere((id, _) => id != '');
      rows = [];
      family = '';
      path = '.';
      filter = '';
      busy = false;
    });
    try {
      await c.start();
      if (!mounted || core != c) return;
      final restored = restore && await c.call('restore') == true;
      if (!mounted || core != c) return;
      if (!restored)
        await c.call(
          'login',
          onCode: (url) {
            if (mounted && core == c) setState(() => qr = url);
          },
        );
      if (!mounted || core != c) return;
      setState(() {
        signed = true;
        qr = null;
      });
      await run('正在读取云盘', () async {
        await load('', '.');
        await families();
      });
    } catch (e) {
      if (mounted && core == c)
        setState(() {
          qr = null;
          error = e is String ? e : '无法启动云盘服务，请检查程序文件';
        });
    }
  }

  Future<void> run(String label, Future<void> Function() action) async {
    if (busy) return;
    setState(() {
      busy = true;
      activity = label;
      error = null;
    });
    try {
      await action();
    } catch (e) {
      if (mounted) setState(() => error = e is String ? e : '操作失败，请检查文件和访问权限');
    } finally {
      if (mounted) setState(() => busy = false);
    }
  }

  Future<void> families() async {
    final data = await core!.call('families') as List? ?? [];
    if (!mounted) return;
    setState(() {
      spaces.removeWhere((k, _) => k != '');
      for (final f in data) {
        final id = '${f['familyId']}';
        final name = f['remarkName'] as String? ?? '';
        spaces[id] = name.isEmpty ? '家庭云 $id' : name;
      }
    });
  }

  Future<void> load(String id, String dir) async {
    final list = await core!.call('list', family: id, path: dir) as List;
    list.sort(
      (a, b) => a['Dir'] == b['Dir']
          ? (a['Name'] as String).compareTo(b['Name'])
          : a['Dir']
          ? -1
          : 1,
    );
    if (mounted)
      setState(() {
        if (id != family || path != dir) filter = '';
        family = id;
        path = dir;
        rows = list;
      });
  }

  void open(String id, String dir) => run('正在读取文件', () => load(id, dir));
  Future<void> upload() async {
    final file = await openFile();
    if (file == null || !mounted) return;
    await core!.call('upload', path: path, family: family, local: file.path);
    await load(family, path);
    if (mounted) notice('已上传 ${file.name}');
  }

  void notice(String text) =>
      ScaffoldMessenger.of(context).showSnackBar(SnackBar(content: Text(text)));
  Future<void> download(String name) async {
    final target = await getSaveLocation(
      suggestedName: name.replaceAll(RegExp(r'[<>:"/\\|?*\x00-\x1f]'), '_'),
    );
    if (target == null || !mounted) return;
    await core!.call(
      'download',
      family: family,
      path: child(path, name),
      local: target.path,
    );
    if (mounted) notice('已下载到 ${target.path}');
  }

  Future<void> mkdir() async {
    String value = '';
    final name = await showDialog<String>(
      context: context,
      builder: (ctx) => StatefulBuilder(
        builder: (ctx, update) {
          final ok =
              value.isNotEmpty &&
              value != '.' &&
              value != '..' &&
              !value.contains(RegExp(r'[<>:"/\\|?*]'));
          return AlertDialog(
            title: const Text('新建文件夹'),
            content: TextField(
              autofocus: true,
              maxLength: 128,
              onChanged: (v) => update(() => value = v.trim()),
              onSubmitted: (_) {
                if (ok) Navigator.pop(ctx, value);
              },
            ),
            actions: [
              TextButton(
                onPressed: () => Navigator.pop(ctx),
                child: const Text('取消'),
              ),
              FilledButton(
                onPressed: ok ? () => Navigator.pop(ctx, value) : null,
                child: const Text('创建'),
              ),
            ],
          );
        },
      ),
    );
    if (name == null || !mounted) return;
    await core!.call('mkdir', path: child(path, name), family: family);
    await load(family, path);
  }

  Widget brand() => const Row(
    mainAxisSize: MainAxisSize.min,
    children: [
      Icon(Icons.cloud_outlined, color: blue, size: 30),
      SizedBox(width: 9),
      Text(
        'WingDrive',
        style: TextStyle(
          fontFamily: 'Segoe UI',
          fontSize: 22,
          fontWeight: FontWeight.w700,
          color: ink,
        ),
      ),
    ],
  );
  Widget signIn() => Center(
    child: SingleChildScrollView(
      padding: const EdgeInsets.all(22),
      child: Column(
        mainAxisSize: MainAxisSize.min,
        children: [
          brand(),
          const SizedBox(height: 26),
          const Text(
            '登录天翼云盘',
            style: TextStyle(fontSize: 21, fontWeight: FontWeight.w600),
          ),
          const SizedBox(height: 18),
          SizedBox.square(
            dimension: 200,
            child: Center(
              child: error != null
                  ? Text(error!, textAlign: TextAlign.center)
                  : qr == null
                  ? const CircularProgressIndicator()
                  : Image.network(
                      qr!,
                      width: 200,
                      height: 200,
                      filterQuality: FilterQuality.none,
                      errorBuilder: (_, e, s) => const Text('二维码加载失败，请刷新'),
                    ),
            ),
          ),
          const SizedBox(height: 14),
          const Text('使用天翼云盘 App 扫码确认', style: TextStyle(color: muted)),
          TextButton.icon(
            onPressed: login,
            icon: const Icon(Icons.refresh),
            label: const Text('刷新二维码'),
          ),
          const Text(
            '第三方客户端 · 本机加密记住登录状态',
            style: TextStyle(fontSize: 12, color: muted),
          ),
        ],
      ),
    ),
  );
  @override
  Widget build(BuildContext context) {
    if (!signed) return Scaffold(body: signIn());
    final wide = MediaQuery.sizeOf(context).width >= 780;
    final visible = rows
        .where(
          (e) =>
              e['Name'].toString().toLowerCase().contains(filter.toLowerCase()),
        )
        .toList();
    final parts = path == '.' ? <String>[] : path.split('/');
    final sidebar = Material(
      color: wash,
      child: SafeArea(
        child: Column(
          children: [
            Padding(
              padding: const EdgeInsets.symmetric(vertical: 24),
              child: FittedBox(fit: BoxFit.scaleDown, child: brand()),
            ),
            Expanded(
              child: ListView(
                padding: const EdgeInsets.symmetric(horizontal: 10),
                children: [
                  for (final s in spaces.entries)
                    ListTile(
                      shape: RoundedRectangleBorder(
                        borderRadius: BorderRadius.circular(6),
                      ),
                      selected: s.key == family,
                      selectedTileColor: const Color(0xffdfebfc),
                      leading: Icon(
                        s.key.isEmpty
                            ? Icons.cloud_outlined
                            : Icons.people_outline,
                      ),
                      title: Text(s.value, overflow: TextOverflow.ellipsis),
                      enabled: !busy,
                      onTap: () {
                        if (!wide) Navigator.pop(context);
                        open(s.key, '.');
                      },
                    ),
                  ListTile(
                    enabled: !busy,
                    leading: const Icon(Icons.sync),
                    title: const Text('刷新家庭云'),
                    onTap: () => run('正在读取家庭云', families),
                  ),
                ],
              ),
            ),
            ListTile(
              enabled: !busy,
              leading: const Icon(Icons.logout),
              title: const Text('退出登录'),
              onTap: logout,
            ),
          ],
        ),
      ),
    );
    return Scaffold(
      drawer: wide ? null : Drawer(child: sidebar),
      body: Row(
        children: [
          if (wide) SizedBox(width: 208, child: sidebar),
          Expanded(
            child: Column(
              children: [
                Padding(
                  padding: const EdgeInsets.fromLTRB(12, 16, 12, 8),
                  child: Row(
                    children: [
                      if (!wide) const DrawerButton(),
                      IconButton(
                        tooltip: '上一级',
                        onPressed: busy || parts.isEmpty
                            ? null
                            : () => open(
                                family,
                                parts.length == 1
                                    ? '.'
                                    : parts.take(parts.length - 1).join('/'),
                              ),
                        icon: const Icon(Icons.arrow_upward),
                      ),
                      Expanded(
                        child: SingleChildScrollView(
                          scrollDirection: Axis.horizontal,
                          reverse: true,
                          child: Row(
                            children: [
                              TextButton(
                                onPressed: busy
                                    ? null
                                    : () => open(family, '.'),
                                child: Text(spaces[family] ?? family),
                              ),
                              for (int i = 0; i < parts.length; i++) ...[
                                const Icon(Icons.chevron_right, size: 16),
                                TextButton(
                                  onPressed: busy
                                      ? null
                                      : () => open(
                                          family,
                                          parts.take(i + 1).join('/'),
                                        ),
                                  child: Text(parts[i]),
                                ),
                              ],
                            ],
                          ),
                        ),
                      ),
                      IconButton(
                        tooltip: '刷新',
                        onPressed: busy ? null : () => open(family, path),
                        icon: const Icon(Icons.refresh),
                      ),
                    ],
                  ),
                ),
                Padding(
                  padding: const EdgeInsets.symmetric(
                    horizontal: 16,
                    vertical: 8,
                  ),
                  child: Row(
                    children: [
                      FilledButton.icon(
                        onPressed: busy ? null : () => run('正在上传', upload),
                        icon: const Icon(Icons.upload),
                        label: const Text('上传'),
                      ),
                      IconButton(
                        tooltip: '新建文件夹',
                        onPressed: busy ? null : () => run('正在创建文件夹', mkdir),
                        icon: const Icon(Icons.create_new_folder_outlined),
                      ),
                      const Spacer(),
                      Flexible(
                        flex: 5,
                        child: ConstrainedBox(
                          constraints: const BoxConstraints(maxWidth: 270),
                          child: TextField(
                            key: ValueKey((family, path)),
                            onChanged: (v) => setState(() => filter = v),
                            decoration: const InputDecoration(
                              isDense: true,
                              prefixIcon: Icon(Icons.search),
                              hintText: '搜索当前目录',
                              border: OutlineInputBorder(),
                            ),
                          ),
                        ),
                      ),
                    ],
                  ),
                ),
                if (error != null)
                  ListTile(
                    leading: const Icon(Icons.error_outline, color: Colors.red),
                    title: Text(error!),
                    trailing: IconButton(
                      icon: const Icon(Icons.close),
                      onPressed: () => setState(() => error = null),
                    ),
                  ),
                SizedBox(
                  height: 2,
                  child: busy ? const LinearProgressIndicator() : null,
                ),
                Container(
                  color: wash,
                  padding: const EdgeInsets.symmetric(
                    horizontal: 18,
                    vertical: 10,
                  ),
                  child: Row(
                    children: [
                      const Expanded(child: Text('名称')),
                      if (wide) ...[
                        const SizedBox(width: 110, child: Text('大小')),
                        const SizedBox(width: 200, child: Text('修改时间')),
                      ],
                    ],
                  ),
                ),
                Expanded(
                  child: visible.isEmpty
                      ? Center(
                          child: Text(
                            busy
                                ? activity
                                : filter.isNotEmpty
                                ? '没有匹配的文件'
                                : error != null
                                ? '未能读取文件'
                                : '文件夹为空',
                          ),
                        )
                      : ListView.builder(
                          key: ValueKey((family, path)),
                          itemCount: visible.length,
                          itemBuilder: (_, i) {
                            final e = visible[i];
                            final String name = e['Name'];
                            final bool dir = e['Dir'];
                            return InkWell(
                              onTap: busy
                                  ? null
                                  : () => dir
                                        ? open(family, child(path, name))
                                        : run(
                                            '正在下载 $name',
                                            () => download(name),
                                          ),
                              child: Padding(
                                padding: const EdgeInsets.symmetric(
                                  horizontal: 18,
                                  vertical: 13,
                                ),
                                child: Row(
                                  children: [
                                    Icon(
                                      dir
                                          ? Icons.folder
                                          : Icons.insert_drive_file_outlined,
                                      color: dir
                                          ? const Color(0xffe5a729)
                                          : blue,
                                    ),
                                    const SizedBox(width: 10),
                                    Expanded(
                                      child: Tooltip(
                                        message: name,
                                        child: Text(
                                          name,
                                          maxLines: 1,
                                          overflow: TextOverflow.ellipsis,
                                        ),
                                      ),
                                    ),
                                    if (wide) ...[
                                      SizedBox(
                                        width: 110,
                                        child: Text(
                                          dir ? '' : sizeText(e['Size']),
                                        ),
                                      ),
                                      SizedBox(
                                        width: 180,
                                        child: Text(e['Modified']),
                                      ),
                                    ],
                                    Icon(
                                      dir
                                          ? Icons.chevron_right
                                          : Icons.download_outlined,
                                      size: 20,
                                      color: muted,
                                    ),
                                  ],
                                ),
                              ),
                            );
                          },
                        ),
                ),
                const Divider(height: 1),
                Align(
                  alignment: Alignment.centerLeft,
                  child: Padding(
                    padding: const EdgeInsets.all(12),
                    child: Text(
                      busy ? activity : '${visible.length} 项',
                      maxLines: 1,
                      overflow: TextOverflow.ellipsis,
                      style: const TextStyle(color: muted),
                    ),
                  ),
                ),
              ],
            ),
          ),
        ],
      ),
    );
  }
}
