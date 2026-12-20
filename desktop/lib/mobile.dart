import 'dart:async';
import 'dart:convert';

import 'package:flutter/material.dart';
import 'package:flutter/services.dart';

import 'core.dart';
import 'job_status.dart';
import 'mobile_transfer_speed.dart';
import 'wingdrive_ui.dart';
part 'mobile_downloads.dart';
part 'mobile_uploads.dart';
part 'mobile_space_actions.dart';
part 'mobile_file_transfer.dart';

void main() => runApp(const MobileDrive());

class MobileDrive extends StatelessWidget {
  const MobileDrive({super.key, this.create});
  final Core Function()? create;
  @override
  Widget build(BuildContext context) => MaterialApp(
    debugShowCheckedModeBanner: false,
    theme: wingDriveTheme(Brightness.light),
    darkTheme: wingDriveTheme(Brightness.dark),
    home: _Browser(create ?? Core.new),
  );
}

class _Browser extends StatefulWidget {
  const _Browser(this.create);
  final Core Function() create;
  @override
  State<_Browser> createState() => _BrowserState();
}

class _BrowserState extends State<_Browser> {
  Core? core;
  final Set<(String, String, String)> unconfirmedDownloads = {};
  final Set<(String, String, String, String, String)> unconfirmedFileTransfers =
      {};
  bool signed = false, busy = false;
  bool drawerOpen = false;
  bool? _wasWide;
  String? qr, error;
  String family = '', path = '.';
  Map<String, String> spaces = {'': '个人云'};
  List entries = [];
  @override
  void didChangeDependencies() {
    super.didChangeDependencies();
    final wide = MediaQuery.sizeOf(context).width >= wingDriveTabletWidth;
    // Removing the phone drawer by resizing need not fire onDrawerChanged.
    if (_wasWide != wide) drawerOpen = false;
    _wasWide = wide;
  }

  @override
  void initState() {
    super.initState();
    connect();
  }

  @override
  void dispose() {
    core?.close();
    super.dispose();
  }

  Future<void> connect() async {
    core?.close();
    final c = core = widget.create();
    unconfirmedDownloads.clear();
    unconfirmedFileTransfers.clear();
    setState(() {
      busy = true;
      signed = false;
      qr = error = null;
      entries = [];
      family = '';
      path = '.';
      spaces = {'': '个人云'};
    });
    try {
      await c.start();
      if (!mounted || core != c) return;
      if (await c.call('restore') != true) {
        await c.call(
          'login',
          onCode: (url) {
            if (mounted && core == c) setState(() => qr = url);
          },
        );
      }
      if (!mounted || core != c) return;
      setState(() {
        signed = true;
        qr = null;
      });
      await load('', '.');
    } catch (e) {
      if (mounted && core == c)
        setState(() {
          busy = false;
          qr = null;
          error = e is String ? e : '无法启动云盘，请重试';
        });
    }
  }

  Future<void> run(Future<void> Function() action) async {
    final c = core;
    setState(() {
      busy = true;
      error = null;
    });
    try {
      await action();
    } catch (e) {
      if (mounted && core == c)
        setState(() => error = e is String ? e : '操作失败，请重试');
    } finally {
      if (mounted && core == c) setState(() => busy = false);
    }
  }

  Future<void> load(String id, String dir) => run(() async {
    final data = await core!.call('list', family: id, path: dir) as List;
    final sorted = List.of(data)
      ..sort(
        (a, b) => a['Dir'] == b['Dir']
            ? (a['Name'] as String).compareTo(b['Name'])
            : a['Dir']
            ? -1
            : 1,
      );
    if (mounted)
      setState(() {
        entries = sorted;
        family = id;
        path = dir;
      });
  });

  Future<void> selectSpace() async {
    final choices = {'': '个人云'};
    await run(() async {
      final data = await core!.call('families') as List? ?? [];
      for (final row in data) {
        final id = '${row['familyId']}';
        final name = row['remarkName'] as String? ?? '';
        choices[id] = name.isEmpty ? '家庭云 $id' : name;
      }
    });
    if (!mounted) return;
    final id = await showModalBottomSheet<String>(
      context: context,
      showDragHandle: true,
      builder: (context) => SafeArea(
        child: ListView(
          shrinkWrap: true,
          children: [
            for (final e in choices.entries)
              ListTile(
                leading: Icon(
                  e.key.isEmpty ? Icons.person_outline : Icons.group_outlined,
                ),
                title: Text(e.value),
                selected: e.key == family,
                onTap: () => Navigator.pop(context, e.key),
              ),
            if (choices.length == 1) ListTile(title: Text(error ?? '暂无家庭云')),
          ],
        ),
      ),
    );
    if (id != null && mounted) {
      spaces.addAll(choices);
      await load(id, '.');
    }
  }

  Future<void> logout() async {
    final client = core;
    if (busy || !signed || client == null) return;
    final session = uploadSession(client);
    var loggedOut = false;
    await run(() async {
      String? owner;
      var warning = '';
      try {
        owner = await session.account();
        final staged = await session.rows(owner);
        if (staged.any((row) => row.ready || row.uncertain)) {
          warning = '\n\n待恢复的暂存文件会保留在此设备上，退出后可能无法再访问。';
        }
      } catch (_) {
        warning = '\n\n暂时无法核对是否还有待恢复上传。';
      }
      if (!mounted || !session.isCurrent()) return;
      final ok = await showDialog<bool>(
        context: context,
        builder: (context) => AlertDialog(
          title: const Text('退出当前账号？'),
          content: Text('将清除这台设备上的登录状态、收藏和传输记录。$warning'),
          actions: [
            TextButton(
              onPressed: () => Navigator.pop(context),
              child: const Text('取消'),
            ),
            TextButton(
              onPressed: () => Navigator.pop(context, true),
              child: const Text('退出登录'),
            ),
          ],
        ),
      );
      if (ok != true || !session.isCurrent()) return;
      final expected = owner;
      if (expected != null) {
        Object? current;
        try {
          current = await client.call('accounts').timeout(_downloadDeadline);
        } catch (_) {
          // The explicit confirmation still permits logout if the same
          // session is current and there is no positive account change.
        }
        session.requireCurrent();
        if (current is List &&
            current.whereType<Map>().any(
              (row) =>
                  row['Current'] == true &&
                  row['ID'] is String &&
                  row['ID'] != expected,
            )) {
          throw '登录账号已变化，没有退出当前会话。';
        }
      }
      await client.call('logout');
      loggedOut = true;
    });
    if (loggedOut && session.isCurrent()) await connect();
  }

  String get parent =>
      path.contains('/') ? path.substring(0, path.lastIndexOf('/')) : '.';
  Future<void> open(Map item) async {
    final name = item['Name'] as String;
    final target = path == '.' ? name : '$path/$name';
    if (item['Dir']) {
      await load(family, target);
      return;
    }
    final ext = name.split('.').last.toLowerCase();
    final image = {'png', 'jpg', 'jpeg', 'gif'}.contains(ext);
    final text = {
      'txt',
      'md',
      'json',
      'log',
      'csv',
      'dart',
      'go',
      'c',
      'py',
      'xml',
    }.contains(ext);
    await run(() async {
      Widget view = Center(
        child: SelectableText(
          '$name\n${item['Size']} 字节\n${item['Modified']}',
          textAlign: TextAlign.center,
        ),
      );
      if (image || text) {
        final data = await core!.call(
          image ? 'image' : 'text',
          path: target,
          family: family,
          options: {'ID': item['ID']},
        );
        view = image
            ? InteractiveViewer(
                maxScale: 6,
                child: Center(
                  child: Image.memory(
                    base64Decode(data),
                    cacheWidth: 2048,
                    fit: BoxFit.contain,
                    errorBuilder: (_, e, s) => const Text('图片无法显示'),
                  ),
                ),
              )
            : SingleChildScrollView(
                padding: const EdgeInsets.all(16),
                child: SelectableText(
                  '${data['text']}${data['truncated'] == true ? '\n（仅显示前 256 KiB）' : ''}',
                ),
              );
      }
      if (mounted)
        await Navigator.push(
          context,
          MaterialPageRoute(
            builder: (_) => Scaffold(
              appBar: AppBar(title: Text(name)),
              body: SafeArea(child: view),
            ),
          ),
        );
    });
  }

  @override
  Widget build(BuildContext context) {
    if (!signed)
      return Scaffold(
        body: SafeArea(
          child: Center(
            child: SingleChildScrollView(
              padding: const EdgeInsets.all(24),
              child: Column(
                mainAxisSize: MainAxisSize.min,
                children: [
                  const Icon(
                    Icons.cloud_outlined,
                    color: Color(0xff1463d6),
                    size: 54,
                  ),
                  const Text(
                    'WingDrive',
                    style: TextStyle(fontSize: 26, fontWeight: FontWeight.w600),
                  ),
                  const SizedBox(height: 24),
                  SizedBox.square(
                    dimension: 208,
                    child: Center(
                      child: error != null
                          ? Text(error!, textAlign: TextAlign.center)
                          : qr == null
                          ? const CircularProgressIndicator()
                          : Image.network(
                              qr!,
                              filterQuality: FilterQuality.none,
                              errorBuilder: (_, e, s) => const Text('二维码加载失败'),
                            ),
                    ),
                  ),
                  if (qr != null) const Text('使用另一台设备上的天翼云盘扫码确认'),
                  TextButton.icon(
                    onPressed: busy && qr == null ? null : connect,
                    icon: const Icon(Icons.refresh),
                    label: Text(qr == null ? '重试' : '刷新二维码'),
                  ),
                ],
              ),
            ),
          ),
        ),
      );
    final wide = MediaQuery.sizeOf(context).width >= wingDriveTabletWidth;
    final sidebar = _mobileSidebar();
    return PopScope(
      canPop: path == '.' || (!wide && drawerOpen),
      onPopInvokedWithResult: (popped, _) {
        if (!popped && !busy && (wide || !drawerOpen)) load(family, parent);
      },
      child: Scaffold(
        appBar: AppBar(
          leading: path == '.'
              ? null
              : BackButton(onPressed: busy ? null : () => load(family, parent)),
          title: TextButton(
            onPressed: busy ? null : selectSpace,
            child: Row(
              mainAxisSize: MainAxisSize.min,
              children: [
                Flexible(
                  child: Text(
                    spaces[family]!,
                    overflow: TextOverflow.ellipsis,
                    style: const TextStyle(
                      fontSize: 19,
                      fontWeight: FontWeight.w600,
                    ),
                  ),
                ),
                const Icon(Icons.expand_more),
              ],
            ),
          ),
          actions: [
            IconButton(
              tooltip: '传输中心',
              onPressed: busy ? null : showDownloads,
              icon: const Icon(Icons.swap_vert),
            ),
            IconButton(
              tooltip: '刷新',
              onPressed: busy ? null : () => load(family, path),
              icon: const Icon(Icons.refresh),
            ),
            PopupMenuButton(
              enabled: !busy,
              onSelected: (value) {
                if (value == 'createFolder') {
                  changeSpaceEntry();
                } else if (value == 'space') {
                  showSpaceDetails();
                } else if (value == 'logout') {
                  logout();
                }
              },
              itemBuilder: (_) => [
                const PopupMenuItem(
                  value: 'createFolder',
                  child: Text('新建文件夹'),
                ),
                const PopupMenuItem(value: 'space', child: Text('空间详情')),
                const PopupMenuItem(value: 'logout', child: Text('退出登录')),
              ],
            ),
          ],
        ),
        drawer: wide ? null : Drawer(child: sidebar),
        onDrawerChanged: (open) => setState(() => drawerOpen = open),
        body: SafeArea(
          child: Row(
            children: [
              if (wide) SizedBox(width: 208, child: sidebar),
              if (wide) const VerticalDivider(width: 1),
              Expanded(
                child: Column(
                  children: [
                    Padding(
                      padding: const EdgeInsets.fromLTRB(12, 8, 12, 8),
                      child: WingDriveBreadcrumb(
                        label: path == '.'
                            ? '全部文件'
                            : path.replaceAll('/', ' / '),
                        count: '${entries.length} 项',
                        action: Row(
                          mainAxisSize: MainAxisSize.min,
                          children: [
                            IconButton(
                              tooltip: '上传文件',
                              onPressed: busy ? null : pickUpload,
                              icon: const Icon(Icons.upload_file_outlined),
                            ),
                            if (!wide && path != '.')
                              Builder(
                                builder: (context) => DrawerButton(
                                  onPressed: () =>
                                      Scaffold.of(context).openDrawer(),
                                ),
                              ),
                          ],
                        ),
                      ),
                    ),
                    if (busy)
                      const LinearProgressIndicator(minHeight: 2)
                    else
                      const Divider(height: 2),
                    if (error != null)
                      ListTile(
                        title: Text(error!),
                        trailing: IconButton(
                          tooltip: '重新连接',
                          icon: const Icon(Icons.sync),
                          onPressed: busy ? null : connect,
                        ),
                      ),
                    Expanded(
                      child: RefreshIndicator(
                        onRefresh: () async {
                          if (!busy) await load(family, path);
                        },
                        child: ListView.builder(
                          key: ValueKey((family, path)),
                          physics: const AlwaysScrollableScrollPhysics(),
                          itemCount: entries.isEmpty ? 1 : entries.length,
                          itemBuilder: (_, i) {
                            if (entries.isEmpty) {
                              return busy || error != null
                                  ? const SizedBox.shrink()
                                  : const WingDriveEmpty(
                                      label: '文件夹为空',
                                      icon: Icons.folder_open,
                                    );
                            }
                            final row = entries[i];
                            final dir = row['Dir'] as bool;
                            return WingDriveFileRow(
                              // A replacement at the same index must not
                              // inherit a gesture started on the old row.
                              key: ObjectKey(row),
                              enabled: !busy,
                              directory: dir,
                              title: row['Name'],
                              detail:
                                  '${row['Modified']}${dir ? '' : '  ·  ${sizeText(row['Size'])}'}',
                              action: dir
                                  ? null
                                  : IconButton(
                                      tooltip: '下载到应用',
                                      onPressed: busy
                                          ? null
                                          : () => requestDownload(row),
                                      icon: const Icon(Icons.download_outlined),
                                    ),
                              onOpen: () => open(row),
                              onRename: busy
                                  ? null
                                  : () => showEntryActions(row),
                            );
                          },
                        ),
                      ),
                    ),
                  ],
                ),
              ),
            ],
          ),
        ),
      ),
    );
  }

  Widget _mobileSidebar() => Builder(
    builder: (context) => Material(
      color: Theme.of(context).colorScheme.surfaceContainerLow,
      child: SafeArea(
        child: ListView(
          padding: const EdgeInsets.symmetric(vertical: 12),
          children: [
            const ListTile(
              title: Text('WingDrive'),
              leading: Icon(Icons.cloud_outlined),
            ),
            ListTile(
              leading: const Icon(Icons.folder_outlined),
              title: const Text('文件'),
              selected: path == '.',
              onTap: busy
                  ? null
                  : () {
                      if (Scaffold.of(context).isDrawerOpen)
                        Navigator.of(context).pop();
                      load(family, '.');
                    },
            ),
            ListTile(
              leading: const Icon(Icons.cloud_queue),
              title: const Text('切换空间'),
              onTap: busy
                  ? null
                  : () {
                      if (Scaffold.of(context).isDrawerOpen)
                        Navigator.of(context).pop();
                      selectSpace();
                    },
            ),
          ],
        ),
      ),
    ),
  );
}
