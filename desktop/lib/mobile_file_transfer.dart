part of 'mobile.dart';

typedef _TransferTarget = ({String family, String path, String id});

extension _BrowserFileTransfer on _BrowserState {
  Future<void> showEntryActions(Map row) async {
    final source = currentSpaceAction();
    final name = row['Name'], id = row['ID'], isDir = row['Dir'];
    if (source == null ||
        name is! String ||
        !_safeDownloadLeaf(name) ||
        id is! String ||
        id.isEmpty ||
        isDir is! bool) {
      return;
    }
    final revision = entries;
    bool sameSelection() =>
        source.isCurrent() &&
        identical(entries, revision) &&
        entries.contains(row) &&
        row['Name'] == name &&
        row['ID'] == id &&
        row['Dir'] == isDir &&
        entries
                .whereType<Map>()
                .where((item) => item['ID'] == id && item['Dir'] == isDir)
                .take(2)
                .length ==
            1;
    if (!sameSelection()) return;
    final action = _SpaceAction(
      source.client,
      source.family,
      source.directory,
      sameSelection,
    );
    String? capturedOwner;
    await run(() async {
      capturedOwner = await action.account();
    });
    final owner = capturedOwner;
    if (!mounted || owner == null || !action.isCurrent()) return;
    final choice = await showModalBottomSheet<String>(
      context: context,
      showDragHandle: true,
      builder: (context) => SafeArea(
        child: Column(
          mainAxisSize: MainAxisSize.min,
          children: [
            Padding(
              padding: const EdgeInsets.fromLTRB(16, 4, 16, 8),
              child: Semantics(
                header: true,
                child: Text(
                  '所选项目：$name',
                  maxLines: 2,
                  overflow: TextOverflow.ellipsis,
                ),
              ),
            ),
            ListTile(
              title: const Text('重命名'),
              onTap: () => Navigator.pop(context, 'rename'),
            ),
            ListTile(
              title: const Text('复制到…'),
              onTap: () => Navigator.pop(context, 'copy'),
            ),
            ListTile(
              title: const Text('移动到…'),
              onTap: () => Navigator.pop(context, 'move'),
            ),
          ],
        ),
      ),
    );
    if (!mounted || choice == null || !action.isCurrent()) return;
    if (choice == 'rename') {
      await changeSpaceEntry(row, action, owner);
    } else {
      await _transferEntry(action, owner, name, id, move: choice == 'move');
    }
  }

  Future<void> _transferEntry(
    _SpaceAction action,
    String owner,
    String name,
    String id, {
    required bool move,
  }) async {
    if (!action.isCurrent()) return;
    var completed = false;
    await run(() async {
      await action.check(owner);
      final choices = await _transferSpaces(
        action,
        move: move,
        sourceLabel: spaces[action.family],
      );
      await action.check(owner);
      if (!mounted || !action.isCurrent()) return;
      final target = await Navigator.of(context).push<_TransferTarget>(
        MaterialPageRoute(
          builder: (_) => _TransferPicker(action, owner, name, move, choices),
        ),
      );
      if (target == null || !action.isCurrent()) return;
      await action.check(owner);
      if (!choices.containsKey(target.family) ||
          (move && target.family != action.family) ||
          (action.family.isNotEmpty &&
              target.family.isNotEmpty &&
              target.family != action.family))
        return;
      final transfer = (owner, action.family, id, target.family, target.id);
      if (unconfirmedFileTransfers.contains(transfer)) {
        throw '上一次操作尚未确认，本次会话不会重复提交。请刷新相关目录核对。';
      }
      if (unconfirmedFileTransfers.length >= 128) {
        throw '待核对的操作过多，未提交。请刷新相关目录核对。';
      }
      unconfirmedFileTransfers.add(transfer);
      try {
        await action.client
            .call(
              move ? 'moveChecked' : 'copyChecked',
              family: action.family,
              path: action.directory,
              options: {
                'ExpectedAccount': owner,
                'ExpectedTargetID': target.id,
                'TargetFamily': target.family,
                'Target': target.path,
                'Selected': [
                  {'Name': name, 'ID': id},
                ],
              },
            )
            .timeout(const Duration(seconds: 50));
      } catch (_) {
        throw '未收到确认。请先刷新相关目录核对，不要直接重试。';
      }
      if (action.isCurrent()) unconfirmedFileTransfers.remove(transfer);
      completed = true;
    });
    if (completed && action.isCurrent())
      await load(action.family, action.directory);
  }
}

Future<Map<String, String>> _transferSpaces(
  _SpaceAction action, {
  required bool move,
  String? sourceLabel,
}) async {
  final choices = <String, String>{};
  if (!move || action.family.isEmpty) choices[''] = '个人云';
  if (move && action.family.isEmpty) return choices;
  final data = await action.client.call('families').timeout(_downloadDeadline);
  if (data is! List) throw '无法确认家庭云。';
  final families = <String, String>{};
  for (final row in data.whereType<Map>()) {
    final key = row['familyId'], label = row['remarkName'];
    if (key is! int && key is! String) continue;
    final id = key.toString();
    if (id.isEmpty || families.containsKey(id)) throw '无法确认家庭云。';
    families[id] = label is String && label.trim().isNotEmpty
        ? label
        : '家庭云 $id';
  }
  if (action.family.isNotEmpty) {
    if (!families.containsKey(action.family)) throw '原家庭云不可用，未执行操作。';
    choices[action.family] = sourceLabel ?? families[action.family]!;
  } else if (!move) {
    for (final entry in families.entries) {
      final ambiguous =
          entry.value == '个人云' ||
          families.values.where((label) => label == entry.value).length > 1;
      choices[entry.key] = ambiguous
          ? '${entry.value}（家庭 ${entry.key}）'
          : entry.value;
    }
  }
  return choices;
}

class _TransferPicker extends StatefulWidget {
  const _TransferPicker(
    this.action,
    this.owner,
    this.name,
    this.move,
    this.spaces,
  );
  final _SpaceAction action;
  final String owner, name;
  final bool move;
  final Map<String, String> spaces;
  @override
  State<_TransferPicker> createState() => _TransferPickerState();
}

class _TransferPickerState extends State<_TransferPicker> {
  String? family;
  String path = '.';
  Future<(_TransferTarget, List<Map>)?>? loaded;
  bool confirming = false;

  void browse(String targetFamily, String targetPath, [String? expected]) {
    if (confirming) return;
    setState(() {
      family = targetFamily;
      path = targetPath;
      loaded = readDirectory(targetFamily, targetPath, expected)
          .then<(_TransferTarget, List<Map>)?>(
            (rows) => rows,
            onError: (Object _, StackTrace __) => null,
          );
    });
  }

  Future<(_TransferTarget, List<Map>)> readDirectory(
    String family,
    String path,
    String? expected,
  ) async {
    final action = widget.action;
    await action.check(widget.owner);
    final result = await action.client
        .call(
          'directoryIdentity',
          family: family,
          path: path,
          options: {'ExpectedAccount': widget.owner},
        )
        .timeout(_downloadDeadline);
    if (result is! Map ||
        result['Family'] != family ||
        result['Path'] != path ||
        result['ID'] is! String ||
        (result['ID'] as String).isEmpty ||
        (expected != null && expected != result['ID']))
      throw const FormatException();
    final rows = result['Items'];
    await action.check(widget.owner);
    if (rows is! List || rows.any((item) => item is! Map))
      throw const FormatException();
    return (
      (family: family, path: path, id: result['ID'] as String),
      rows.cast<Map>(),
    );
  }

  String describe(String family, String path) =>
      '${widget.spaces[family]} · /${path == '.' ? '' : path}';
  String get verb => widget.move ? '移动' : '复制';

  Future<void> confirm(_TransferTarget target) async {
    if (confirming || !widget.action.isCurrent()) return;
    setState(() => confirming = true);
    var accepted = false;
    final approved = await showDialog<bool>(
      context: context,
      builder: (context) => AlertDialog(
        title: Text('确认$verb'),
        content: Text(
          '项目：${widget.name}\n来源：${describe(widget.action.family, widget.action.directory)}\n目标：${describe(target.family, target.path)}',
        ),
        actions: [
          TextButton(
            onPressed: () => Navigator.pop(context),
            child: const Text('取消'),
          ),
          FilledButton(
            onPressed: () {
              if (accepted) return;
              accepted = true;
              Navigator.pop(context, true);
            },
            child: Text('确认$verb'),
          ),
        ],
      ),
    );
    if (!mounted) return;
    if (approved == true && widget.action.isCurrent()) {
      Navigator.pop(context, target);
    } else {
      setState(() => confirming = false);
    }
  }

  @override
  Widget build(BuildContext context) => Scaffold(
    appBar: AppBar(title: Text('选择${verb}目标')),
    body: SafeArea(
      child: Column(
        children: [
          if (family != null)
            ListTile(
              leading: path == '.'
                  ? null
                  : IconButton(
                      tooltip: '上一级目录',
                      onPressed: confirming
                          ? null
                          : () => browse(
                              family!,
                              path.contains('/')
                                  ? path.substring(0, path.lastIndexOf('/'))
                                  : '.',
                            ),
                      icon: const Icon(Icons.arrow_upward),
                    ),
              title: Text(describe(family!, path)),
              trailing: TextButton(
                onPressed: confirming
                    ? null
                    : () => setState(() {
                        family = null;
                        loaded = null;
                      }),
                child: const Text('换空间'),
              ),
            ),
          Expanded(
            child: loaded == null
                ? ListView(
                    children: [
                      for (final space in widget.spaces.entries)
                        ListTile(
                          leading: const Icon(Icons.cloud_outlined),
                          title: Text(space.value),
                          onTap: () => browse(space.key, '.'),
                        ),
                    ],
                  )
                : FutureBuilder<(_TransferTarget, List<Map>)?>(
                    future: loaded,
                    builder: (context, snapshot) {
                      if (snapshot.connectionState != ConnectionState.done)
                        return const Center(child: CircularProgressIndicator());
                      final data = snapshot.data;
                      if (data == null)
                        return const Center(child: Text('无法确认此目录。请选择另一个位置。'));
                      final (target, entries) = data;
                      final same = target.family == widget.action.family;
                      final source = widget.action.directory == '.'
                          ? widget.name
                          : '${widget.action.directory}/${widget.name}';
                      final unsafe =
                          (same &&
                              (target.path == widget.action.directory ||
                                  target.path == source ||
                                  target.path.startsWith('$source/'))) ||
                          entries.any(
                            (r) =>
                                r['Name'] is String &&
                                (r['Name'] as String).toLowerCase() ==
                                    widget.name.toLowerCase(),
                          );
                      return ListView(
                        children: [
                          if (unsafe)
                            const ListTile(
                              title: Text('不能选择原目录、项目内部或已有同名项目的目录。'),
                            )
                          else
                            ListTile(
                              title: Text('$verb到此处'),
                              enabled: !confirming,
                              onTap: () => confirm(target),
                            ),
                          for (final row in entries)
                            if (row['Dir'] == true &&
                                row['Name'] is String &&
                                _safeDownloadLeaf(row['Name'] as String) &&
                                row['ID'] is String &&
                                (row['ID'] as String).isNotEmpty)
                              ListTile(
                                leading: const Icon(Icons.folder_outlined),
                                title: Text(row['Name'] as String),
                                onTap: () => browse(
                                  target.family,
                                  target.path == '.'
                                      ? row['Name'] as String
                                      : '${target.path}/${row['Name']}',
                                  row['ID'] as String,
                                ),
                              ),
                        ],
                      );
                    },
                  ),
          ),
        ],
      ),
    ),
  );
}
