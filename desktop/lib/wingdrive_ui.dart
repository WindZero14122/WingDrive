import 'package:flutter/material.dart';

const wingDriveBlue = Color(0xff1264c4);
const wingDriveTabletWidth = 780.0;

ThemeData wingDriveTheme(Brightness brightness) {
  final colors = ColorScheme.fromSeed(
    seedColor: wingDriveBlue,
    brightness: brightness,
  );
  return ThemeData(
    useMaterial3: true,
    colorScheme: colors,
    scaffoldBackgroundColor: colors.surface,
    appBarTheme: AppBarTheme(
      backgroundColor: colors.surface,
      scrolledUnderElevation: 0,
    ),
    filledButtonTheme: FilledButtonThemeData(
      style: FilledButton.styleFrom(
        shape: RoundedRectangleBorder(borderRadius: BorderRadius.circular(6)),
      ),
    ),
  );
}

class WingDrivePanel extends StatelessWidget {
  const WingDrivePanel({
    super.key,
    required this.child,
    this.padding = const EdgeInsets.all(12),
  });
  final Widget child;
  final EdgeInsetsGeometry padding;

  @override
  Widget build(BuildContext context) {
    final c = Theme.of(context).colorScheme;
    return DecoratedBox(
      decoration: BoxDecoration(
        color: c.surfaceContainerLow,
        border: Border.all(color: c.outlineVariant),
        borderRadius: BorderRadius.circular(12),
      ),
      child: Padding(padding: padding, child: child),
    );
  }
}

class WingDriveEmpty extends StatelessWidget {
  const WingDriveEmpty({super.key, required this.label, required this.icon});
  final String label;
  final IconData icon;
  @override
  Widget build(BuildContext context) => Padding(
    padding: const EdgeInsets.all(28),
    child: Center(
      child: Column(
        mainAxisSize: MainAxisSize.min,
        children: [
          Icon(
            icon,
            size: 30,
            color: Theme.of(context).colorScheme.onSurfaceVariant,
          ),
          const SizedBox(height: 8),
          Text(label, textAlign: TextAlign.center),
        ],
      ),
    ),
  );
}

class WingDriveBreadcrumb extends StatelessWidget {
  const WingDriveBreadcrumb({
    super.key,
    required this.label,
    required this.count,
    required this.action,
  });
  final String label, count;
  final Widget action;
  @override
  Widget build(BuildContext context) => WingDrivePanel(
    padding: const EdgeInsetsDirectional.only(start: 12, end: 4),
    child: Row(
      children: [
        const Icon(Icons.folder_outlined, size: 20),
        const SizedBox(width: 8),
        Expanded(
          child: Text(label, overflow: TextOverflow.ellipsis, maxLines: 1),
        ),
        const SizedBox(width: 6),
        Text(count, style: Theme.of(context).textTheme.bodySmall),
        action,
      ],
    ),
  );
}

class WingDriveFileRow extends StatelessWidget {
  const WingDriveFileRow({
    super.key,
    required this.title,
    required this.detail,
    required this.directory,
    required this.enabled,
    required this.onOpen,
    this.action,
    this.onRename,
  });
  final String title, detail;
  final bool directory, enabled;
  final VoidCallback onOpen;
  final Widget? action;
  final VoidCallback? onRename;
  @override
  Widget build(BuildContext context) {
    final c = Theme.of(context).colorScheme;
    return ListTile(
      enabled: enabled,
      leading: Icon(
        directory ? Icons.folder_rounded : Icons.insert_drive_file_outlined,
        size: 30,
        color: directory
            ? (c.brightness == Brightness.dark
                  ? const Color(0xffffc768)
                  : const Color(0xffa96200))
            : c.primary,
      ),
      title: Text(title, maxLines: 2, overflow: TextOverflow.ellipsis),
      subtitle: Text(detail, maxLines: 2, overflow: TextOverflow.ellipsis),
      trailing: directory ? const Icon(Icons.chevron_right) : action,
      onTap: onOpen,
      onLongPress: onRename,
    );
  }
}
