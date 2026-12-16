part of 'main.dart';

const commands = {
  'download': ('下载', Icons.download_outlined),
  'rename': ('重命名', Icons.drive_file_rename_outline),
  'copy': ('复制到', Icons.copy_outlined),
  'move': ('移动到', Icons.drive_file_move_outline),
  'delete': ('删除', Icons.delete_outline),
  'path': ('复制路径', Icons.link),
  'info': ('属性', Icons.info_outline),
  'preview': ('预览', Icons.visibility_outlined),
  'share': ('创建私密分享', Icons.share_outlined),
  'import': ('转存分享', Icons.add_link),
};

extension Explorer on _DriveState {
  Widget filePanel(List visible, bool wide) {
    final colors = Theme.of(context).colorScheme;
    void select(int i, {bool toggle = false}) {
      filesFocus.requestFocus();
      final keys = HardwareKeyboard.instance;
      final start = visible.indexWhere((e) => e['Name'] == anchor);
      final String name = visible[i]['Name'];
      update(() {
        if (keys.isShiftPressed && start >= 0) {
          if (!keys.isControlPressed) selected.clear();
          for (
            int n = start < i ? start : i;
            n <= (start < i ? i : start);
            n++
          ) {
            selected.add(visible[n]['Name']);
          }
        } else {
          anchor = name;
          if (!keys.isControlPressed && !toggle) selected.clear();
          if (!selected.add(name)) selected.remove(name);
        }
      });
    }

    void launch(Map e) {
      if (busy) return;
      if (e['Dir']) {
        open(family, child(path, e['Name']));
      } else if (previewKind(e) != null) {
        showPreview(e, visible);
      } else {
        run('正在下载', () => download(e['Name']));
      }
    }

    Widget heading(String key, String label) => InkWell(
      onTap: () {
        update(() {
          ascending = key != sortKey || !ascending;
          sortKey = key;
        });
        saveView();
      },
      child: Row(
        children: [
          Text(label),
          if (sortKey == key)
            Icon(
              ascending ? Icons.arrow_upward : Icons.arrow_downward,
              size: 15,
            ),
        ],
      ),
    );
    Widget tile(BuildContext ctx, int i) {
      final e = visible[i];
      final String name = e['Name'];
      final bool dir = e['Dir'];
      final checked = selected.contains(name);
      final icon = Icon(
        dir
            ? Icons.folder
            : switch (previewKind(e)) {
                'image' => Icons.image_outlined,
                'pdf' => Icons.picture_as_pdf_outlined,
                'text' => Icons.article_outlined,
                _ => Icons.insert_drive_file_outlined,
              },
        size: grid ? 42 : 23,
        color: dir ? const Color(0xffe5a729) : colors.primary,
      );
      final title = Tooltip(
        message: name,
        child: Text(
          name,
          maxLines: grid ? 2 : 1,
          textAlign: grid ? TextAlign.center : TextAlign.start,
          overflow: TextOverflow.ellipsis,
        ),
      );
      return Material(
        color: checked ? colors.primaryContainer : Colors.transparent,
        child: InkWell(
          onTap: busy ? null : () => select(i),
          onDoubleTap: busy ? null : () => launch(e),
          onSecondaryTapUp: busy
              ? null
              : (details) async {
                  if (!checked) {
                    update(() {
                      clearSelection();
                      selected.add(name);
                      anchor = name;
                    });
                  }
                  final pos = details.globalPosition;
                  final op = await showMenu<String>(
                    context: context,
                    position: RelativeRect.fromRect(
                      pos & Size.zero,
                      Offset.zero & MediaQuery.sizeOf(context),
                    ),
                    items: menuItems(),
                  );
                  if (mounted && op != null) perform(op);
                },
          child: grid
              ? Column(
                  mainAxisAlignment: MainAxisAlignment.center,
                  children: [
                    if (previewKind(e) == 'image' &&
                        e['Size'] <= 6 * 1024 * 1024)
                      _Thumb(
                        key: ObjectKey(e),
                        fallback: icon,
                        load: (alive) => queueThumb(e, alive),
                      )
                    else
                      icon,
                    const SizedBox(height: 6),
                    title,
                  ],
                )
              : Row(
                  children: [
                    Checkbox(
                      value: checked,
                      onChanged: busy ? null : (_) => select(i, toggle: true),
                    ),
                    icon,
                    const SizedBox(width: 10),
                    Expanded(child: title),
                    if (wide) ...[
                      SizedBox(
                        width: sizeWidth,
                        child: Text(
                          dir ? '' : sizeText(e['Size']),
                          overflow: TextOverflow.ellipsis,
                        ),
                      ),
                      SizedBox(
                        width: 168,
                        child: Text(
                          e['Modified'],
                          overflow: TextOverflow.ellipsis,
                        ),
                      ),
                    ],
                    IconButton(
                      tooltip: dir ? '打开' : '下载文件',
                      onPressed: busy
                          ? null
                          : () => dir
                                ? launch(e)
                                : run('正在下载', () => download(name)),
                      icon: Icon(
                        dir ? Icons.chevron_right : Icons.download_outlined,
                        size: 19,
                      ),
                    ),
                  ],
                ),
        ),
      );
    }

    final content = Focus(
      focusNode: filesFocus,
      onKeyEvent: (_, event) {
        if (event is! KeyDownEvent || busy) return KeyEventResult.ignored;
        final k = event.logicalKey;
        if (k == LogicalKeyboardKey.keyA &&
            HardwareKeyboard.instance.isControlPressed) {
          update(() {
            for (final e in visible) {
              selected.add(e['Name']);
            }
          });
        } else if (k == LogicalKeyboardKey.escape) {
          update(clearSelection);
        } else if (k == LogicalKeyboardKey.f2) {
          perform('rename');
        } else if (k == LogicalKeyboardKey.delete) {
          perform('delete');
        } else if (k == LogicalKeyboardKey.enter && selected.length == 1) {
          launch(chosen.single);
        } else {
          return KeyEventResult.ignored;
        }
        return KeyEventResult.handled;
      },
      child: Column(
        children: [
          ColoredBox(
            color: colors.surfaceContainerLow,
            child: SizedBox(
              height: 40,
              child: Row(
                children: [
                  Checkbox(
                    tristate: true,
                    value: selected.isEmpty
                        ? false
                        : selected.length == visible.length
                        ? true
                        : null,
                    onChanged: busy || visible.isEmpty
                        ? null
                        : (_) {
                            filesFocus.requestFocus();
                            update(() {
                              final all = selected.length == visible.length;
                              clearSelection();
                              if (!all) {
                                for (final e in visible) {
                                  selected.add(e['Name']);
                                }
                              }
                            });
                          },
                  ),
                  Expanded(child: heading('Name', '名称')),
                  if (wide)
                    MouseRegion(
                      cursor: SystemMouseCursors.resizeColumn,
                      child: GestureDetector(
                        behavior: HitTestBehavior.opaque,
                        onHorizontalDragEnd: (_) => saveView(),
                        onHorizontalDragUpdate: (d) => update(
                          () => sizeWidth = (sizeWidth - d.delta.dx).clamp(
                            80,
                            180,
                          ),
                        ),
                        child: const SizedBox(
                          width: 14,
                          child: VerticalDivider(indent: 9, endIndent: 9),
                        ),
                      ),
                    ),
                  SizedBox(
                    width: wide ? sizeWidth : 70,
                    child: heading('Size', '大小'),
                  ),
                  SizedBox(
                    width: wide ? 208 : 110,
                    child: heading('Modified', '修改时间'),
                  ),
                ],
              ),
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
                : _Marquee(
                    key: ValueKey((
                      family,
                      path,
                      grid,
                      filter,
                      sortKey,
                      ascending,
                    )),
                    grid: grid,
                    enabled: !busy,
                    entries: visible,
                    tile: tile,
                    selected: selected,
                    focus: filesFocus,
                    change: (names) => update(() {
                      clearSelection();
                      selected.addAll(names);
                      anchor = selected.lastOrNull;
                    }),
                  ),
          ),
        ],
      ),
    );
    if (!widget.native) return content;
    return DropTarget(
      onDragEntered: (_) {
        if (!busy) update(() => dragging = true);
      },
      onDragExited: (_) => update(() => dragging = false),
      onDragDone: (d) {
        update(() => dragging = false);
        if (ModalRoute.of(context)?.isCurrent == true)
          run('正在上传', () => uploadFiles(d.files));
      },
      child: Stack(
        fit: StackFit.expand,
        children: [
          content,
          if (dragging)
            IgnorePointer(
              child: ColoredBox(
                color: colors.primaryContainer.withValues(alpha: 0.94),
                child: const Center(
                  child: Icon(Icons.cloud_upload_outlined, size: 56),
                ),
              ),
            ),
        ],
      ),
    );
  }

  void clearSelection() {
    selected.clear();
    anchor = null;
  }

  List<Map> get chosen =>
      rows.where((e) => selected.contains(e['Name'])).cast<Map>().toList();
  int compareEntries(dynamic a, dynamic b) {
    if (a['Dir'] != b['Dir']) return a['Dir'] ? -1 : 1;
    final int c = sortKey == 'Size'
        ? (a['Size'] ?? 0).compareTo(b['Size'] ?? 0)
        : a[sortKey].toString().toLowerCase().compareTo(
            b[sortKey].toString().toLowerCase(),
          );
    return ascending ? c : -c;
  }

  Future<void> mutate(
    String op,
    List<Map> items, {
    String target = '',
    String? dest,
  }) async {
    await core!.call(
      op,
      family: family,
      path: path,
      options: {
        'selected': [
          for (final e in items) {'Name': e['Name'], 'ID': e['ID']},
        ],
        'target': target,
        'targetFamily': dest ?? family,
      },
    );
    if (!mounted) return;
    quota.remove(dest ?? family);
    if (op == 'rename' || op == 'move' || op == 'delete')
      await relocate(op, items, target);
    if (!mounted) return;
    await load(family, path);
    if (mounted) notice('${commands[op]!.$1}操作完成，共 ${items.length} 项');
  }

  bool enabled(String op) => switch (op) {
    'share' => family.isEmpty && selected.length == 1,
    'import' => family.isEmpty,
    'preview' => selected.length == 1 && previewKind(chosen.single) != null,
    'path' => true,
    'info' || 'rename' => selected.length == 1,
    _ => selected.isNotEmpty,
  };
  Iterable<Widget> actionButtons() sync* {
    for (final key in commands.keys.take(5)) {
      final cmd = commands[key]!;
      yield IconButton(
        tooltip: cmd.$1,
        icon: Icon(cmd.$2, size: 20),
        onPressed: busy || !enabled(key) ? null : () => perform(key),
      );
    }
  }

  List<PopupMenuEntry<String>> menuItems() => [
    for (final c in commands.entries)
      if (family.isEmpty || !{'share', 'import'}.contains(c.key))
        PopupMenuItem(
          value: c.key,
          enabled: enabled(c.key),
          child: Row(
            children: [
              Icon(c.value.$2, size: 19),
              const SizedBox(width: 12),
              Text(c.value.$1),
            ],
          ),
        ),
  ];
  void perform(String op) {
    if (busy || !enabled(op)) return;
    final items = chosen;
    if (op == 'preview') {
      showPreview(
        items.single,
        rows
            .where(
              (e) => e['Name'].toString().toLowerCase().contains(
                filter.toLowerCase(),
              ),
            )
            .toList()
          ..sort(compareEntries),
      );
      return;
    }
    final base = '${spaces[family] ?? family}:/${path == '.' ? '' : '$path/'}';
    run('正在处理所选项目', () async {
      switch (op) {
        case 'share':
          return createShare(items.single);
        case 'import':
          return importShare();
        case 'download':
          return downloadFiles(items);
        case 'rename':
          return mkdir(items.single);
        case 'path':
          await Clipboard.setData(
            ClipboardData(
              text: items.isEmpty
                  ? base
                  : items.map((e) => '$base${e['Name']}').join('\r\n'),
            ),
          );
          if (mounted) notice('已复制路径');
          return;
        case 'info':
          final e = items.single;
          await showDialog<void>(
            context: context,
            builder: (ctx) => AlertDialog(
              title: const Text('属性'),
              content: SelectableText(
                '$base${e['Name']}\n\n${e['Dir'] ? '文件夹' : sizeText(e['Size'])}\n修改时间：${e['Modified']}',
              ),
              actions: [
                TextButton(
                  onPressed: () => Navigator.pop(ctx),
                  child: const Text('关闭'),
                ),
              ],
            ),
          );
          return;
        case 'delete':
          final ok = await showDialog<bool>(
            context: context,
            builder: (ctx) => AlertDialog(
              title: Text('从云盘删除 ${items.length} 项？'),
              scrollable: true,
              content: Text(
                '$base\n\n${items.map((e) => e['Name']).join('\n')}${items.any((e) => e['Dir']) ? '\n\n文件夹中的所有内容也会被删除。' : ''}',
              ),
              actions: [
                TextButton(
                  autofocus: true,
                  onPressed: () => Navigator.pop(ctx),
                  child: const Text('取消'),
                ),
                FilledButton(
                  style: FilledButton.styleFrom(
                    backgroundColor: Theme.of(ctx).colorScheme.error,
                  ),
                  onPressed: () => Navigator.pop(ctx, true),
                  child: const Text('确认删除'),
                ),
              ],
            ),
          );
          if (ok == true && mounted) await mutate(op, items);
          return;
        case 'copy':
        case 'move':
          final dest = await destination(op, items);
          if (dest != null && mounted)
            await mutate(op, items, target: dest.$2, dest: dest.$1);
      }
    });
  }

  Future<(String, String)?> destination(String op, List<Map> items) {
    final upload = op == 'upload' || op == 'backup';
    final action = op == 'backup'
        ? '备份到'
        : upload
        ? '上传到'
        : commands[op]!.$1;
    var id = family, dir = path;
    Future<dynamic> read() => core!.call('list', family: id, path: dir);
    var pending = read();
    return showDialog<(String, String)>(
      context: context,
      builder: (ctx) => StatefulBuilder(
        builder: (ctx, rebuild) {
          void go(String space, String folder) => rebuild(() {
            id = space;
            dir = folder;
            pending = read();
          });
          final allowed =
              upload ||
              id != family ||
              dir != path &&
                  !items.any((e) {
                    final src = child(path, e['Name']);
                    return dir == src || dir.startsWith('$src/');
                  });
          return FutureBuilder(
            future: pending,
            builder: (ctx, snapshot) {
              final ready =
                  snapshot.connectionState == ConnectionState.done &&
                  snapshot.hasData;
              final folders = ready
                  ? (snapshot.data as List).where((e) => e['Dir']).toList()
                  : [];
              return AlertDialog(
                insetPadding: const EdgeInsets.symmetric(
                  horizontal: 16,
                  vertical: 8,
                ),
                title: Text(
                  upload
                      ? '${op == "backup" ? "备份" : "上传"} · ${accountName(accounts.first)}'
                      : '$action · ${items.length} 项',
                  maxLines: 1,
                  overflow: TextOverflow.ellipsis,
                ),
                content: SizedBox(
                  width: 420,
                  height: upload ? 390 : 310,
                  child: Column(
                    children: [
                      if (upload)
                        SizedBox(
                          height: 54,
                          child: SingleChildScrollView(
                            child: SelectableText(items.single['Local']),
                          ),
                        ),
                      DropdownButton<String>(
                        value: id,
                        isExpanded: true,
                        items: [
                          for (final s in spaces.entries)
                            if (upload ||
                                s.key == family ||
                                op == 'copy' &&
                                    (family.isEmpty || s.key.isEmpty))
                              DropdownMenuItem(
                                value: s.key,
                                child: Text(
                                  s.value,
                                  overflow: TextOverflow.ellipsis,
                                ),
                              ),
                        ],
                        onChanged: ready || snapshot.hasError
                            ? (v) => go(v!, '.')
                            : null,
                      ),
                      Row(
                        children: [
                          IconButton(
                            icon: const Icon(Icons.arrow_upward),
                            onPressed:
                                dir == '.' || !ready && !snapshot.hasError
                                ? null
                                : () => go(
                                    id,
                                    dir.contains('/')
                                        ? dir.substring(0, dir.lastIndexOf('/'))
                                        : '.',
                                  ),
                          ),
                          Expanded(
                            child: Text(
                              dir == '.' ? '/' : '/$dir',
                              overflow: TextOverflow.ellipsis,
                            ),
                          ),
                        ],
                      ),
                      Expanded(
                        child: snapshot.hasError
                            ? Center(
                                child: TextButton(
                                  onPressed: () => go(id, dir),
                                  child: const Text('读取失败，重试'),
                                ),
                              )
                            : !ready
                            ? const Center(child: CircularProgressIndicator())
                            : folders.isEmpty
                            ? const Center(child: Text('没有子文件夹'))
                            : ListView.builder(
                                itemCount: folders.length,
                                itemBuilder: (_, i) {
                                  final name = folders[i]['Name'];
                                  return ListTile(
                                    leading: const Icon(
                                      Icons.folder,
                                      color: Color(0xffe5a729),
                                    ),
                                    title: Text(
                                      name,
                                      overflow: TextOverflow.ellipsis,
                                    ),
                                    onTap: () => go(id, child(dir, name)),
                                  );
                                },
                              ),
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
                    onPressed: ready && allowed
                        ? () => Navigator.pop(ctx, (id, dir))
                        : null,
                    child: Text('${action}此处'),
                  ),
                ],
              );
            },
          );
        },
      ),
    );
  }
}
