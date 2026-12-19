import 'dart:typed_data';
import 'dart:ui' as ui;

import 'package:flutter/material.dart';
import 'package:flutter/rendering.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:wingdrive/sidebar_navigation_viewport.dart';

const _paintKey = ValueKey('sidebar paint');
const _headerKey = ValueKey('fixed header');
const _footerKey = ValueKey('fixed footer');
const _viewportKey = ValueKey('list viewport');
const _drawerKey = ValueKey('open drawer');

void main() {
  for (final narrow in [false, true]) {
    final layout = narrow ? 'drawer' : 'wide';
    testWidgets('selection ink is clipped below fixed brand ($layout)', (
      tester,
    ) async {
      final painted = await _pumpSidebar(
        tester,
        narrow: narrow,
        selectedIndex: 0,
        scrollOffset: 28,
      );
      final header = tester.getRect(find.byKey(_headerKey));
      final viewport = tester.getRect(find.byKey(_viewportKey));
      expect(
        painted.at(Offset(viewport.left + 18, header.bottom - 12)),
        painted.surface,
        reason: 'scrolling selection must not paint the brand',
      );
      expect(
        painted.at(Offset(viewport.left + 18, viewport.top + 12)),
        painted.selection,
        reason: 'visible part of selection must still paint',
      );
      expect(find.text('Navigation 1').hitTestable(), findsOneWidget);
    });

    testWidgets('selection ink is clipped above fixed footer ($layout)', (
      tester,
    ) async {
      final painted = await _pumpSidebar(
        tester,
        narrow: narrow,
        selectedIndex: 5,
        scrollOffset: 180,
        alignToFooter: true,
      );
      final viewport = tester.getRect(find.byKey(_viewportKey));
      final footer = tester.getRect(find.byKey(_footerKey));
      expect(
        painted.at(Offset(viewport.left + 18, viewport.bottom - 8)),
        painted.selection,
        reason: 'selection should be visible inside the viewport',
      );
      expect(
        painted.at(Offset(viewport.left + 18, footer.top + 8)),
        painted.surface,
        reason: 'selection must not paint behind the account footer',
      );
      expect(find.text('Fixed footer').hitTestable(), findsOneWidget);
    });
  }
}

Future<_PaintedSidebar> _pumpSidebar(
  WidgetTester tester, {
  required bool narrow,
  required int selectedIndex,
  required double scrollOffset,
  bool alignToFooter = false,
}) async {
  final scroll = ScrollController();
  addTearDown(scroll.dispose);
  tester.view.physicalSize = Size(narrow ? 420 : 920, 378);
  tester.view.devicePixelRatio = 1;
  addTearDown(tester.view.resetPhysicalSize);
  addTearDown(tester.view.resetDevicePixelRatio);

  final theme = ThemeData(
    colorScheme: ColorScheme.fromSeed(
      seedColor: const Color(0xff1768ef),
      brightness: narrow ? Brightness.light : Brightness.dark,
    ),
  );
  final colors = theme.colorScheme;
  final sidebar = RepaintBoundary(
    key: _paintKey,
    child: Material(
      color: colors.surfaceContainer,
      child: SafeArea(
        child: Column(
          children: [
            const SizedBox(
              key: _headerKey,
              height: 70,
              child: Center(child: Text('Fixed brand')),
            ),
            Expanded(
              child: SidebarNavigationViewport(
                key: _viewportKey,
                controller: scroll,
                padding: const EdgeInsets.symmetric(horizontal: 10),
                children: [
                  for (var index = 0; index < 12; index++)
                    ListTile(
                      shape: RoundedRectangleBorder(
                        borderRadius: BorderRadius.circular(6),
                      ),
                      leading: const Icon(Icons.cloud_outlined),
                      title: Text('Navigation $index'),
                      selected: index == selectedIndex,
                      selectedTileColor: colors.primaryContainer,
                      onTap: () {},
                    ),
                ],
              ),
            ),
            const SizedBox(
              key: _footerKey,
              height: 52,
              child: Center(child: Text('Fixed footer')),
            ),
          ],
        ),
      ),
    ),
  );
  await tester.pumpWidget(
    MaterialApp(
      theme: theme,
      home: narrow
          ? Scaffold(
              drawer: Drawer(child: sidebar),
              body: Builder(
                builder: (context) => IconButton(
                  key: _drawerKey,
                  onPressed: Scaffold.of(context).openDrawer,
                  icon: const Icon(Icons.menu),
                ),
              ),
            )
          : Scaffold(
              body: Align(
                alignment: Alignment.centerLeft,
                child: SizedBox(width: 208, child: sidebar),
              ),
            ),
    ),
  );
  if (narrow) {
    await tester.tap(find.byKey(_drawerKey));
    await tester.pumpAndSettle();
  }
  scroll.jumpTo(scrollOffset);
  await tester.pumpAndSettle();
  if (alignToFooter) {
    final tile = tester.getRect(
      find.widgetWithText(ListTile, 'Navigation $selectedIndex'),
    );
    final bottom = tester.getRect(find.byKey(_viewportKey)).bottom;
    scroll.jumpTo(scroll.offset + tile.top - (bottom - 20));
    await tester.pumpAndSettle();
  }

  final boundary = tester.renderObject<RenderRepaintBoundary>(
    find.byKey(_paintKey),
  );
  final bytes = await tester.runAsync(() async {
    final image = await boundary.toImage(pixelRatio: 1);
    try {
      final data = (await image.toByteData(
        format: ui.ImageByteFormat.rawRgba,
      ))!;
      return (data, image.width);
    } finally {
      image.dispose();
    }
  });
  return _PaintedSidebar(
    bytes!.$1,
    bytes.$2,
    tester.getTopLeft(find.byKey(_paintKey)),
    colors.surfaceContainer,
    colors.primaryContainer,
  );
}

class _PaintedSidebar {
  const _PaintedSidebar(
    this.bytes,
    this.width,
    this.origin,
    this.surface,
    this.selection,
  );

  final ByteData bytes;
  final int width;
  final Offset origin;
  final Color surface;
  final Color selection;

  Color at(Offset world) {
    final p = world - origin;
    final index = (p.dy.toInt() * width + p.dx.toInt()) * 4;
    return Color.fromARGB(
      bytes.getUint8(index + 3),
      bytes.getUint8(index),
      bytes.getUint8(index + 1),
      bytes.getUint8(index + 2),
    );
  }
}
