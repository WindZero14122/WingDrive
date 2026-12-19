import 'dart:async';
import 'dart:convert';
import 'dart:io';

import 'package:flutter/services.dart';

// Platform-channel typed lists may be unmodifiable. Wipe only the owned copy.
Uint8List takeMobileBootstrapKey(Map<String, dynamic> config) {
  final key = config.remove('key');
  if (key is! Uint8List || key.length != 32) {
    throw const FormatException('Invalid mobile bootstrap key');
  }
  return Uint8List.fromList(key);
}

class CoreCommandError implements Exception {
  const CoreCommandError(this.code, this.message);

  final String code;
  final String message;
  @override
  String toString() => message;
}

class Core {
  Process? _process;
  Completer<dynamic>? _pending;
  void Function(String)? _onCode;
  bool _closed = false;
  bool _backgroundPending = false;
  bool get idle => !_closed && _pending == null;

  void cancelScan() {
    if (!_closed && _pending != null) _process?.stdin.writeln('!cancelScan');
  }

  Future<void> start() async {
    final file = File(Platform.resolvedExecutable).parent.uri
        .resolve('wing-core.exe');
    final p = Platform.isAndroid
        ? await _android()
        : await Process.start(file.toFilePath(), []);
    if (_closed) {
      p.kill();
      return;
    }
    _process = p;
    p.stderr.drain<void>();
    p.stdout
        .transform(utf8.decoder)
        .transform(const LineSplitter())
        .listen(
          (line) {
            try {
              final msg = jsonDecode(line) as Map;
              if (msg['qr'] != null) {
                _onCode?.call(msg['qr']);
                return;
              }
              final pending = _pending;
              _pending = null;
              _backgroundPending = false;
              if (msg['error'] != null) {
                final error = msg['error'];
                final code = msg['errorCode'];
                pending?.completeError(
                  Platform.isWindows && code is String && error is String
                      ? CoreCommandError(code, error)
                      : error,
                );
              } else {
                pending?.complete(msg['result']);
              }
            } catch (_) {
              close();
            }
          },
          onDone: close,
          onError: (_) => close(),
        );
  }

  Future<Process> _android() async {
    final config = (await const MethodChannel('wingdrive/mobile')
        .invokeMapMethod<String, dynamic>('bootstrap'))!;
    final root = config['root'] as String;
    final key = takeMobileBootstrapKey(config);
    Process? child;
    try {
      child = await Process.start(
        config['exe'] as String,
        [],
        workingDirectory: root,
        environment: {
          'XDG_CACHE_HOME': root,
          'HOME': root,
          'TMPDIR': root,
          'WING_MOBILE_PIPE': '1',
        },
      );
      child.stdin.add(key);
      await child.stdin.flush();
      return child;
    } catch (_) {
      child?.kill();
      rethrow;
    } finally {
      key.fillRange(0, key.length, 0);
    }
  }

  Future<dynamic> call(
    String op, {
    String family = '',
    String path = '.',
    String? local,
    Map<String, dynamic> options = const {},
    void Function(String)? onCode,
  }) async {
    if (_backgroundPending) {
      try {
        await _pending?.future;
      } catch (_) {
        /* Polling errors do not belong to the next user action. */
      }
    }
    if (_closed || _process == null) throw '连接已关闭，请重新登录';
    if (_pending != null) throw '正在处理上一项操作';
    _backgroundPending = op == 'thumb' || op == 'jobs' || op == 'bulkList';
    _onCode = onCode;
    final pending = _pending = Completer<dynamic>();
    _process!.stdin.add(
      utf8.encode(
        '${jsonEncode({...options, 'op': op, 'family': family, 'path': path, 'local': local})}\n',
      ),
    );
    return pending.future;
  }

  void close() {
    _closed = true;
    // EOF lets the helper disconnect its temporary Windows drive mapping.
    final process = _process;
    if (process != null) {
      unawaited(process.stdin.close().catchError((_) {}));
      unawaited(
        process.exitCode.timeout(
          const Duration(seconds: 8),
          onTimeout: () {
            process.kill();
            return -1;
          },
        ),
      );
    }
    _pending?.completeError('连接已关闭，请重新登录');
    _pending = null;
  }
}
