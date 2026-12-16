part of 'main.dart';

String? previewKind(Map e) {
  if (e['Dir']) return null;
  final ext = (e['Name'] as String).split('.').last.toLowerCase();
  if (codeLanguages.containsKey(ext) || markdownExtensions.contains(ext))
    return 'text';
  return switch (ext) {
    'pdf' => 'pdf',
    'jpg' || 'jpeg' || 'png' || 'gif' => 'image',
    'mp4' ||
    'mkv' ||
    'mov' ||
    'webm' ||
    'm4v' ||
    'avi' ||
    'flv' ||
    'wmv' ||
    'mp3' ||
    'aac' ||
    'm4a' ||
    'wav' ||
    'flac' ||
    'ogg' ||
    'opus' => 'stream',
    'txt' || 'log' || 'csv' => 'text',
    _ => null,
  };
}

extension Preview on _DriveState {
  Future<Uint8List?> queueThumb(Map e, bool Function() alive) {
    final c = core!, id = family, dir = path;
    final job = thumbnails.then<Uint8List?>((_) async {
      await Future<void>.delayed(const Duration(milliseconds: 40));
      while (mounted &&
          alive() &&
          c == core &&
          grid &&
          dir == path &&
          family == id) {
        if (!busy && c.idle && ModalRoute.of(context)?.isCurrent == true) {
          try {
            return base64Decode(
              await c.call(
                'thumb',
                family: id,
                path: child(dir, e['Name']),
                options: {'ID': e['ID']},
              ),
            );
          } catch (_) {
            return null;
          }
        }
        await Future<void>.delayed(const Duration(milliseconds: 160));
      }
      return null;
    });
    thumbnails = job.then<void>((_) {});
    return job;
  }

  void showPreview(Map e, List visible) {
    final kind = previewKind(e)!;
    final entries = kind == 'image'
        ? visible.where((x) => previewKind(x) == 'image').cast<Map>().toList()
        : [e];
    showDialog<void>(
      context: context,
      builder: (_) => _Viewer(
        entries: entries,
        initial: entries.indexOf(e),
        read: (item) => core!.call(
          kind,
          family: family,
          path: child(path, item['Name']),
          options: {'ID': item['ID']},
        ),
        save: (name) => run('正在下载', () => download(name)),
      ),
    );
  }
}

class _Thumb extends StatefulWidget {
  const _Thumb({super.key, required this.fallback, required this.load});
  final Widget fallback;
  final Future<Uint8List?> Function(bool Function()) load;
  @override
  State<_Thumb> createState() => _ThumbState();
}

class _ThumbState extends State<_Thumb> {
  late final bytes = widget.load(() => mounted);
  @override
  Widget build(BuildContext context) => SizedBox(
    height: 62,
    child: FutureBuilder(
      future: bytes,
      builder: (_, s) => s.hasData
          ? Image.memory(
              s.data!,
              fit: BoxFit.contain,
              errorBuilder: (_, _, _) => widget.fallback,
            )
          : widget.fallback,
    ),
  );
}

class _Viewer extends StatefulWidget {
  const _Viewer({
    required this.entries,
    required this.initial,
    required this.read,
    required this.save,
  });
  final List<Map> entries;
  final int initial;
  final Future<dynamic> Function(Map) read;
  final void Function(String) save;
  @override
  State<_Viewer> createState() => _ViewerState();
}

class _ViewerState extends State<_Viewer> {
  late int index = widget.initial;
  bool get isPdf => previewKind(widget.entries.first) == 'pdf';
  Map get entry => widget.entries[isPdf ? 0 : index];
  late int count = widget.entries.length;
  PdfReader? pdf;
  final transform = TransformationController();
  int turns = 0;
  bool loading = false;
  String? failure, text;
  Uint8List? image;
  String? stream;
  bool truncated = false;
  bool plain = false;
  @override
  void initState() {
    super.initState();
    load(index);
  }

  @override
  void dispose() {
    pdf?.close();
    transform.dispose();
    super.dispose();
  }

  Future<void> load(int next) async {
    if (loading || next < 0 || next >= count) return;
    setState(() {
      index = next;
      loading = true;
      turns = 0;
      image = null;
      stream = null;
      text = failure = null;
      truncated = false;
      transform.value = Matrix4.identity();
    });
    try {
      final data = pdf == null ? await widget.read(entry) : null;
      if (!mounted) return;
      if (isPdf) {
        if (pdf == null) {
          pdf = PdfReader();
          count = await pdf!.open(base64Decode(data));
          if (!mounted) return;
          if (index >= count) index = 0;
        }
        image = await pdf!.page(index);
      } else if (previewKind(entry) == 'stream') {
        stream = data as String;
      } else if (data is Map) {
        text = data['text'];
        truncated = data['truncated'] == true;
      } else {
        image = base64Decode(data);
      }
    } catch (e) {
      pdf?.close();
      pdf = null;
      failure = e is String
          ? e
          : isPdf
          ? 'PDF 无法打开，请下载后查看'
          : '无法预览此文件';
    }
    if (mounted) setState(() => loading = false);
  }

  void zoom(double factor) {
    final scale = (transform.value.getMaxScaleOnAxis() * factor).clamp(
      1.0,
      8.0,
    );
    final size = canvas.currentContext?.size;
    if (size == null) return;
    final center = size.center(Offset.zero);
    final point = transform.toScene(center);
    transform.value = Matrix4.identity()
      ..translateByDouble(
        center.dx - scale * point.dx,
        center.dy - scale * point.dy,
        0,
        1,
      )
      ..scaleByDouble(scale, scale, 1, 1);
  }

  final canvas = GlobalKey();
  @override
  Widget build(BuildContext context) {
    final colors = Theme.of(context).colorScheme;
    final ext = (entry['Name'] as String).split('.').last.toLowerCase();
    final markdown = markdownExtensions.contains(ext);
    return Dialog.fullscreen(
      child: CallbackShortcuts(
        bindings: {
          const SingleActivator(LogicalKeyboardKey.arrowLeft): () =>
              load(index - 1),
          const SingleActivator(LogicalKeyboardKey.arrowRight): () =>
              load(index + 1),
        },
        child: Focus(
          autofocus: true,
          child: Column(
            children: [
              Padding(
                padding: const EdgeInsets.symmetric(horizontal: 12),
                child: Row(
                  children: [
                    Expanded(
                      child: Text(
                        entry['Name'],
                        overflow: TextOverflow.ellipsis,
                      ),
                    ),
                    if (count > 1) Text('${index + 1} / $count'),
                    if (text != null) ...[
                      if (markdown ||
                          codeLanguages.containsKey(ext) &&
                              text!.length <= 65536)
                        IconButton(
                          tooltip: plain
                              ? (markdown ? '排版预览' : '语法高亮')
                              : '查看原文',
                          icon: Icon(
                            plain ? Icons.article_outlined : Icons.code,
                          ),
                          onPressed: () => setState(() => plain = !plain),
                        ),
                      IconButton(
                        tooltip: truncated ? '复制预览部分' : '复制原文',
                        icon: const Icon(Icons.copy_outlined),
                        onPressed: () async {
                          await Clipboard.setData(ClipboardData(text: text!));
                          if (context.mounted)
                            ScaffoldMessenger.of(context).showSnackBar(
                              const SnackBar(content: Text('已复制')),
                            );
                        },
                      ),
                    ],
                    IconButton(
                      tooltip: '另存为',
                      onPressed: loading
                          ? null
                          : () {
                              Navigator.pop(context);
                              widget.save(entry['Name']);
                            },
                      icon: const Icon(Icons.download_outlined),
                    ),
                    const CloseButton(),
                  ],
                ),
              ),
              const Divider(height: 1),
              Expanded(
                child: loading
                    ? const Center(child: CircularProgressIndicator())
                    : failure != null
                    ? Center(
                        child: Column(
                          mainAxisSize: MainAxisSize.min,
                          children: [
                            Text(failure!),
                            TextButton(
                              onPressed: () => load(index),
                              child: const Text('重试'),
                            ),
                          ],
                        ),
                      )
                    : stream != null
                    ? _Playback(
                        source: stream!,
                        retry: () => load(index),
                        audio: RegExp(
                          r'\.(mp3|aac|m4a|wav|flac|ogg|opus)$',
                          caseSensitive: false,
                        ).hasMatch(entry['Name']),
                      )
                    : text != null
                    ? Column(
                        children: [
                          if (truncated) const Text('仅显示前 256 KiB'),
                          Expanded(
                            child: DocumentView(
                              source: text!,
                              extension: ext,
                              plain: plain,
                            ),
                          ),
                        ],
                      )
                    : ColoredBox(
                        color: colors.surfaceContainerLow,
                        child: InteractiveViewer(
                          key: canvas,
                          transformationController: transform,
                          maxScale: 8,
                          child: Center(
                            child: RotatedBox(
                              quarterTurns: turns,
                              child: Image.memory(
                                image!,
                                fit: BoxFit.contain,
                                errorBuilder: (_, _, _) => const Text('预览解码失败'),
                              ),
                            ),
                          ),
                        ),
                      ),
              ),
              if (isPdf || previewKind(entry) == 'image')
                Row(
                  mainAxisAlignment: MainAxisAlignment.center,
                  children: [
                    IconButton(
                      tooltip: isPdf ? '上一页' : '上一张',
                      onPressed: loading || index == 0
                          ? null
                          : () => load(index - 1),
                      icon: const Icon(Icons.chevron_left),
                    ),
                    IconButton(
                      tooltip: '缩小',
                      onPressed: image == null ? null : () => zoom(0.8),
                      icon: const Icon(Icons.zoom_out),
                    ),
                    IconButton(
                      tooltip: '适应窗口',
                      onPressed: () => transform.value = Matrix4.identity(),
                      icon: const Icon(Icons.fit_screen),
                    ),
                    IconButton(
                      tooltip: '放大',
                      onPressed: image == null ? null : () => zoom(1.25),
                      icon: const Icon(Icons.zoom_in),
                    ),
                    IconButton(
                      tooltip: '顺时针旋转',
                      onPressed: () => setState(() {
                        turns++;
                        transform.value = Matrix4.identity();
                      }),
                      icon: const Icon(Icons.rotate_right),
                    ),
                    IconButton(
                      tooltip: isPdf ? '下一页' : '下一张',
                      onPressed: loading || index + 1 >= count
                          ? null
                          : () => load(index + 1),
                      icon: const Icon(Icons.chevron_right),
                    ),
                  ],
                ),
            ],
          ),
        ),
      ),
    );
  }
}

class _Playback extends StatefulWidget {
  const _Playback({
    required this.source,
    required this.retry,
    required this.audio,
  });
  final String source;
  final VoidCallback retry;
  final bool audio;
  @override
  State<_Playback> createState() => _PlaybackState();
}

class _PlaybackState extends State<_Playback> {
  final player = Player();
  late final controller = VideoController(player);
  late final StreamSubscription<String> errors;
  bool failed = false;
  @override
  void initState() {
    super.initState();
    errors = player.stream.error.listen((_) {
      if (mounted) setState(() => failed = true);
    });
    start();
  }

  Future<void> start() async {
    try {
      await player.open(Media(widget.source));
    } catch (_) {
      if (mounted) setState(() => failed = true);
    }
  }

  @override
  void dispose() {
    errors.cancel();
    player.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    if (failed)
      return Center(
        child: TextButton.icon(
          icon: const Icon(Icons.refresh),
          label: const Text('播放失败，重新获取播放地址'),
          onPressed: widget.retry,
        ),
      );
    return Stack(
      fit: StackFit.expand,
      children: [
        Video(
          controller: controller,
          controls: MaterialDesktopVideoControls,
          fill: Colors.black,
        ),
        if (widget.audio)
          const IgnorePointer(
            child: Center(
              child: Icon(Icons.graphic_eq, size: 80, color: Colors.white70),
            ),
          ),
      ],
    );
  }
}
