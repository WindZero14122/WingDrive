import 'package:flutter/material.dart';

/// Owns the list's Material ink so a scrolling selection, hover, or splash
/// cannot paint over the fixed brand and account rows in the outer sidebar.
class SidebarNavigationViewport extends StatelessWidget {
  const SidebarNavigationViewport({
    super.key,
    this.controller,
    required this.padding,
    required this.children,
  });

  final ScrollController? controller;
  final EdgeInsetsGeometry padding;
  final List<Widget> children;

  @override
  Widget build(BuildContext context) => Material(
    type: MaterialType.transparency,
    clipBehavior: Clip.hardEdge,
    child: ListView(
      controller: controller,
      padding: padding,
      children: children,
    ),
  );
}
