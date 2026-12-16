import 'dart:async';
import 'dart:convert';
import 'dart:io';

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
    final file = File(
      Platform.resolvedExecutable,
    ).parent.uri.resolve('wing-core.exe');
    final p = await Process.start(file.toFilePath(), []);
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
                pending?.completeError(msg['error']);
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
    _backgroundPending = op == 'thumb' || op == 'jobs';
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
