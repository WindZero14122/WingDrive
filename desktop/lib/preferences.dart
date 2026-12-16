import 'dart:convert';
import 'dart:io';

class WindowPreferences {
  WindowPreferences(this.file);
  final File file;

  static WindowPreferences? currentUser() {
    final root = Platform.environment['LOCALAPPDATA'];
    if (root == null || !Directory(root).isAbsolute) return null;
    return WindowPreferences(File('$root/WingDrive/window.json'));
  }

  ({
    bool notifications,
    bool remember,
    bool grid,
    bool ascending,
    String sort,
    double width,
  })?
  load() {
    try {
      if (!file.existsSync() || file.lengthSync() > 4096) return null;
      final p = jsonDecode(file.readAsStringSync()) as Map;
      final remember = p['remember'] != false;
      final width = p['width'];
      return (
        notifications: p['notifications'] != false,
        remember: remember,
        grid: remember && p['grid'] == true,
        ascending: !remember || p['ascending'] != false,
        sort: remember && const {'Name', 'Size', 'Modified'}.contains(p['sort'])
            ? p['sort'] as String
            : 'Name',
        width: remember && width is num && width.isFinite
            ? width.clamp(80, 180).toDouble()
            : 110.0,
      );
    } catch (_) {
      return null;
    }
  }

  void save({
    required bool notifications,
    required bool remember,
    required bool grid,
    required bool ascending,
    required String sort,
    required double width,
  }) {
    file.parent.createSync(recursive: true);
    final temp = File(
      '${file.path}.$pid.${DateTime.now().microsecondsSinceEpoch}.tmp',
    )..createSync(exclusive: true);
    try {
      temp.writeAsStringSync(
        jsonEncode({
          'notifications': notifications,
          'remember': remember,
          if (remember) ...{
            'grid': grid,
            'ascending': ascending,
            'sort': sort,
            'width': width,
          },
        }),
        flush: true,
      );
      temp.renameSync(file.path);
    } finally {
      if (temp.existsSync()) temp.deleteSync();
    }
  }
}
