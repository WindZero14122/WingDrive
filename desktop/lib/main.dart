import 'package:flutter/material.dart';
import 'package:flutter/gestures.dart'
    show PointerDeviceKind, DragStartBehavior;
import 'package:file_selector/file_selector.dart';

import 'core.dart';
import 'job_status.dart';
import 'preferences.dart';
import 'document.dart';
import 'pdf.dart';

import 'dart:convert';
import 'dart:async';
import 'dart:math' show max, Random;
import 'dart:io'
    show Directory, FileSystemEntity, FileSystemEntityType, FileSystemEvent;

import 'transfer_speed.dart';
import 'sidebar_navigation_viewport.dart';

import 'package:media_kit/media_kit.dart';
import 'package:media_kit_video/media_kit_video.dart';
import 'package:flutter/services.dart';
import 'package:desktop_drop/desktop_drop.dart';
import 'package:window_manager/window_manager.dart';
part 'explorer.dart';
part 'marquee.dart';
part 'places.dart';
part 'preview.dart';
part 'transfers.dart';
part 'bulk_uploads.dart';
part 'share.dart';
part 'recycle.dart';
part 'accounts.dart';
part 'integration.dart';
part 'updates.dart';
part 'backups.dart';

Future<void> main(List<String> args) async {
  WidgetsFlutterBinding.ensureInitialized();
  MediaKit.ensureInitialized();
  await windowManager.ensureInitialized();
  await windowManager.setMinimumSize(const Size(420, 420));
  await windowManager.setPreventClose(true);
  await windowManager.setTitleBarStyle(
    TitleBarStyle.hidden,
    windowButtonVisibility: false,
  );
  runApp(
    MaterialApp(
      darkTheme: ThemeData(
        fontFamily: 'Microsoft YaHei UI',
        colorScheme: ColorScheme.fromSeed(
          seedColor: blue,
          brightness: Brightness.dark,
        ),
      ),
      builder: (context, body) => Material(
        child: Column(
          children: [
            SizedBox(
              height: 32,
              child: WindowCaption(
                brightness: Theme.of(context).brightness,
                title: const Text('WingDrive'),
              ),
            ),
            Expanded(child: body!),
          ],
        ),
      ),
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
            shape: RoundedRectangleBorder(
              borderRadius: BorderRadius.circular(6),
            ),
          ),
        ),
      ),
      home: Drive(
        native: true,
        preferences: WindowPreferences.currentUser(),
        uploadPath: args.length == 2 && args.first == '--upload'
            ? args.last
            : null,
      ),
    ),
  );
}

const blue = Color(0xff1264c4),
    ink = Color(0xff192737),
    muted = Color(0xff586879),
    wash = Color(0xfff3f6fa);

String child(String parent, String name) =>
    parent == '.' ? name : '$parent/$name';

class Drive extends StatefulWidget {
  const Drive({
    super.key,
    this.createCore = Core.new,
    this.native = false,
    this.preferences,
    this.uploadPath,
    this.pickDirectory = getDirectoryPath,
    this.elapsedMs,
  });
  final Future<String?> Function({String? confirmButtonText}) pickDirectory;
  final bool native;
  final WindowPreferences? preferences;
  final String? uploadPath;
  final Core Function() createCore;
  final int Function()? elapsedMs;
  @override
  State<Drive> createState() => _DriveState();
}

class _DriveState extends State<Drive> with WindowListener {
  bool closing = false;
  bool readingUpload = false;
  Map? disk;
  List<Map> backups = [];
  final watchers = <StreamSubscription<FileSystemEvent>>[];
  final scanDue = <String, DateTime>{};
  final scanStatus = <String, String>{};
  late String? requestedUpload = widget.uploadPath;
  @override
  void onWindowClose() {
    if (!closing) unawaited(hideToTray());
  }

  Core? core;
  String? qr, error;
  bool signed = false, busy = false;
  String family = '', path = '.', filter = '', activity = '';
  final spaces = {'': '个人云'};
  List rows = [];
  List<Map> accounts = [];
  final selected = <String>{}, quota = <String, String>{};
  final back = <(String, String)>[], forward = <(String, String)>[];
  final pins = <Place>[], recent = <Place>[];
  final filesFocus = FocusNode();
  Timer? poll;
  List<Map> jobs = [];
  List<Map> bulkJobs = [];
  int bulkSessionRevision = 0;
  final bulkRequests = <((String, String, String), bool), String>{};
  final bulkSamples = <String, (int, int, double)>{};
  int lastBulkPoll = -1500;
  String? bulkError;
  bool get hasActiveTransfers =>
      jobs.any(activeJob) || bulkJobs.any(activeBulk);
  String jobCursor = '';
  final batchIssues = <String>{};
  bool batchCompleted = false;
  final samplingClock = Stopwatch()..start();
  int get currentElapsedMs =>
      widget.elapsedMs?.call() ?? samplingClock.elapsedMilliseconds;
  final samples = <String, (int, int, int)>{};
  final uploadSpeed = TransferSpeedMeter();
  final downloadSpeed = TransferSpeedMeter();
  final bulkByteSpeeds = <String, TransferSpeedMeter>{};
  bool transferView = false;
  String jobFilter = '全部';
  String? jobError;
  final pendingRefresh = <Place>{};
  Future<void> thumbnails = Future.value();
  final query = TextEditingController();
  String? anchor;
  String sortKey = 'Name';
  bool ascending = true, grid = false, dragging = false;
  double sizeWidth = 110;
  bool notifications = true, rememberView = true;
  bool savePreferences() {
    try {
      widget.preferences?.save(
        notifications: notifications,
        remember: rememberView,
        grid: grid,
        sort: sortKey,
        ascending: ascending,
        width: sizeWidth,
      );
      return true;
    } catch (_) {
      return false;
    }
  }

  void saveView() {
    if (rememberView && !savePreferences()) notice('无法保存视图设置');
  }

  void update(VoidCallback fn) => setState(fn);
  @override
  void initState() {
    super.initState();
    final prefs = widget.preferences?.load();
    if (prefs != null) {
      notifications = prefs.notifications;
      rememberView = prefs.remember;
      grid = prefs.grid;
      ascending = prefs.ascending;
      sortKey = prefs.sort;
      sizeWidth = prefs.width;
    }
    if (widget.native) {
      windowManager.addListener(this);
      const MethodChannel('wingdrive/tray').setMethodCallHandler((call) async {
        if (call.method == 'exit' && mounted) {
          unawaited(handleClose());
        } else if (call.method == 'openTransfers' && mounted && signed) {
          update(() {
            transferView = true;
            jobFilter = '全部';
          });
        }
      });
    }
    login(restore: true);
  }

  @override
  void dispose() {
    stopWatching();
    if (widget.native) {
      windowManager.removeListener(this);
      const MethodChannel('wingdrive/tray').setMethodCallHandler(null);
    }
    poll?.cancel();
    filesFocus.dispose();
    query.dispose();
    core?.close();
    super.dispose();
  }

  Future<void> logout() async {
    if (busy) return;
    if (jobs.any((j) => !finishedJob(j)) ||
        bulkJobs.any((g) => g['State'] != 'done')) {
      notice('请先完成或移除未完成的传输任务。批量上传可暂停后移除。');
      return;
    }
    final next = accounts.length > 1 ? accounts[1] : null;
    if (pins.isNotEmpty ||
        jobs.isNotEmpty ||
        bulkJobs.isNotEmpty ||
        next != null) {
      final confirmed = await showDialog<bool>(
        context: context,
        builder: (ctx) => AlertDialog(
          title: const Text('退出登录？'),
          content: Text(
            '将清除当前账号在本机的 ${pins.length} 个收藏位置和 ${jobs.length} 条普通传输记录及批量上传记录。云盘文件不会被删除。${next == null ? '' : '\n\n退出后切换至 ${accountName(next)}。'}',
          ),
          actions: [
            TextButton(
              autofocus: true,
              onPressed: () => Navigator.pop(ctx),
              child: const Text('取消'),
            ),
            FilledButton(
              onPressed: () => Navigator.pop(ctx, true),
              child: const Text('确认退出'),
            ),
          ],
        ),
      );
      if (!mounted || confirmed != true) return;
    }
    await run('正在退出登录', () async {
      final result = await core!.call(
        'logout',
        options: {if (next != null) 'ID': next['ID']},
      );
      if (!mounted) return;
      if (result == 'cleanupFailed' || result == 'switchedCleanupFailed')
        notice('已退出，但未能清理本机传输记录');
      await login(
        reuse: result == 'switched' || result == 'switchedCleanupFailed',
      );
    });
  }

  Future<void> login({bool restore = false, bool reuse = false}) async {
    stopWatching();
    scanStatus.clear();
    poll?.cancel();
    jobs = [];
    bulkJobs = [];
    bulkSessionRevision++;
    bulkRequests.clear();
    bulkSamples.clear();
    bulkByteSpeeds.clear();
    lastBulkPoll = -1500;
    bulkError = null;
    jobCursor = '';
    batchIssues.clear();
    batchCompleted = false;
    samples.clear();
    uploadSpeed.reset();
    downloadSpeed.reset();
    transferView = false;
    jobFilter = '全部';
    jobError = null;
    pendingRefresh.clear();
    if (!reuse) {
      core?.close();
      core = widget.createCore();
    }
    final c = core!;
    setState(() {
      signed = false;
      qr = error = null;
      spaces.removeWhere((id, _) => id != '');
      rows = [];
      accounts = [];
      clearSelection();
      back.clear();
      pins.clear();
      recent.clear();
      query.clear();
      forward.clear();
      quota.clear();
      family = '';
      path = '.';
      filter = '';
      busy = false;
    });
    try {
      if (!reuse) await c.start();
      if (!mounted || core != c) return;
      final restored = reuse || restore && await c.call('restore') == true;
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
        final profiles = await c.call('accounts') as List;
        if (!mounted || core != c) return;
        setState(() => accounts = profiles.cast<Map>());
        await pollJobs(initial: true);
        if (!mounted || core != c) return;
        await pollBulk(initial: true);
        if (!mounted || core != c) return;
        if (widget.native) {
          try {
            final saved = await c.call('backups');
            if (!mounted || core != c) return;
            watchBackups(saved as List);
          } catch (_) {
            if (mounted) notice('自动备份未启动，请检查备份设置');
          }
        }
        poll = Timer.periodic(const Duration(milliseconds: 600), (_) {
          checkBackups();
          pollTransfers();
          checkUpload();
        });
        final stored = await c.call('pins') as List? ?? [];
        if (!mounted || core != c) return;
        pins.addAll(
          stored.map<Place>(
            (e) => (e['Family'] as String, e['Path'] as String),
          ),
        );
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
      if (mounted) setState(() => error = transferError(e, '操作失败，请检查文件和访问权限'));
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

  Future<void> load(String id, String dir, {int step = 0}) async {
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
        if (id != family || path != dir) {
          filter = '';
          query.clear();
          if (step < 0) {
            back.removeLast();
            forward.add((family, path));
          } else {
            back.add((family, path));
            if (step == 0) {
              forward.clear();
            } else {
              forward.removeLast();
            }
          }
        }
        clearSelection();
        family = id;
        path = dir;
        rows = list;
        pendingRefresh.remove((id, dir));
        if (dir != '.') {
          recent.remove((id, dir));
          recent.insert(0, (id, dir));
          if (recent.length > 8) recent.removeLast();
        }
      });
    if (mounted && (!quota.containsKey(id) || dir == '.')) {
      try {
        final space = await core!.call('space', family: id);
        if (mounted && space is Map && space['capacity'] != null) {
          setState(
            () => quota[id] =
                '可用 ${sizeText(space['available'] ?? 0)} / ${sizeText(space['capacity'])}',
          );
        }
      } catch (_) {
        /* Quota is optional. */
      }
    }
  }

  void open(String id, String dir) {
    setState(() => transferView = false);
    run('正在读取文件', () => load(id, dir));
  }

  Future<void> upload() async {
    await uploadFiles(await openFiles());
  }

  void notice(String text) {
    final wide = MediaQuery.sizeOf(context).width >= 780;
    ScaffoldMessenger.of(context).showSnackBar(
      SnackBar(
        behavior: SnackBarBehavior.floating,
        margin: EdgeInsets.fromLTRB(wide ? 220 : 12, 0, 12, 12),
        showCloseIcon: true,
        content: Text(text, maxLines: 3, overflow: TextOverflow.ellipsis),
      ),
    );
  }

  Future<void> download(String name) async {
    final target = await getSaveLocation(
      suggestedName: name.replaceAll(RegExp(r'[<>:"/\\|?*\x00-\x1f]'), '_'),
    );
    if (target == null || !mounted) return;
    final entry = rows.singleWhere((e) => e['Name'] == name);
    await enqueue([downloadSpec(entry, target.path)]);
  }

  Future<void> mkdir([Map? entry]) async {
    String value = entry?['Name'] ?? '';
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
            title: Text(entry == null ? '新建文件夹' : '重命名'),
            content: TextFormField(
              initialValue: value,
              autofocus: true,
              maxLength: 128,
              onChanged: (v) => update(() => value = v.trim()),
              onFieldSubmitted: (_) {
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
                child: Text(entry == null ? '创建' : '确定'),
              ),
            ],
          );
        },
      ),
    );
    if (name == null || !mounted) return;
    if (entry != null) {
      if (name == entry['Name']) return;
      await mutate('rename', [entry], target: name);
      return;
    }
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
    final colors = Theme.of(context).colorScheme;
    final visible =
        rows
            .where(
              (e) => e['Name'].toString().toLowerCase().contains(
                filter.toLowerCase(),
              ),
            )
            .toList()
          ..sort(compareEntries);
    final parts = path == '.' ? <String>[] : path.split('/');
    final sidebar = Material(
      color: colors.brightness == Brightness.dark
          ? colors.surfaceContainer
          : wash,
      child: SafeArea(
        child: Column(
          children: [
            Padding(
              padding: const EdgeInsets.symmetric(vertical: 24),
              child: FittedBox(fit: BoxFit.scaleDown, child: brand()),
            ),
            Expanded(
              child: SidebarNavigationViewport(
                padding: const EdgeInsets.symmetric(horizontal: 10),
                children: [
                  for (final s in spaces.entries)
                    ListTile(
                      shape: RoundedRectangleBorder(
                        borderRadius: BorderRadius.circular(6),
                      ),
                      selected: !transferView && s.key == family && path == '.',
                      selectedTileColor: colors.primaryContainer,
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
                  transferLink(wide),
                  ListTile(
                    leading: const Icon(Icons.delete_outline),
                    title: const Text('个人云回收站'),
                    enabled: !busy,
                    onTap: () {
                      if (!wide) Navigator.pop(context);
                      run('正在读取回收站', openRecycle);
                    },
                  ),
                  ListTile(
                    leading: const Icon(Icons.qr_code_2),
                    title: const Text('网页授权'),
                    enabled: !busy,
                    onTap: () {
                      if (!wide) Navigator.pop(context);
                      run('正在授权', () async {
                        if (await authorizeWeb(renew: true) && mounted)
                          notice('网页授权成功');
                      });
                    },
                  ),
                  ListTile(
                    leading: const Icon(Icons.settings_outlined),
                    title: const Text('传输设置'),
                    enabled: !busy,
                    onTap: () {
                      if (!wide) Navigator.pop(context);
                      transferSettings();
                    },
                  ),
                  ...places(wide),
                  ListTile(
                    leading: const Icon(Icons.storage_outlined),
                    title: Text(
                      disk == null ? '虚拟磁盘' : "只读磁盘 ${disk!['Letter']}:",
                    ),
                    enabled: !busy,
                    onTap: () {
                      if (!wide) Navigator.pop(context);
                      run('正在管理虚拟磁盘', diskSettings);
                    },
                  ),
                  ListTile(
                    leading: const Icon(Icons.backup_outlined),
                    title: const Text('备份与同步'),
                    enabled: !busy,
                    onTap: () {
                      if (!wide) Navigator.pop(context);
                      run('正在读取备份规则', backupSettings);
                    },
                  ),
                  ListTile(
                    leading: const Icon(Icons.desktop_windows_outlined),
                    title: const Text('Windows 设置'),
                    enabled: !busy,
                    onTap: () {
                      if (!wide) Navigator.pop(context);
                      run('正在读取设置', windowsSettings);
                    },
                  ),
                ],
              ),
            ),
            accountTile(wide),
          ],
        ),
      ),
    );
    return Scaffold(
      drawer: wide ? null : Drawer(child: sidebar),
      body: Row(
        children: [
          if (wide) SizedBox(width: 208, child: sidebar),
          if (transferView)
            Expanded(child: transferPanel(wide))
          else
            Expanded(
              child: Column(
                children: [
                  Padding(
                    padding: const EdgeInsets.fromLTRB(12, 16, 12, 8),
                    child: Row(
                      children: [
                        if (!wide) const DrawerButton(),
                        for (final stack in [back, forward])
                          IconButton(
                            tooltip: stack == back ? '后退' : '前进',
                            onPressed: busy || stack.isEmpty
                                ? null
                                : () => run(
                                    '正在读取文件',
                                    () => load(
                                      stack.last.$1,
                                      stack.last.$2,
                                      step: stack == back ? -1 : 1,
                                    ),
                                  ),
                            icon: Icon(
                              stack == back
                                  ? Icons.arrow_back
                                  : Icons.arrow_forward,
                            ),
                          ),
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
                        if (path != '.') pinButton((family, path)),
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
                        MenuAnchor(
                          menuChildren: [
                            MenuItemButton(
                              leadingIcon: const Icon(Icons.upload_file),
                              onPressed: () => run('正在上传', upload),
                              child: const Text('上传文件'),
                            ),
                            MenuItemButton(
                              leadingIcon: const Icon(
                                Icons.drive_folder_upload_outlined,
                              ),
                              onPressed: () => run('正在扫描文件夹', uploadFolder),
                              child: const Text('上传文件夹'),
                            ),
                            MenuItemButton(
                              leadingIcon: const Icon(Icons.code),
                              onPressed: () => run(
                                '正在预览源码目录',
                                () => uploadFolder(sourceOnly: true),
                              ),
                              child: const Text('上传文件夹（只传源码）'),
                            ),
                          ],
                          builder: (_, menu, _) => FilledButton.icon(
                            onPressed: busy
                                ? null
                                : () =>
                                      menu.isOpen ? menu.close() : menu.open(),
                            icon: const Icon(Icons.upload),
                            label: const Row(
                              mainAxisSize: MainAxisSize.min,
                              children: [
                                Text('上传'),
                                Icon(Icons.arrow_drop_down, size: 18),
                              ],
                            ),
                          ),
                        ),
                        IconButton(
                          tooltip: '新建文件夹',
                          onPressed: busy ? null : () => run('正在创建文件夹', mkdir),
                          icon: const Icon(Icons.create_new_folder_outlined),
                        ),
                        if (MediaQuery.sizeOf(context).width >= 960)
                          ...actionButtons(),
                        IconButton(
                          tooltip: grid ? '列表视图' : '网格视图',
                          onPressed: () {
                            setState(() => grid = !grid);
                            saveView();
                          },
                          icon: Icon(
                            grid ? Icons.view_list_outlined : Icons.grid_view,
                          ),
                        ),
                        PopupMenuButton<String>(
                          tooltip: '更多操作',
                          enabled: !busy,
                          itemBuilder: (_) => menuItems(),
                          onSelected: perform,
                        ),
                        Expanded(
                          child: ConstrainedBox(
                            constraints: const BoxConstraints(maxWidth: 270),
                            child: TextField(
                              controller: query,
                              key: ValueKey((family, path)),
                              onChanged: (v) => setState(() {
                                filter = v;
                                clearSelection();
                              }),
                              onSubmitted: (_) => searchTree(),
                              decoration: InputDecoration(
                                isDense: true,
                                prefixIcon: IconButton(
                                  tooltip: '搜索此处及子文件夹',
                                  onPressed: busy || filter.trim().isEmpty
                                      ? null
                                      : searchTree,
                                  icon: const Icon(Icons.manage_search),
                                ),
                                hintText: '搜索当前目录',
                                suffixIcon: PopupMenuButton<String>(
                                  tooltip: '搜索范围',
                                  enabled: !busy && filter.trim().isNotEmpty,
                                  icon: const Icon(Icons.arrow_drop_down),
                                  onSelected: (scope) =>
                                      searchTree(scope: scope),
                                  itemBuilder: (_) => const [
                                    PopupMenuItem(
                                      value: 'here',
                                      child: Text('此处及子文件夹'),
                                    ),
                                    PopupMenuItem(
                                      value: 'drive',
                                      child: Text('当前云盘'),
                                    ),
                                    PopupMenuItem(
                                      value: 'all',
                                      child: Text('所有云盘'),
                                    ),
                                  ],
                                ),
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
                      leading: const Icon(
                        Icons.error_outline,
                        color: Colors.red,
                      ),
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
                  Expanded(child: filePanel(visible, wide)),
                  const Divider(height: 1),
                  ListTile(
                    dense: true,
                    title: Text(
                      busy
                          ? activity
                          : '${visible.length} 项    已选 ${selected.length} 项',
                      maxLines: 1,
                      overflow: TextOverflow.ellipsis,
                    ),
                    trailing: wide ? Text(quota[family] ?? '') : null,
                  ),
                ],
              ),
            ),
        ],
      ),
    );
  }
}
