const int decimalMegabyte = 1000000;
const String unknownTransferSpeed = '—';

int? parseCumulativeBytes(Map data, String key) {
  final value = data[key];
  return value is int && value >= 0 ? value : null;
}

String formatTransferSpeed(double? mbPerSec) {
  if (mbPerSec == null) return unknownTransferSpeed;
  if (mbPerSec > 0 && mbPerSec < 0.01) return '<0.01 MB/s';
  return '${mbPerSec.toStringAsFixed(2)} MB/s';
}

class TransferSpeedMeter {
  TransferSpeedMeter({this.minIntervalMs = 500});

  final int minIntervalMs;
  int? _lastMs;
  int? _lastBytes;
  double? _mbPerSec;

  double? get mbPerSec => _mbPerSec;

  bool record(int bytes, int nowMs) {
    final previous = _mbPerSec;
    if (bytes < 0) return false;
    if (_lastMs == null ||
        _lastBytes == null ||
        bytes < _lastBytes! ||
        nowMs < _lastMs! ||
        nowMs - _lastMs! > 5000) {
      _lastMs = nowMs;
      _lastBytes = bytes;
      _mbPerSec = 0.0;
      return previous != _mbPerSec;
    }
    final elapsedMs = nowMs - _lastMs!;
    if (elapsedMs < minIntervalMs) return false;
    final deltaBytes = bytes - _lastBytes!;
    _mbPerSec = (deltaBytes * 1000.0 / elapsedMs) / decimalMegabyte;
    _lastMs = nowMs;
    _lastBytes = bytes;
    return previous != _mbPerSec;
  }

  bool rebaseline(int bytes, int nowMs) {
    final previous = _mbPerSec;
    if (bytes < 0) return false;
    _lastMs = nowMs;
    _lastBytes = bytes;
    _mbPerSec = 0.0;
    return previous != _mbPerSec;
  }

  bool markIdle() {
    if (_mbPerSec == null) return false;
    final previous = _mbPerSec;
    _lastMs = null;
    _lastBytes = null;
    _mbPerSec = 0.0;
    return previous != _mbPerSec;
  }

  void reset() {
    _lastMs = null;
    _lastBytes = null;
    _mbPerSec = null;
  }
}
