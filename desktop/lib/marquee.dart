part of 'main.dart';

class _Marquee extends StatefulWidget {
  const _Marquee({
    super.key,
    required this.grid,
    required this.enabled,
    required this.entries,
    required this.tile,
    required this.selected,
    required this.focus,
    required this.change,
  });
  final bool grid, enabled;
  final List entries;
  final IndexedWidgetBuilder tile;
  final Set<String> selected;
  final FocusNode focus;
  final ValueChanged<Set<String>> change;
  @override
  State<_Marquee> createState() => _MarqueeState();
}

class _MarqueeState extends State<_Marquee> {
  final scroll = ScrollController();
  Offset? origin;
  Offset pointer = Offset.zero;
  Set<String> base = {};
  Timer? edge;
  double get extent => widget.grid ? 120 : 46;
  int columns(double width) => widget.grid ? max(1, (width / 154).ceil()) : 1;

  @override
  void dispose() {
    edge?.cancel();
    scroll.dispose();
    super.dispose();
  }

  @override
  void didUpdateWidget(_Marquee old) {
    super.didUpdateWidget(old);
    if (!widget.enabled) {
      edge?.cancel();
      origin = null;
    }
  }

  void finish() {
    edge?.cancel();
    if (origin != null) setState(() => origin = null);
  }

  void start(DragStartDetails d) {
    if (!widget.enabled || !scroll.hasClients) return;
    widget.focus.requestFocus();
    base = HardwareKeyboard.instance.isControlPressed
        ? {...widget.selected}
        : {};
    pointer = d.localPosition;
    origin = pointer.translate(0, scroll.offset);
    edge = Timer.periodic(const Duration(milliseconds: 32), (_) {
      if (!scroll.hasClients || origin == null) return;
      final height = scroll.position.viewportDimension;
      final step = pointer.dy < 20
          ? -14.0
          : pointer.dy > height - 20
          ? 14.0
          : 0.0;
      final next = (scroll.offset + step).clamp(
        0.0,
        scroll.position.maxScrollExtent,
      );
      if (next != scroll.offset) {
        scroll.jumpTo(next);
        mark();
      }
    });
  }

  // Use content coordinates so dragging beyond the viewport keeps earlier rows selected.
  void mark() {
    if (origin == null || !scroll.hasClients) return;
    final size = context.size!;
    final rect = Rect.fromPoints(
      origin!,
      Offset(
        pointer.dx.clamp(0.0, size.width),
        pointer.dy.clamp(0.0, size.height) + scroll.offset,
      ),
    );
    final count = columns(size.width), width = size.width / count;
    final left = (rect.left / width).floor().clamp(0, count - 1),
        right = (rect.right / width).floor().clamp(0, count - 1);
    final names = {...base};
    for (
      var row = (rect.top / extent).floor();
      row <= (rect.bottom / extent).floor() &&
          row * count < widget.entries.length;
      row++
    ) {
      for (var col = left; col <= right; col++) {
        final index = row * count + col;
        if (index < widget.entries.length)
          names.add(widget.entries[index]['Name']);
      }
    }
    setState(() {});
    if (names.length != widget.selected.length ||
        !names.containsAll(widget.selected))
      widget.change(names);
  }

  @override
  Widget build(BuildContext context) => LayoutBuilder(
    builder: (context, box) {
      final color = Theme.of(context).colorScheme.primary;
      return GestureDetector(
        behavior: HitTestBehavior.opaque,
        supportedDevices: const {PointerDeviceKind.mouse},
        dragStartBehavior: DragStartBehavior.down,
        onPanStart: start,
        onPanUpdate: (d) {
          pointer = d.localPosition;
          mark();
        },
        onPanEnd: (_) => finish(),
        onPanCancel: finish,
        onTap: widget.enabled ? () => widget.change({}) : null,
        child: Stack(
          fit: StackFit.expand,
          children: [
            if (widget.grid)
              GridView.builder(
                controller: scroll,
                gridDelegate: SliverGridDelegateWithFixedCrossAxisCount(
                  crossAxisCount: columns(box.maxWidth),
                  mainAxisExtent: extent,
                ),
                itemCount: widget.entries.length,
                itemBuilder: widget.tile,
              )
            else
              ListView.builder(
                controller: scroll,
                itemExtent: extent,
                itemCount: widget.entries.length,
                itemBuilder: widget.tile,
              ),
            if (origin != null)
              Positioned.fromRect(
                rect: Rect.fromPoints(
                  origin!.translate(0, -scroll.offset),
                  pointer,
                ),
                child: IgnorePointer(
                  child: DecoratedBox(
                    decoration: BoxDecoration(
                      color: color.withValues(alpha: 0.12),
                      border: Border.all(color: color),
                    ),
                  ),
                ),
              ),
          ],
        ),
      );
    },
  );
}
