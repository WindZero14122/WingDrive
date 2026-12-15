part of 'main.dart';

typedef Place = (String, String);

extension Places on _DriveState {
  Future<void> savePlaces(List<Place> next) async {
    await core!.call(
      'savePins',
      options: {
        'pins': [
          for (final p in next) {'Family': p.$1, 'Path': p.$2},
        ],
      },
    );
    if (mounted)
      update(() {
        pins
          ..clear()
          ..addAll(next);
      });
  }

  Future<void> relocate(String op, List<Map> items, String target) async {
    final dirs = items
        .where((e) => e['Dir'])
        .map((e) => e['Name'] as String)
        .toSet();
    if (dirs.isEmpty) return;
    List<Place> remap(List<Place> source) {
      final result = <Place>[];
      for (final p in source) {
        final prefix = path == '.' ? '' : '$path/';
        if (p.$1 != family || !p.$2.startsWith(prefix)) {
          result.add(p);
          continue;
        }
        final name = p.$2.substring(prefix.length).split('/').first;
        if (!dirs.contains(name)) {
          result.add(p);
          continue;
        }
        if (op == 'delete') continue;
        final to = op == 'rename' ? child(path, target) : child(target, name);
        result.add((family, to + p.$2.substring(prefix.length + name.length)));
      }
      return result;
    }

    for (final list in [recent, back, forward]) {
      final next = remap(list);
      list
        ..clear()
        ..addAll(next);
    }
    final next = remap(pins).toSet().toList();
    if (next.length == pins.length && next.every(pins.contains)) return;
    try {
      await savePlaces(next);
    } catch (_) {
      if (mounted) notice('云盘操作已完成，收藏路径未能同步，请重新打开客户端检查');
    }
  }

  Widget pinButton(Place p, {bool side = false}) {
    final saved = pins.contains(p);
    return IconButton(
      tooltip: saved
          ? '取消收藏'
          : side
          ? '收藏此文件夹'
          : '收藏当前文件夹',
      icon: Icon(
        saved ? Icons.star : Icons.star_border,
        color: saved ? const Color(0xffcc8800) : null,
        size: 20,
      ),
      onPressed: busy
          ? null
          : () => run('正在保存收藏', () async {
              if (!saved && pins.length >= 256) throw '收藏已达 256 项，请先移除不常用的文件夹';
              await savePlaces(saved ? ([...pins]..remove(p)) : [p, ...pins]);
            }),
    );
  }

  Iterable<Widget> places(bool wide) sync* {
    for (final group in [
      pins,
      recent.where((p) => !pins.contains(p)).toList(),
    ]) {
      if (group.isEmpty) continue;
      final starred = group == pins;
      yield const Divider();
      yield Padding(
        padding: const EdgeInsets.only(left: 12),
        child: Row(
          children: [
            Expanded(
              child: Text(
                starred ? '收藏夹' : '最近访问',
                style: Theme.of(context).textTheme.labelMedium,
              ),
            ),
            if (!starred)
              IconButton(
                tooltip: '清空最近访问',
                onPressed: busy ? null : () => update(recent.clear),
                icon: const Icon(Icons.clear_all, size: 18),
              ),
          ],
        ),
      );
      for (final p in group) {
        final space = spaces[p.$1] ?? '家庭云不可用';
        yield Tooltip(
          message: '$space:/${p.$2}',
          child: ListTile(
            dense: true,
            contentPadding: const EdgeInsets.only(left: 12),
            selected: !transferView && (family, path) == p,
            selectedTileColor: Theme.of(context).colorScheme.primaryContainer,
            title: Text(
              p.$2.split('/').last,
              maxLines: 1,
              overflow: TextOverflow.ellipsis,
            ),
            subtitle: Text(space, maxLines: 1, overflow: TextOverflow.ellipsis),
            trailing: pinButton(p, side: true),
            onTap: busy || !spaces.containsKey(p.$1)
                ? null
                : () {
                    if (!wide) Navigator.pop(context);
                    open(p.$1, p.$2);
                  },
          ),
        );
      }
    }
  }

  void searchTree() {
    final term = filter.trim();
    if (term.isEmpty || busy) return;
    run('正在搜索', () async {
      final result = await showDialog<Place>(
        context: context,
        barrierDismissible: false,
        builder: (_) => _TreeSearch(
          core: core!,
          family: family,
          root: path,
          initial: rows,
          term: term,
        ),
      );
      if (result == null || !mounted) return;
      await load(family, result.$1);
      if (!mounted) return;
      update(() {
        query.clear();
        filter = '';
        if (result.$2.isNotEmpty && rows.any((e) => e['Name'] == result.$2))
          selected.add(result.$2);
      });
    });
  }
}

class _TreeSearch extends StatefulWidget {
  const _TreeSearch({
    required this.core,
    required this.family,
    required this.root,
    required this.initial,
    required this.term,
  });
  final Core core;
  final String family, root, term;
  final List initial;
  @override
  State<_TreeSearch> createState() => _TreeSearchState();
}

class _TreeSearchState extends State<_TreeSearch> {
  final queue = <String>[], seen = <String>{}, hits = <(String, Map)>[];
  int cursor = 0, failed = 0;
  bool scanning = false, stop = false;
  @override
  void initState() {
    super.initState();
    collect(widget.root, widget.initial);
    scan();
  }

  void collect(String dir, List entries) {
    for (final e in entries) {
      final String name = e['Name'];
      if (name.toLowerCase().contains(widget.term.toLowerCase()))
        hits.add((dir, e as Map));
      if (e['Dir'] && seen.add(e['ID'])) queue.add(child(dir, name));
    }
  }

  // Keep at most one request in flight on the shared desktop pipe.
  Future<void> scan() async {
    setState(() {
      scanning = true;
      stop = false;
    });
    final limit = cursor + 40;
    while (mounted && !stop && cursor < queue.length && cursor < limit) {
      final dir = queue[cursor++];
      try {
        final entries =
            await widget.core.call('list', family: widget.family, path: dir)
                as List;
        if (!mounted) return;
        collect(dir, entries);
      } catch (_) {
        failed++;
      }
      if (mounted) setState(() {});
    }
    if (mounted) setState(() => scanning = false);
  }

  @override
  Widget build(BuildContext context) => PopScope(
    canPop: !scanning,
    child: AlertDialog(
      title: Text(
        '搜索“${widget.term}”',
        maxLines: 1,
        overflow: TextOverflow.ellipsis,
      ),
      content: SizedBox(
        width: 520,
        height: 340,
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            Text(
              '${hits.length} 项匹配，已查 ${cursor + 1} 个目录${failed == 0 ? '' : '，$failed 个读取失败'}${cursor < queue.length && !scanning ? '，未查完' : ''}',
            ),
            if (scanning) const LinearProgressIndicator(),
            Expanded(
              child: hits.isEmpty
                  ? Center(child: Text(scanning ? '正在查找…' : '未找到匹配项'))
                  : ListView.builder(
                      itemCount: hits.length,
                      itemBuilder: (_, i) {
                        final (dir, e) = hits[i];
                        final String name = e['Name'];
                        final bool folder = e['Dir'];
                        return ListTile(
                          enabled: !scanning,
                          leading: Icon(
                            folder ? Icons.folder : Icons.description_outlined,
                          ),
                          title: Text(
                            name,
                            maxLines: 1,
                            overflow: TextOverflow.ellipsis,
                          ),
                          subtitle: Text(
                            dir == '.' ? '/' : '/$dir',
                            maxLines: 1,
                            overflow: TextOverflow.ellipsis,
                          ),
                          trailing: Tooltip(
                            message: folder ? '打开文件夹' : '打开所在目录',
                            child: const Icon(Icons.folder_open),
                          ),
                          onTap: () => Navigator.pop(
                            context,
                            folder ? (child(dir, name), '') : (dir, name),
                          ),
                        );
                      },
                    ),
            ),
          ],
        ),
      ),
      actions: [
        if (scanning)
          TextButton(
            onPressed: stop ? null : () => setState(() => stop = true),
            child: Text(stop ? '正在停止…' : '停止搜索'),
          )
        else ...[
          TextButton(
            onPressed: () => Navigator.pop(context),
            child: const Text('关闭'),
          ),
          if (cursor < queue.length)
            FilledButton(onPressed: scan, child: const Text('继续搜索')),
        ],
      ],
    ),
  );
}
