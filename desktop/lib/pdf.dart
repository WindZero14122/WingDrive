import 'dart:io';
import 'dart:typed_data';
import 'package:async/async.dart';

class PdfReader {
  Process? _process;
  late final ChunkedStreamReader<int> _reader;
  bool _closed = false;
  static const _timeout = Duration(seconds: 30);
  static const _max = 32 << 20;

  Future<int> open(Uint8List bytes, {String? executable}) async {
    if (bytes.isEmpty || bytes.length > _max || _closed || _process != null)
      throw const FormatException();
    final exe =
        executable ??
        File(
          Platform.resolvedExecutable,
        ).parent.uri.resolve('wing-pdf.exe').toFilePath();
    final p = await Process.start(exe, []);
    if (_closed) {
      p.kill();
      throw StateError('closed');
    }
    _process = p;
    _reader = ChunkedStreamReader<int>(p.stdout);
    p.stderr.drain<void>();
    p.stdin.done.catchError((_) {});
    p.stdin.add(_word(bytes.length));
    p.stdin.add(bytes);
    await p.stdin.flush().timeout(_timeout);
    return _number();
  }

  Uint8List _word(int n) =>
      (ByteData(4)..setUint32(0, n, Endian.little)).buffer.asUint8List();
  Future<int> _number() async {
    final raw = await _reader.readBytes(4).timeout(_timeout);
    if (raw.length != 4) throw const FormatException();
    final n = ByteData.sublistView(raw).getUint32(0, Endian.little);
    if (n < 1 || n > _max) throw const FormatException();
    return n;
  }

  Future<Uint8List> page(int index) async {
    final sink = _process!.stdin;
    sink.add(_word(index));
    await sink.flush().timeout(_timeout);
    final length = await _number();
    final bytes = await _reader.readBytes(length).timeout(_timeout);
    if (bytes.length != length) throw const FormatException();
    return bytes;
  }

  void close() {
    _closed = true;
    final p = _process;
    if (p == null) return;
    _process = null;
    p.kill();
    _reader.cancel();
    p.stdin.close().catchError((_) {});
  }
}
